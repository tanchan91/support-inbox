//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"support-inbox/backend/internal/broker"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/intake"
	"support-inbox/backend/internal/worker"
)

type queues struct {
	app      *app
	topology broker.Topology
	client   *broker.Client
	intake   string // URL của intake
	channel  *amqp.Channel
}

// newQueues dựng intake và bộ queue riêng của test. url khác rỗng để đi qua proxy.
func newQueues(t *testing.T, a *app, url string) *queues {
	t.Helper()
	direct := env(t, "TEST_RABBITMQ_URL")
	if url == "" {
		url = direct
	}
	// Chờ thử lại ngắn để không phải đợi hàng phút như thật.
	delay := 100 * time.Millisecond
	topology := broker.Topology{Prefix: a.name + ".", RetryDelays: []time.Duration{delay, delay, delay, delay}}

	// Kết nối riêng của test, dùng để soi queue và dọn dẹp.
	conn, err := amqp.Dial(direct)
	must(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	channel, err := conn.Channel()
	must(t, err)
	t.Cleanup(func() {
		names := []string{topology.Main(), topology.Dead()}
		for i := range topology.RetryDelays {
			names = append(names, topology.Retry(i+1))
		}
		ch, err := conn.Channel()
		if err != nil {
			t.Errorf("cleanup channel: %v", err)
			return
		}
		for _, name := range names {
			if _, err := ch.QueueDelete(name, false, false, false); err != nil {
				t.Errorf("delete %s: %v", name, err)
			}
		}
	})

	client, err := broker.New(url, topology, logger)
	must(t, err)
	t.Cleanup(client.Close)
	eventually(t, func() bool { return client.Ready(context.Background()) == nil })

	srv := httptest.NewServer(intake.Routes(inboundToken, client, topology, logger))
	t.Cleanup(srv.Close)
	return &queues{app: a, topology: topology, client: client, intake: srv.URL, channel: channel}
}

// receiver đếm số lần worker gọi và cho phép giả lập lỗi tạm thời.
type receiver struct {
	service  *inbox.Service
	failures atomic.Int32 // số lần gọi tiếp theo sẽ lỗi
	calls    atomic.Int32

	mu       sync.Mutex
	received []time.Time
}

func (r *receiver) ReceiveInbound(ctx context.Context, in inbound.Message, at time.Time) (inbox.Received, error) {
	defer r.calls.Add(1)
	r.mu.Lock()
	r.received = append(r.received, at)
	r.mu.Unlock()
	if r.failures.Add(-1) >= 0 {
		return inbox.Received{}, errors.New("database unavailable")
	}
	return r.service.ReceiveInbound(ctx, in, at)
}

// startWorker chạy consumer thật và dừng nó trước khi dọn queue.
func (q *queues) startWorker(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{service: q.app.inbox}
	handler := worker.New(r, q.client, q.topology, logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		q.client.Consume(ctx, q.topology.Main(), 8, handler.Handle)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return r
}

// send gọi webhook của intake và trả về status.
func (q *queues) send(t *testing.T, msg inbound.Message) int {
	t.Helper()
	body, err := json.Marshal(msg)
	must(t, err)
	req, err := http.NewRequest("POST", q.intake+"/api/inbound/messages", strings.NewReader(string(body)))
	must(t, err)
	req.Header.Set("X-Inbound-Token", inboundToken)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	must(t, err)
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// publish gửi thẳng vào queue chính, khi test cần điều khiển nội dung.
func (q *queues) publish(t *testing.T, body []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	must(t, q.client.Publish(ctx, q.topology.Main(), amqp.Publishing{
		ContentType: "application/json", MessageId: "web:test", CorrelationId: "req-test", Body: body,
	}))
}

func envelope(t *testing.T, msg inbound.Message, at time.Time) []byte {
	t.Helper()
	body, err := json.Marshal(inbound.NewEnvelope(msg, at))
	must(t, err)
	return body
}

// take chờ và lấy một tin khỏi queue.
func (q *queues) take(t *testing.T, queue string) amqp.Delivery {
	t.Helper()
	var d amqp.Delivery
	eventually(t, func() bool {
		var ok bool
		var err error
		d, ok, err = q.channel.Get(queue, true)
		must(t, err)
		return ok
	})
	return d
}

func (q *queues) depth(t *testing.T, queue string) int {
	t.Helper()
	info, err := q.channel.QueueDeclarePassive(queue, true, false, false, false, nil)
	must(t, err)
	return info.Messages
}

// waitMessages chờ tới khi ticket duy nhất có đủ n tin và trả về các tin.
func (a *app) waitMessages(t *testing.T, n int) (ticketID int64) {
	t.Helper()
	eventually(t, func() bool {
		tickets := a.tickets(t)
		if len(tickets) != 1 {
			return false
		}
		ticketID = tickets[0].ID
		return len(a.messages(t, ticketID)) == n
	})
	return ticketID
}

func TestRetryThenSucceed(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	r := q.startWorker(t)
	r.failures.Store(2)

	at := time.Date(2027, 1, 1, 8, 0, 0, 123_000_000, time.UTC)
	q.publish(t, envelope(t, message("m1", "a@example.com"), at))

	id := a.waitMessages(t, 1)
	eventually(t, func() bool { return r.calls.Load() == 3 })
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, got := range r.received {
		if !got.Equal(at) {
			t.Fatalf("receivedAt changed on retry: %v", r.received)
		}
	}
	if msg := a.messages(t, id)[0]; !msg.CreatedAt.Equal(at) {
		t.Fatalf("createdAt %v, want %v", msg.CreatedAt, at)
	}
	if got := a.ticket(t, id); !got.LastMessageAt.Equal(at) {
		t.Fatalf("lastMessageAt %v, want %v", got.LastMessageAt, at)
	}
	if n := q.depth(t, q.topology.Dead()); n != 0 {
		t.Fatalf("dead: %d", n)
	}
}

func TestExhaustedRetriesAndReplay(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	r := q.startWorker(t)
	r.failures.Store(5) // lần đầu và bốn lần thử lại

	q.publish(t, envelope(t, message("m1", "a@example.com"), time.Now()))
	eventually(t, func() bool { return r.calls.Load() == 5 && q.depth(t, q.topology.Dead()) == 1 })

	// Lấy ra xem header rồi để lại, cho replay-dead chuyển đi.
	d, ok, err := q.channel.Get(q.topology.Dead(), false)
	must(t, err)
	if !ok || d.Headers["x-attempt"] != int32(4) || d.Headers["x-error"] != "processing_failed" ||
		d.Headers["x-failed-at"] == "" || d.MessageId != "web:test" || d.CorrelationId != "req-test" {
		t.Fatalf("dead message: ok=%v headers=%v id=%q", ok, d.Headers, d.MessageId)
	}
	must(t, d.Nack(false, true))

	// Tin hỏng đi thẳng vào dead, không qua worker.
	q.publish(t, []byte("{not json"))
	eventually(t, func() bool { return q.depth(t, q.topology.Dead()) == 2 })
	if n := r.calls.Load(); n != 5 {
		t.Fatalf("broken message reached the service: %d calls", n)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	moved, err := worker.ReplayDead(ctx, q.client, q.topology)
	must(t, err)
	if moved != 2 {
		t.Fatalf("moved %d", moved)
	}
	a.waitMessages(t, 1)

	// Tin hỏng quay lại dead và replay không lặp mãi với nó.
	broken := q.take(t, q.topology.Dead())
	if broken.Headers["x-error"] != "invalid_envelope" || broken.Headers["x-attempt"] != int32(0) || string(broken.Body) != "{not json" {
		t.Fatalf("broken: %v %q", broken.Headers, broken.Body)
	}
}

func TestRedeliveryAfterWorkerDies(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	q.publish(t, envelope(t, message("m1", "a@example.com"), time.Now()))

	// "Worker" ghi xong database rồi mất kết nối trước khi kịp ack.
	conn, err := amqp.Dial(env(t, "TEST_RABBITMQ_URL"))
	must(t, err)
	ch, err := conn.Channel()
	must(t, err)
	var d amqp.Delivery
	eventually(t, func() bool {
		var ok bool
		d, ok, err = ch.Get(q.topology.Main(), false)
		must(t, err)
		return ok
	})
	env1, err := inbound.DecodeEnvelope(d.Body)
	must(t, err)
	_, err = a.inbox.ReceiveInbound(context.Background(), env1.Message, env1.ReceivedAt)
	must(t, err)
	must(t, conn.Close())

	r := q.startWorker(t)
	eventually(t, func() bool { return r.calls.Load() == 1 })
	a.waitMessages(t, 1)
	eventually(t, func() bool { return q.depth(t, q.topology.Main()) == 0 })
}

// Tin làm worker chết lần nào cũng vậy thì RabbitMQ phải tự bỏ sang dead.
func TestDeliveryLimit(t *testing.T) {
	a := newApp(t, options{})
	q := newQueues(t, a, "")
	q.publish(t, []byte("poison"))

	conn, err := amqp.Dial(env(t, "TEST_RABBITMQ_URL"))
	must(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	eventually(t, func() bool {
		ch, err := conn.Channel()
		must(t, err)
		_, _, err = ch.Get(q.topology.Main(), false)
		must(t, err)
		must(t, ch.Close()) // đóng mà không ack
		return q.depth(t, q.topology.Dead()) == 1
	})
}

func TestDuplicateInQueue(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	for range 2 {
		if status := q.send(t, message("m1", "a@example.com")); status != 202 {
			t.Fatalf("status %d", status)
		}
	}
	r := q.startWorker(t)
	eventually(t, func() bool { return r.calls.Load() == 2 })
	a.waitMessages(t, 1)
	if n := q.depth(t, q.topology.Dead()); n != 0 {
		t.Fatalf("dead: %d", n)
	}
}

// Publisher phải coi tin không định tuyến được là thất bại.
func TestPublishUnroutable(t *testing.T) {
	a := newApp(t, options{})
	q := newQueues(t, a, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			// Xen kẽ queue có thật và không có, để confirm không bị gán nhầm.
			queue, wantErr := q.topology.Main(), false
			if i%2 == 1 {
				queue, wantErr = a.name+".missing", true
			}
			err := q.client.Publish(ctx, queue, amqp.Publishing{Body: []byte("x")})
			if (err != nil) != wantErr {
				t.Errorf("publish %d to %s: %v", i, queue, err)
			}
		})
	}
	wg.Wait()
	eventually(t, func() bool { return q.depth(t, q.topology.Main()) == 20 })
}

// proxy đứng giữa client và RabbitMQ để test cắt mạng mà không đụng tới broker.
type proxy struct {
	url string

	mu    sync.Mutex
	down  bool
	conns []net.Conn
}

func newProxy(t *testing.T) *proxy {
	t.Helper()
	target, err := url.Parse(env(t, "TEST_RABBITMQ_URL"))
	must(t, err)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	upstream := target.Host
	target.Host = listener.Addr().String()
	p := &proxy{url: target.String()}
	t.Cleanup(func() {
		_ = listener.Close()
		p.setDown(true)
	})
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", upstream)
			p.mu.Lock()
			if err != nil || p.down {
				_ = client.Close()
				if server != nil {
					_ = server.Close()
				}
			} else {
				p.conns = append(p.conns, client, server)
				go func() { _, _ = io.Copy(server, client); _ = server.Close() }()
				go func() { _, _ = io.Copy(client, server); _ = client.Close() }()
			}
			p.mu.Unlock()
		}
	}()
	return p
}

// setDown(true) cắt mọi kết nối đang mở và từ chối kết nối mới.
func (p *proxy) setDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
	if down {
		for _, c := range p.conns {
			_ = c.Close()
		}
		p.conns = nil
	}
}

func TestReconnect(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	p := newProxy(t)
	q := newQueues(t, a, p.url)
	q.startWorker(t)
	if status := q.send(t, message("m1", "a@example.com")); status != 202 {
		t.Fatalf("status %d", status)
	}
	a.waitMessages(t, 1)

	p.setDown(true)
	eventually(t, func() bool { return q.client.Ready(context.Background()) != nil })
	q.getStatus(t, "/healthz", 200)
	q.getStatus(t, "/readyz", 503)
	start := time.Now()
	if status := q.send(t, message("m2", "a@example.com")); status != 503 {
		t.Fatalf("status %d while broker is down", status)
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Fatalf("503 took %v", took)
	}

	// Có mạng lại: cả publisher lẫn consumer phải tự phục hồi.
	p.setDown(false)
	eventually(t, func() bool { return q.client.Ready(context.Background()) == nil })
	q.getStatus(t, "/readyz", 200)
	if status := q.send(t, message("m2", "a@example.com")); status != 202 {
		t.Fatalf("status %d after reconnect", status)
	}
	a.waitMessages(t, 2)
}

func (q *queues) getStatus(t *testing.T, path string, want int) {
	t.Helper()
	resp, err := http.Get(q.intake + path)
	must(t, err)
	defer resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("%s: %d, want %d", path, resp.StatusCode, want)
	}
}

// Tắt worker giữa chừng: tin đang xử lý phải xong và được ack, tin chưa lấy ở lại queue.
func TestWorkerDrain(t *testing.T) {
	a := newApp(t, options{})
	q := newQueues(t, a, "")
	q.publish(t, envelope(t, message("m1", "a@example.com"), time.Now()))

	started, release := make(chan struct{}), make(chan struct{})
	handler := worker.New(receiveFunc(func(ctx context.Context, in inbound.Message, at time.Time) (inbox.Received, error) {
		close(started)
		<-release
		return a.inbox.ReceiveInbound(ctx, in, at)
	}), q.client, q.topology, logger)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		q.client.Consume(ctx, q.topology.Main(), 1, handler.Handle)
	}()

	<-started
	cancel()
	q.publish(t, envelope(t, message("m2", "a@example.com"), time.Now()))
	select {
	case <-done:
		t.Fatal("consumer returned while a message was in flight")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	<-done

	a.login(t)
	a.waitMessages(t, 1)
	// m1 đã ack nên chỉ còn m2.
	eventually(t, func() bool { return q.depth(t, q.topology.Main()) == 1 })
	d := q.take(t, q.topology.Main())
	if !strings.Contains(string(d.Body), `"externalId":"m2"`) {
		t.Fatalf("left in queue: %s", d.Body)
	}
}

type receiveFunc func(context.Context, inbound.Message, time.Time) (inbox.Received, error)

func (f receiveFunc) ReceiveInbound(ctx context.Context, in inbound.Message, at time.Time) (inbox.Received, error) {
	return f(ctx, in, at)
}
