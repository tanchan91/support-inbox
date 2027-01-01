// Package worker processes messages from the queue and decides where failed ones go.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	amqp "github.com/rabbitmq/amqp091-go"

	"support-inbox/backend/internal/broker"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/inbox"
)

const (
	processTimeout = 10 * time.Second
	publishTimeout = 5 * time.Second

	headerAttempt  = "x-attempt"
	headerError    = "x-error"
	headerFailedAt = "x-failed-at"
)

var errPanic = errors.New("panic while processing message")

// Values of the result label.
const (
	resultProcessed = "processed"
	resultDuplicate = "duplicate"
	resultRetry     = "retry"
	resultDead      = "dead"
)

var (
	messagesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "inbound_messages_total",
		Help: "Attempts to process an inbound message.",
	}, []string{"result"})
	latency = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "inbound_latency_seconds",
		Help: "Time from intake receiving a new message until it is stored.",
		// Reaches past the retry delays.
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 150, 300, 900},
	})
)

func init() {
	for _, result := range []string{resultProcessed, resultDuplicate, resultRetry, resultDead} {
		messagesTotal.WithLabelValues(result)
	}
}

type Receiver interface {
	ReceiveInbound(ctx context.Context, in inbound.Message, receivedAt time.Time) (inbox.Received, error)
}

type Publisher interface {
	Publish(ctx context.Context, queue string, msg amqp.Publishing) error
}

type Handler struct {
	receiver  Receiver
	publisher Publisher
	topology  broker.Topology
	logger    *slog.Logger
	// nackPause keeps a message that could not be moved from looping nonstop.
	nackPause time.Duration
}

func New(receiver Receiver, publisher Publisher, topology broker.Topology, logger *slog.Logger) *Handler {
	return &Handler{receiver: receiver, publisher: publisher, topology: topology, logger: logger, nackPause: time.Second}
}

// Handle processes one message, then acks it, moves it to retry/dead, or nacks it.
// It takes no ctx: during shutdown, a message being processed must still be finished.
func (h *Handler) Handle(d amqp.Delivery) {
	logger := h.logger.With("message_id", d.MessageId, "correlation_id", d.CorrelationId)

	result, receivedAt, err := h.process(d.Body)
	if err == nil {
		if result.Duplicate {
			messagesTotal.WithLabelValues(resultDuplicate).Inc()
		} else {
			messagesTotal.WithLabelValues(resultProcessed).Inc()
			latency.Observe(time.Since(receivedAt).Seconds())
		}
		logger.Info("message processed", "ticket_id", result.TicketID, "duplicate", result.Duplicate)
		h.ack(d, logger)
		return
	}

	queue, headers := h.route(d, err)
	logger.Warn("message failed", "error", err, "next_queue", queue)

	// A separate context: the processing deadline may have passed, which can be the very
	// reason the message failed.
	ctx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()
	// Ack the original only after the new copy is confirmed, so the message is never lost.
	err = h.publisher.Publish(ctx, queue, amqp.Publishing{
		ContentType:   d.ContentType,
		MessageId:     d.MessageId,
		CorrelationId: d.CorrelationId,
		Headers:       headers,
		Body:          d.Body,
	})
	if err != nil {
		logger.Error("move message", "next_queue", queue, "error", err)
		// It goes back to the main queue, so it will be tried again.
		messagesTotal.WithLabelValues(resultRetry).Inc()
		time.Sleep(h.nackPause)
		if err := d.Nack(false, true); err != nil {
			logger.Warn("nack", "error", err)
		}
		return
	}
	if queue == h.topology.Dead() {
		messagesTotal.WithLabelValues(resultDead).Inc()
	} else {
		messagesTotal.WithLabelValues(resultRetry).Inc()
	}
	h.ack(d, logger)
}

func (h *Handler) process(body []byte) (result inbox.Received, receivedAt time.Time, err error) {
	// A message that causes a panic must not kill the process and the other messages
	// being processed.
	defer func() {
		if p := recover(); p != nil {
			h.logger.Error("panic", "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("%w: %v", errPanic, p)
		}
	}()
	envelope, err := inbound.DecodeEnvelope(body)
	if err != nil {
		return result, receivedAt, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), processTimeout)
	defer cancel()
	result, err = h.receiver.ReceiveInbound(ctx, envelope.Message, envelope.ReceivedAt)
	return result, envelope.ReceivedAt, err
}

// classify returns a short error name (with no message content) and says whether
// the failure is permanent, meaning a retry would not help.
func classify(err error) (kind string, permanent bool) {
	var invalid inbound.ValidationError
	switch {
	case errors.Is(err, inbound.ErrInvalidEnvelope):
		return "invalid_envelope", true
	case errors.Is(err, inbound.ErrUnsupportedVersion):
		return "unsupported_version", true
	case errors.As(err, &invalid):
		return "invalid_message", true
	case errors.Is(err, errPanic):
		return "panic", false
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", false
	default:
		return "processing_failed", false
	}
}

// route picks the next queue for a failed message, and the headers to send with it.
func (h *Handler) route(d amqp.Delivery, err error) (queue string, headers amqp.Table) {
	n := attempt(d.Headers)
	kind, permanent := classify(err)
	if !permanent && n < len(h.topology.RetryDelays) {
		return h.topology.Retry(n + 1), amqp.Table{headerAttempt: int32(n + 1)}
	}
	return h.topology.Dead(), amqp.Table{
		headerAttempt:  int32(n),
		headerError:    kind,
		headerFailedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

// attempt reads the number of retries so far; a new message does not have this header.
func attempt(headers amqp.Table) int {
	n, _ := headers[headerAttempt].(int32)
	return max(int(n), 0)
}

// ack: if it fails (connection lost), the message is redelivered and recognized as a
// duplicate.
func (h *Handler) ack(d amqp.Delivery, logger *slog.Logger) {
	if err := d.Ack(false); err != nil {
		logger.Warn("ack", "error", err)
	}
}
