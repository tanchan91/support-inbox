// Package draft manages the AI's suggested replies in PostgreSQL, see docs/ai.md.
package draft

import (
	"errors"
	"time"

	"support-inbox/backend/internal/ticket"
)

type Status string

const (
	StatusPending  Status = "pending"
	StatusReady    Status = "ready"
	StatusHandoff  Status = "handoff"
	StatusFailed   Status = "failed"
	StatusOff      Status = "off"
	StatusCanceled Status = "canceled"
)

// Reason says why a person has to answer.
type Reason string

const (
	ReasonNoSource     Reason = "no_source"
	ReasonNeedsAccount Reason = "needs_account"
	ReasonComplaint    Reason = "complaint"
	ReasonOther        Reason = "other"
)

type Failure string

const (
	FailureQuota       Failure = "quota"
	FailureUnavailable Failure = "unavailable"
)

// Source is a document section as it was when the draft was written.
type Source struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Heading string `json:"heading"`
	Body    string `json:"body"`
}

// Draft is what the API shows.
type Draft struct {
	ID        int64     `json:"id"`
	Status    Status    `json:"status"`
	Body      *string   `json:"body"`
	Reason    *Reason   `json:"reason"`
	Note      *string   `json:"note"`
	Error     *Failure  `json:"error"`
	Sources   []Source  `json:"sources"`
	CreatedAt time.Time `json:"createdAt"`
}

// Job is a claimed request. Revision fences off a worker whose request has since been
// replaced or taken over.
type Job struct {
	ID       int64
	TicketID int64
	Revision int
	Attempts int
	// Canceled is true when the ticket was no longer open, so there is nothing to do.
	Canceled bool
}

// Labels is how the model classified the ticket. A nil field means it gave no valid value.
type Labels struct {
	Topic  *ticket.Topic
	Urgent *bool
}

// Result is how a job ended. Only the fields that belong to Status are set, apart from
// Labels, which go with any status.
type Result struct {
	Status  Status
	Body    string
	Reason  Reason
	Note    string
	Sources []Source
	Error   Failure
	Model   string
	Labels  Labels
}

// Usage is what one run cost. The row adds up the usage of all its runs.
type Usage struct {
	ModelCalls   int
	InputTokens  int
	OutputTokens int
	Duration     time.Duration
}

var (
	ErrNoJob         = errors.New("no draft is due")
	ErrTicketNotOpen = errors.New("ticket is not open")
)
