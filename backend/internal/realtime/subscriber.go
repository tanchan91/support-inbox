package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/redis/go-redis/v9"
)

// idleTimeout is the longest silence before we ping Redis.
const idleTimeout = 30 * time.Second

// lookupTimeout is short: the lookup holds up the events behind it.
const lookupTimeout = 500 * time.Millisecond

var changed = []byte(`{"type":"changed"}`)

// Fanout says who hears about an event.
type Fanout struct {
	Agents *Hub
	// Chat is nil when there is no web chat.
	Chat *Hub
	// RefOf returns the chat customer of a ticket, or "" if it is not a chat ticket.
	RefOf func(ctx context.Context, ticketID int64) (string, error)
}

func (f Fanout) resync() {
	f.Agents.broadcast(resync)
	if f.Chat != nil {
		f.Chat.broadcast(resync)
	}
}

// ticketChanged tells the agents first, so they never wait for the lookup.
func (f Fanout) ticketChanged(ctx context.Context, payload []byte, logger *slog.Logger) {
	f.Agents.broadcast(payload)
	if f.Chat == nil || f.Chat.isEmpty() {
		return
	}
	var e event
	if err := json.Unmarshal(payload, &e); err != nil || e.TicketID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	ref, err := f.RefOf(ctx, e.TicketID)
	if err != nil {
		// We cannot tell whose event this was, so have every chat window reload.
		logger.Warn("find chat customer", "ticket_id", e.TicketID, "error", err)
		f.Chat.broadcast(resync)
		return
	}
	if ref != "" {
		// Customers get no ticket id: tickets are internal.
		f.Chat.publish(ref, changed)
	}
}

// Subscribe forwards events from Redis into the hubs until ctx is canceled.
func Subscribe(ctx context.Context, rdb *redis.Client, channel string, fanout Fanout, logger *slog.Logger) {
	for ctx.Err() == nil {
		err := receive(ctx, rdb, channel, fanout, logger)
		if ctx.Err() != nil {
			return
		}
		logger.Warn("redis subscription lost", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// receive reads from one subscription until it breaks. It reads with ReceiveTimeout
// itself instead of using PubSub.Channel(), because Channel() reconnects silently and
// we would not know when events might have been missed.
func receive(ctx context.Context, rdb *redis.Client, channel string, fanout Fanout, logger *slog.Logger) error {
	pubsub := rdb.Subscribe(ctx, channel)
	defer pubsub.Close()
	// ReceiveTimeout does not stop when ctx is canceled; close the connection so it
	// returns.
	stop := context.AfterFunc(ctx, func() { _ = pubsub.Close() })
	defer stop()

	pinged := false
	for {
		msg, err := pubsub.ReceiveTimeout(ctx, idleTimeout)
		if err != nil {
			// A connection that dies without closing (network cut) only shows up when a
			// ping gets no reply.
			var netErr net.Error
			if !errors.As(err, &netErr) || !netErr.Timeout() || pinged {
				return err
			}
			if err := pubsub.Ping(ctx); err != nil {
				return err
			}
			pinged = true
			continue
		}
		pinged = false
		switch m := msg.(type) {
		case *redis.Subscription:
			// Redis confirmed a subscription: the first one, or after a reconnect
			// (including one done by go-redis itself). Events from the disconnected
			// period are not sent again.
			if m.Kind == "subscribe" {
				fanout.resync()
			}
		case *redis.Message:
			fanout.ticketChanged(ctx, []byte(m.Payload), logger)
		}
	}
}
