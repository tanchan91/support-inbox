// Package assistant drafts replies to customers: it searches the shop's documents, lets
// a language model choose tools until it ends the job, and checks what the model says.
// See docs/ai.md.
package assistant

import (
	"context"
	"errors"
	"time"
)

// Model is a language model that answers by calling tools.
type Model interface {
	Name() string
	// Generate makes exactly one call to the model. On an error the reply still carries
	// the token counts when the model reported them.
	Generate(ctx context.Context, req Request) (Reply, error)
}

type Request struct {
	System  string
	History []Turn
	Tools   []Tool
	// Allowed names the tools the model may call this time; it must call one of them.
	Allowed []string
}

type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any // JSON Schema of the arguments
}

// Turn is one entry of the history; exactly one field is set.
type Turn struct {
	User    string       // text we wrote
	Model   any          // Reply.Raw of an earlier turn, sent back as it was
	Results []ToolResult // what the calls of that turn returned
}

type Call struct {
	ID   string
	Name string
	Args map[string]any
}

type ToolResult struct {
	ID       string
	Name     string
	Response map[string]any
}

type Reply struct {
	Calls []Call // empty when the model produced no usable call
	// Raw is the model's turn in the adapter's own form. It can carry data that must come
	// back unchanged, such as thought signatures.
	Raw          any
	InputTokens  int
	OutputTokens int
}

// ErrBlocked means the model refused the request; asking again gives the same answer.
var ErrBlocked = errors.New("model refused to answer")

// ModelError is a failed model call. Other errors are treated as temporary.
type ModelError struct {
	Err       error
	Permanent bool // a retry cannot succeed, such as a wrong key
	Quota     bool // out of calls
	Daily     bool // out of calls for the day
	// RetryAfter is how long the service asked us to wait, or 0.
	RetryAfter time.Duration
}

func (e *ModelError) Error() string { return e.Err.Error() }

func (e *ModelError) Unwrap() error { return e.Err }
