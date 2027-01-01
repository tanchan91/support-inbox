package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"support-inbox/backend/internal/broker"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/inbox"
)

type fakeReceiver func(context.Context) error

func (f fakeReceiver) ReceiveInbound(ctx context.Context, _ inbound.Message, _ time.Time) (inbox.Received, error) {
	return inbox.Received{}, f(ctx)
}

// fakeQueue records both the published message and the ack/nack of the original.
type fakeQueue struct {
	failPublish error
	queue       string
	published   amqp.Publishing
	calls       []string
}

func (f *fakeQueue) Publish(_ context.Context, queue string, msg amqp.Publishing) error {
	f.calls = append(f.calls, "publish")
	f.queue, f.published = queue, msg
	return f.failPublish
}

func (f *fakeQueue) Ack(uint64, bool) error {
	f.calls = append(f.calls, "ack")
	return nil
}

func (f *fakeQueue) Nack(_ uint64, _, requeue bool) error {
	f.calls = append(f.calls, fmt.Sprintf("nack requeue=%v", requeue))
	return nil
}

func (f *fakeQueue) Reject(uint64, bool) error { return errors.New("not used") }

var topology = broker.Topology{RetryDelays: broker.DefaultRetryDelays}

// handle runs the handler with a message that has already been retried attempt times.
func handle(t *testing.T, receive fakeReceiver, body []byte, attempt int, q *fakeQueue) {
	t.Helper()
	if body == nil {
		var err error
		body, err = json.Marshal(inbound.NewEnvelope(inbound.Message{}, time.Now()))
		if err != nil {
			t.Fatal(err)
		}
	}
	headers := amqp.Table{}
	if attempt > 0 {
		headers[headerAttempt] = int32(attempt)
	}
	h := New(receive, q, topology, slog.New(slog.DiscardHandler))
	h.nackPause = 0
	h.Handle(amqp.Delivery{Acknowledger: q, Headers: headers, Body: body, MessageId: "web:m1", CorrelationId: "req-1"})
}

func fails(err error) fakeReceiver {
	return func(context.Context) error { return err }
}

func TestRouting(t *testing.T) {
	transient := errors.New("database down: secret body")
	tests := []struct {
		name    string
		receive fakeReceiver
		body    []byte
		attempt int
		queue   string // empty means not published anywhere
		next    int32
		errKind string
	}{
		{name: "success", receive: fails(nil)},
		{name: "first failure", receive: fails(transient), queue: "inbound.retry.1", next: 1},
		{name: "second failure", receive: fails(transient), attempt: 1, queue: "inbound.retry.2", next: 2},
		{name: "last retry", receive: fails(transient), attempt: 3, queue: "inbound.retry.4", next: 4},
		{name: "exhausted", receive: fails(transient), attempt: 4, queue: "inbound.dead", next: 4, errKind: "processing_failed"},
		{name: "timeout", receive: fails(fmt.Errorf("x: %w", context.DeadlineExceeded)), attempt: 4, queue: "inbound.dead", next: 4, errKind: "timeout"},
		{name: "invalid data", receive: fails(inbound.ValidationError{"body": "x"}), queue: "inbound.dead", errKind: "invalid_message"},
		{name: "broken json", receive: fails(nil), body: []byte("{"), queue: "inbound.dead", errKind: "invalid_envelope"},
		{name: "wrong version", receive: fails(nil), body: []byte(`{"version":9}`), queue: "inbound.dead", errKind: "unsupported_version"},
		{name: "panic", receive: func(context.Context) error { panic("boom") }, queue: "inbound.retry.1", next: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := &fakeQueue{}
			handle(t, tt.receive, tt.body, tt.attempt, q)

			want := "publish,ack"
			if tt.queue == "" {
				want = "ack"
			}
			if got := strings.Join(q.calls, ","); got != want {
				t.Fatalf("calls %q, want %q", got, want)
			}
			if tt.queue == "" {
				return
			}
			msg := q.published
			if q.queue != tt.queue || msg.Headers[headerAttempt] != tt.next {
				t.Fatalf("queue=%q headers=%v", q.queue, msg.Headers)
			}
			if msg.MessageId != "web:m1" || msg.CorrelationId != "req-1" || len(msg.Body) == 0 {
				t.Fatalf("properties not kept: %+v", msg)
			}
			if tt.errKind == "" {
				return
			}
			if msg.Headers[headerError] != tt.errKind || msg.Headers[headerFailedAt] == "" {
				t.Fatalf("headers %v", msg.Headers)
			}
		})
	}
}

func TestFailedRepublishNacks(t *testing.T) {
	q := &fakeQueue{failPublish: errors.New("broker down")}
	handle(t, fails(errors.New("transient")), nil, 0, q)
	if got := strings.Join(q.calls, ","); got != "publish,nack requeue=true" {
		t.Fatalf("calls %q", got)
	}
}

func TestProcessingHasDeadline(t *testing.T) {
	handle(t, func(ctx context.Context) error {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > processTimeout {
			t.Errorf("deadline %v %v", deadline, ok)
		}
		return nil
	}, nil, 0, &fakeQueue{})
}
