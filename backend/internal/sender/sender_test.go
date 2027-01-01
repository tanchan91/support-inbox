package sender

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/mailer"
	"support-inbox/backend/internal/smtptest"
	"support-inbox/backend/internal/ticket"
)

// fake is the database, the tickets and the notifier; steps records the order of writes.
type fake struct {
	attempts   int
	steps      []string
	reopenErr  error
	retryAfter time.Duration
	reason     conversation.DeliveryError
}

func (f *fake) ClaimPending(context.Context, time.Time, time.Duration) (conversation.Message, error) {
	return conversation.Message{
		ID: "m1", TicketID: 1, Body: "chào", Delivery: &conversation.Delivery{Attempts: f.attempts},
	}, nil
}

func (f *fake) LatestInboundExternalID(context.Context, int64) (string, error) { return "", nil }

func (f *fake) MarkSent(context.Context, string, int) error {
	f.steps = append(f.steps, "sent")
	return nil
}

func (f *fake) MarkFailed(_ context.Context, _ string, _ int, reason conversation.DeliveryError) error {
	f.reason = reason
	f.steps = append(f.steps, "failed")
	return nil
}

func (f *fake) ScheduleRetry(_ context.Context, _ string, _ int, at time.Time) error {
	f.retryAfter = time.Until(at)
	f.steps = append(f.steps, "retry")
	return nil
}

func (f *fake) Get(context.Context, int64) (ticket.Ticket, error) {
	return ticket.Ticket{ID: 1, CustomerEmail: "a@example.com", Subject: "Hỏi"}, nil
}

func (f *fake) Reopen(context.Context, int64) error {
	f.steps = append(f.steps, "reopen")
	return f.reopenErr
}

func (f *fake) TicketChanged(context.Context, int64) { f.steps = append(f.steps, "notify") }

type mailFunc func() error

func (m mailFunc) Send(context.Context, mailer.Message) error { return m() }

// permanent gets a real permanent error out of the mailer.
func permanent(t *testing.T) error {
	t.Helper()
	server := smtptest.New(t)
	server.Answer(func(stage, _ string) string {
		if stage == smtptest.Rcpt {
			return "550 no"
		}
		return ""
	})
	return mailer.New(mailer.Config{Addr: server.Addr}).Send(context.Background(), mailer.Message{To: "a@example.com"})
}

func TestOutcomes(t *testing.T) {
	transient := errors.New("connection refused")
	tests := []struct {
		name     string
		attempts int
		send     mailFunc
		reopen   error
		steps    []string
		reason   conversation.DeliveryError
		delay    time.Duration
	}{
		{"accepted", 1, func() error { return nil }, nil, []string{"sent", "notify"}, "", 0},
		{"first failure", 1, func() error { return transient }, nil, []string{"retry"}, "", 5 * time.Second},
		{"fourth failure", 4, func() error { return transient }, nil, []string{"retry"}, "", 10 * time.Minute},
		{"out of retries", 5, func() error { return transient }, nil,
			[]string{"reopen", "failed", "notify"}, conversation.ErrorUnreachable, 0},
		{"refused", 1, func() error { return permanent(t) }, nil,
			[]string{"reopen", "failed", "notify"}, conversation.ErrorRejected, 0},
		// The message must stay pending if the ticket could not be reopened.
		{"reopen fails", 5, func() error { return transient }, errors.New("postgres down"), []string{"reopen"}, "", 0},
		{"panic", 1, func() error { panic("bug") }, nil, []string{"retry"}, "", 5 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fake{attempts: tt.attempts, reopenErr: tt.reopen}
			s := New(f, f, tt.send, f, DefaultTiming, slog.New(slog.DiscardHandler))
			worked, err := s.sendNext()
			if !worked || (err != nil) != (tt.reopen != nil) {
				t.Fatalf("worked=%v err=%v", worked, err)
			}
			if !slices.Equal(f.steps, tt.steps) || f.reason != tt.reason {
				t.Fatalf("steps=%v reason=%q", f.steps, f.reason)
			}
			if tt.delay != 0 && (f.retryAfter > tt.delay || f.retryAfter < tt.delay-time.Second) {
				t.Fatalf("retry after %v, want %v", f.retryAfter, tt.delay)
			}
		})
	}
}

// Shutting down must finish the message being sent, and take no new one.
func TestRunFinishesCurrentMessage(t *testing.T) {
	f := &fake{attempts: 1}
	started, release := make(chan struct{}), make(chan struct{})
	calls := 0
	s := New(f, f, mailFunc(func() error {
		calls++
		close(started)
		<-release
		return nil
	}), f, DefaultTiming, slog.New(slog.DiscardHandler))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx)
	}()
	<-started
	cancel()
	select {
	case <-done:
		t.Fatal("Run returned while a message was being sent")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	<-done
	if calls != 1 || !slices.Equal(f.steps, []string{"sent", "notify"}) {
		t.Fatalf("calls=%d steps=%v", calls, f.steps)
	}
}

// flaky fails the first claim, like a database that is briefly down.
type flaky struct {
	*fake
	claims int
	done   chan struct{}
}

func (f *flaky) ClaimPending(ctx context.Context, now time.Time, lease time.Duration) (conversation.Message, error) {
	f.claims++
	switch f.claims {
	case 1:
		return conversation.Message{}, errors.New("mongo down")
	case 2:
		return f.fake.ClaimPending(ctx, now, lease)
	case 3:
		close(f.done)
	}
	return conversation.Message{}, conversation.ErrNotFound
}

func TestRunSurvivesDatabaseOutage(t *testing.T) {
	f := &flaky{fake: &fake{attempts: 1}, done: make(chan struct{})}
	timing := DefaultTiming
	timing.Poll = time.Millisecond
	s := New(f, f.fake, mailFunc(func() error { return nil }), f.fake, timing, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		s.Run(ctx)
	}()
	<-f.done
	cancel()
	<-stopped
	if !slices.Equal(f.steps, []string{"sent", "notify"}) {
		t.Fatalf("steps=%v", f.steps)
	}
}
