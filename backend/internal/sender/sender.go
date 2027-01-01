// Package sender delivers the replies waiting in MongoDB by email, see docs/channels.md.
package sender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/mailer"
	"support-inbox/backend/internal/ticket"
)

// databaseTimeout bounds the database work around one message.
const databaseTimeout = 10 * time.Second

// Values of the result label.
const (
	resultSent   = "sent"
	resultRetry  = "retry"
	resultFailed = "failed"
)

var (
	deliveriesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "deliveries_total",
		Help: "Attempts to send a reply by email.",
	}, []string{"result"})
	deliveryLatency = promauto.NewHistogram(prometheus.HistogramOpts{
		Name: "delivery_latency_seconds",
		Help: "Time from the agent sending a reply until the mail server accepted it.",
		// The sender polls every second and the retry delays add up to about 13 minutes.
		Buckets: []float64{.1, .25, .5, 1, 2.5, 5, 10, 30, 60, 150, 300, 900, 1800},
	})
)

func init() {
	for _, result := range []string{resultSent, resultRetry, resultFailed} {
		deliveriesTotal.WithLabelValues(result)
	}
}

type Messages interface {
	ClaimPending(ctx context.Context, now time.Time, lease time.Duration) (conversation.Message, error)
	MarkSent(ctx context.Context, id string, attempts int) error
	MarkFailed(ctx context.Context, id string, attempts int, reason conversation.DeliveryError) error
	ScheduleRetry(ctx context.Context, id string, attempts int, at time.Time) error
	LatestInboundExternalID(ctx context.Context, ticketID int64) (string, error)
}

type Tickets interface {
	Get(ctx context.Context, id int64) (ticket.Ticket, error)
	Reopen(ctx context.Context, id int64) error
}

type Mailer interface {
	Send(ctx context.Context, m mailer.Message) error
}

type Notifier interface {
	TicketChanged(ctx context.Context, ticketID int64)
}

// Timing is configurable so that tests do not wait for minutes.
type Timing struct {
	Poll        time.Duration
	Lease       time.Duration // must be longer than one attempt can take
	RetryDelays []time.Duration
}

var DefaultTiming = Timing{
	Poll:        time.Second,
	Lease:       time.Minute,
	RetryDelays: []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute},
}

type Sender struct {
	messages Messages
	tickets  Tickets
	mailer   Mailer
	notifier Notifier
	timing   Timing
	logger   *slog.Logger
}

func New(messages Messages, tickets Tickets, mailer Mailer, notifier Notifier, timing Timing, logger *slog.Logger) *Sender {
	return &Sender{messages: messages, tickets: tickets, mailer: mailer, notifier: notifier, timing: timing, logger: logger}
}

// Run sends one message at a time until ctx is canceled. A message already taken is
// finished first, which is why the work itself does not use ctx.
func (s *Sender) Run(ctx context.Context) {
	for ctx.Err() == nil {
		worked, err := s.sendNext()
		if err != nil {
			s.logger.Warn("send next message", "error", err)
		} else if worked {
			continue // there may be more waiting
		}
		select {
		case <-ctx.Done():
		case <-time.After(s.timing.Poll):
		}
	}
}

// sendNext handles at most one message; worked is false when none was due. If it returns
// an error, the message stays pending and is taken again when its lease ends.
func (s *Sender) sendNext() (worked bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			s.logger.Error("panic", "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	m, err := s.messages.ClaimPending(ctx, time.Now(), s.timing.Lease)
	if errors.Is(err, conversation.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim: %w", err)
	}
	email, err := s.compose(ctx, m)
	if err != nil {
		return true, fmt.Errorf("compose message %s: %w", m.ID, err)
	}

	sendErr := s.send(email)

	// A new deadline: sending may have used up most of the previous one.
	ctx, cancel = context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	if err := s.record(ctx, m, sendErr); err != nil {
		return true, fmt.Errorf("record result of message %s: %w", m.ID, err)
	}
	return true, nil
}

func (s *Sender) compose(ctx context.Context, m conversation.Message) (mailer.Message, error) {
	t, err := s.tickets.Get(ctx, m.TicketID)
	if err != nil {
		return mailer.Message{}, fmt.Errorf("get ticket: %w", err)
	}
	inReplyTo, err := s.messages.LatestInboundExternalID(ctx, m.TicketID)
	if err != nil && !errors.Is(err, conversation.ErrNotFound) {
		return mailer.Message{}, fmt.Errorf("find latest inbound: %w", err)
	}
	return mailer.Message{
		ID:        m.ID,
		To:        t.CustomerEmail,
		Subject:   t.Subject,
		Body:      m.Body,
		AgentName: m.AuthorName,
		InReplyTo: inReplyTo,
	}, nil
}

// send turns a panic into an ordinary failure, so a message that triggers a bug uses up
// its retries instead of being taken again forever.
func (s *Sender) send(m mailer.Message) (err error) {
	defer func() {
		if p := recover(); p != nil {
			s.logger.Error("panic while sending", "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return s.mailer.Send(context.Background(), m)
}

// record stores the outcome of one attempt.
func (s *Sender) record(ctx context.Context, m conversation.Message, sendErr error) error {
	attempts := m.Delivery.Attempts
	logger := s.logger.With("message_id", m.ID, "ticket_id", m.TicketID, "attempt", attempts)

	if sendErr == nil {
		// Counted before storing the result: the email is gone either way.
		deliveriesTotal.WithLabelValues(resultSent).Inc()
		deliveryLatency.Observe(time.Since(m.CreatedAt).Seconds())
		if err := s.messages.MarkSent(ctx, m.ID, attempts); err != nil {
			return err
		}
		logger.Info("email sent")
		s.notifier.TicketChanged(ctx, m.TicketID)
		return nil
	}

	permanent := mailer.IsPermanent(sendErr)
	if !permanent && attempts <= len(s.timing.RetryDelays) {
		logger.Warn("send failed, will retry", "error", sendErr)
		deliveriesTotal.WithLabelValues(resultRetry).Inc()
		return s.messages.ScheduleRetry(ctx, m.ID, attempts, time.Now().Add(s.timing.RetryDelays[attempts-1]))
	}

	reason := conversation.ErrorUnreachable
	if permanent {
		reason = conversation.ErrorRejected
	}
	logger.Warn("send failed for good", "error", sendErr, "reason", reason)
	deliveriesTotal.WithLabelValues(resultFailed).Inc()
	// Reopen first: if we die in between, the message is still pending and is handled
	// again. The other order could leave a "replied" ticket whose reply never arrived.
	if err := s.tickets.Reopen(ctx, m.TicketID); err != nil {
		return fmt.Errorf("reopen ticket: %w", err)
	}
	if err := s.messages.MarkFailed(ctx, m.ID, attempts, reason); err != nil {
		return err
	}
	s.notifier.TicketChanged(ctx, m.TicketID)
	return nil
}
