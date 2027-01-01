// Package realtime carries "ticket changed" notifications from where data is written,
// through Redis pub/sub, to browsers with an open WebSocket.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// Channel is the Redis channel shared by api and worker.
const Channel = "tickets.events"

// publishTimeout is small because the user is waiting for the response to an operation
// that has already been written.
const publishTimeout = 300 * time.Millisecond

// event deliberately carries no content: on receiving it, the browser reloads through
// the API.
type event struct {
	Type     string `json:"type"`
	TicketID int64  `json:"ticketId,omitempty"`
}

type Publisher struct {
	rdb     *redis.Client
	channel string
	logger  *slog.Logger
}

func NewPublisher(rdb *redis.Client, channel string, logger *slog.Logger) *Publisher {
	return &Publisher{rdb: rdb, channel: channel, logger: logger}
}

// TicketChanged returns no error: the event is only a hint, and if it is lost, polling
// makes up for it.
func (p *Publisher) TicketChanged(ctx context.Context, ticketID int64) {
	// The data is already written, so a client disconnect must not cancel the
	// notification too.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()
	payload, err := json.Marshal(event{Type: "ticket.changed", TicketID: ticketID})
	if err == nil {
		err = p.rdb.Publish(ctx, p.channel, payload).Err()
	}
	if err != nil {
		p.logger.Warn("publish ticket event", "ticket_id", ticketID, "error", err)
	}
}
