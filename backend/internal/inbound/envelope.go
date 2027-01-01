package inbound

import (
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
)

const version = 1

var (
	ErrInvalidEnvelope    = errors.New("invalid envelope")
	ErrUnsupportedVersion = errors.New("unsupported envelope version")
)

// Envelope is the content of a message in the queue, see docs/messaging.md.
type Envelope struct {
	Version    int       `json:"version"`
	ReceivedAt time.Time `json:"receivedAt"`
	Message    Message   `json:"message"`
}

// NewEnvelope truncates the time to milliseconds because MongoDB stores no finer than
// that. If PostgreSQL kept microseconds, the ticket's time comparisons would be wrong.
func NewEnvelope(m Message, receivedAt time.Time) Envelope {
	return Envelope{Version: version, ReceivedAt: receivedAt.UTC().Truncate(time.Millisecond), Message: m}
}

// DecodeEnvelope reads a body taken from the queue.
func DecodeEnvelope(body []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(body, &e); err != nil {
		return Envelope{}, ErrInvalidEnvelope
	}
	if e.Version != version {
		return Envelope{}, ErrUnsupportedVersion
	}
	if e.ReceivedAt.IsZero() {
		return Envelope{}, ErrInvalidEnvelope
	}
	return e, nil
}

// MessageID is used for the AMQP message_id property. That property is at most 255
// bytes, and a Vietnamese externalId can be longer than that, so it must be truncated.
// Truncating does not affect deduplication: the worker reads the full externalId from
// the body.
func (e Envelope) MessageID() string {
	id := e.Message.Channel + ":" + e.Message.ExternalID
	if len(id) <= 255 {
		return id
	}
	end := 255
	for !utf8.RuneStart(id[end]) {
		end--
	}
	return id[:end]
}
