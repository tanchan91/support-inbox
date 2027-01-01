package assistant

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/ticket"
)

const (
	// databaseTimeout bounds the database work around one job.
	databaseTimeout = 10 * time.Second
	// recentMessages is how much of the conversation the model sees.
	recentMessages = 20
)

type Jobs interface {
	Claim(ctx context.Context, lease time.Duration) (draft.Job, error)
	Finish(ctx context.Context, job draft.Job, res draft.Result, usage draft.Usage) (bool, error)
	Retry(ctx context.Context, job draft.Job, delay time.Duration, usage draft.Usage) error
}

type Tickets interface {
	Get(ctx context.Context, id int64) (ticket.Ticket, error)
}

type Messages interface {
	ListByTicket(ctx context.Context, ticketID int64, limit int) ([]conversation.Message, error)
}

// Notifier tells the open clients that a ticket has just changed.
type Notifier interface {
	TicketChanged(ctx context.Context, ticketID int64)
}

// Timing is configurable so that tests do not wait for minutes.
type Timing struct {
	Poll        time.Duration
	Lease       time.Duration // a run is cut off shortly before it ends
	RetryDelays []time.Duration
}

var DefaultTiming = Timing{
	Poll:        time.Second,
	Lease:       2 * time.Minute,
	RetryDelays: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute},
}

// Loop works through the draft requests one at a time.
type Loop struct {
	jobs     Jobs
	tickets  Tickets
	messages Messages
	notifier Notifier
	agent    *Agent // nil when AI is turned off
	timing   Timing
	logger   *slog.Logger
}

// NewLoop takes a nil agent when no model is configured: requests are then closed as off.
func NewLoop(jobs Jobs, tickets Tickets, messages Messages, notifier Notifier, agent *Agent, timing Timing, logger *slog.Logger) *Loop {
	return &Loop{jobs: jobs, tickets: tickets, messages: messages, notifier: notifier, agent: agent, timing: timing, logger: logger}
}

// Run processes jobs until ctx is canceled. A job cut off by that is given back.
func (l *Loop) Run(ctx context.Context) {
	for ctx.Err() == nil {
		worked, err := l.next(ctx)
		if err != nil {
			l.logger.Warn("draft job", "error", err)
		} else if worked {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(l.timing.Poll):
		}
	}
}

// next handles at most one job; worked is false when none was due. If it returns an
// error, the job is taken again when its lease ends.
func (l *Loop) next(ctx context.Context) (worked bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			l.logger.Error("panic", "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()

	// Database work does not use ctx: shutting down must not lose a result.
	dbCtx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	job, err := l.jobs.Claim(dbCtx, l.timing.Lease)
	if errors.Is(err, draft.ErrNoJob) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim: %w", err)
	}
	logger := l.logger.With("draft_id", job.ID, "ticket_id", job.TicketID, "attempt", job.Attempts)

	switch {
	case job.Canceled:
		l.notifier.TicketChanged(dbCtx, job.TicketID)
		return true, nil
	case l.agent == nil:
		return true, l.finish(job, draft.Result{Status: draft.StatusOff}, draft.Usage{}, logger)
	case job.Attempts > len(l.timing.RetryDelays)+1:
		// Earlier attempts never reported back, so a job that kills the process ends.
		return true, l.finish(job, draft.Result{Status: draft.StatusFailed, Error: draft.FailureUnavailable}, draft.Usage{}, logger)
	}

	c, err := l.load(dbCtx, job.TicketID)
	if err != nil {
		return true, err
	}
	if Query(c.Messages) == "" {
		return true, l.finish(job, draft.Result{Status: draft.StatusCanceled}, draft.Usage{}, logger)
	}

	runCtx, stop := context.WithTimeout(ctx, l.timing.Lease-l.timing.Lease/10)
	defer stop()
	res, usage, err := l.agent.Run(runCtx, c)
	if err == nil {
		return true, l.finish(job, res, usage, logger)
	}

	delay, failure := l.plan(job.Attempts, err)
	if ctx.Err() != nil {
		delay, failure = 0, "" // we are shutting down; another process can start at once
	}
	if failure != "" {
		logger.Warn("draft failed", "error", err, "failure", failure)
		return true, l.finish(job, draft.Result{Status: draft.StatusFailed, Error: failure, Model: res.Model}, usage, logger)
	}
	logger.Warn("draft failed, will retry", "error", err, "delay", delay)
	dbCtx, cancel = context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	if err := l.jobs.Retry(dbCtx, job, delay, usage); err != nil {
		return true, fmt.Errorf("schedule retry: %w", err)
	}
	return true, nil
}

// plan says how long to wait before retrying, or how the job failed for good.
func (l *Loop) plan(attempts int, err error) (delay time.Duration, failure draft.Failure) {
	var me *ModelError
	if !errors.As(err, &me) {
		me = &ModelError{}
	}
	switch {
	case me.Permanent:
		return 0, draft.FailureUnavailable
	case me.Daily:
		// Not coming back today, and failed calls may count against the quota too.
		return 0, draft.FailureQuota
	case attempts <= len(l.timing.RetryDelays):
		return max(l.timing.RetryDelays[attempts-1], me.RetryAfter), ""
	case me.Quota:
		return 0, draft.FailureQuota
	default:
		return 0, draft.FailureUnavailable
	}
}

func (l *Loop) finish(job draft.Job, res draft.Result, usage draft.Usage, logger *slog.Logger) error {
	// A new deadline: generating may have taken longer than the previous one.
	ctx, cancel := context.WithTimeout(context.Background(), databaseTimeout)
	defer cancel()
	stored, err := l.jobs.Finish(ctx, job, res, usage)
	if err != nil {
		return fmt.Errorf("store result: %w", err)
	}
	if !stored {
		logger.Info("draft discarded, the request changed meanwhile")
		return nil
	}
	logger.Info("draft finished", "status", res.Status, "model_calls", usage.ModelCalls)
	l.notifier.TicketChanged(ctx, job.TicketID)
	return nil
}

// load reads what the model is shown. It takes nothing about who the customer is.
func (l *Loop) load(ctx context.Context, ticketID int64) (Conversation, error) {
	t, err := l.tickets.Get(ctx, ticketID)
	if err != nil {
		return Conversation{}, fmt.Errorf("get ticket: %w", err)
	}
	messages, err := l.messages.ListByTicket(ctx, ticketID, recentMessages)
	if err != nil {
		return Conversation{}, fmt.Errorf("list messages: %w", err)
	}
	c := Conversation{Subject: t.Subject}
	for _, m := range messages {
		c.Messages = append(c.Messages, Message{FromCustomer: m.Direction == conversation.Inbound, Body: m.Body})
	}
	return c, nil
}
