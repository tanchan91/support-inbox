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
	intake   string // intake URL
	channel  *amqp.Channel
}

// newQueues sets up intake and the test's own queues. Pass a non-empty url to go
// through a proxy.
func newQueues(t *testing.T, a *app, url string) *queues {
	t.Helper()
	direct := env(t, "TEST_RABBITMQ_URL")
	if url == "" {
		url = direct
	}
	// Short retry delays so we do not wait for minutes as in real use.
	delay := 100 * time.Millisecond
	topology := broker.Topology{Prefix: a.name + ".", RetryDelays: []time.Duration{delay, delay, delay, delay}}

	// The test's own connection, used to inspect the queues and clean up.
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

	srv := httptest.NewServer(intake.Routes(intake.Options{
		InboundToken: inboundToken, ChatSecret: chatSecret, MailFrom: mailFrom.Address,
	}, client, topology, logger))
	t.Cleanup(srv.Close)
	return &queues{app: a, topology: topology, client: client, intake: srv.URL, channel: channel}
}

// receiver counts the worker's calls and can simulate temporary failures.
type receiver struct {
	service  *inbox.Service
	failures atomic.Int32 // how many of the next calls will fail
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

// startWorker runs a real consumer and stops it before the queues are cleaned up.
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

// send calls the intake webhook and returns the status.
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

// publish sends straight to the main queue, for when a test needs to control the content.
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

// take waits for a message and removes it from the queue.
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

// waitMessages waits until the only ticket has n messages and returns its id.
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
	r.failures.Store(5) // the first attempt and four retries

	q.publish(t, envelope(t, message("m1", "a@example.com"), time.Now()))
	eventually(t, func() bool { return r.calls.Load() == 5 && q.depth(t, q.topology.Dead()) == 1 })

	// Take it out to check the headers, then put it back for replay-dead to move.
	d, ok, err := q.channel.Get(q.topology.Dead(), false)
	must(t, err)
	if !ok || d.Headers["x-attempt"] != int32(4) || d.Headers["x-error"] != "processing_failed" ||
		d.Headers["x-failed-at"] == "" || d.MessageId != "web:test" || d.CorrelationId != "req-test" {
		t.Fatalf("dead message: ok=%v headers=%v id=%q", ok, d.Headers, d.MessageId)
	}
	must(t, d.Nack(false, true))

	// A broken message goes straight to dead: no retry, and the service is never called.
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

	// The broken message returns to dead, and replay does not loop on it forever.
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

	// A "worker" writes to the database, then loses the connection before it can ack.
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

// When a message kills the worker every time, RabbitMQ must move it to dead on its own.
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
		must(t, ch.Close()) // close without acking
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

// The publisher must treat an unroutable message as a failure.
func TestPublishUnroutable(t *testing.T) {
	a := newApp(t, options{})
	q := newQueues(t, a, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			// Alternate real and missing queues to check confirms are not mixed up.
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

// proxy sits between the client and RabbitMQ so a test can cut the network without
// touching the broker.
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

// setDown(true) cuts all open connections and refuses new ones.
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

	// The network is back: both publisher and consumer must recover on their own.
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

// Stopping the worker midway: the in-flight message must finish and be acked, and a
// message not yet taken stays in the queue.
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
	// m1 has been acked, so only m2 is left.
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
