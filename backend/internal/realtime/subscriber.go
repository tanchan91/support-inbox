package realtime

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/redis/go-redis/v9"
)

// idleTimeout is the longest silence before we ping Redis.
const idleTimeout = 30 * time.Second

// Subscribe forwards events from Redis into the hub until ctx is canceled.
func Subscribe(ctx context.Context, rdb *redis.Client, channel string, hub *Hub, logger *slog.Logger) {
	for ctx.Err() == nil {
		err := receive(ctx, rdb, channel, hub)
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
func receive(ctx context.Context, rdb *redis.Client, channel string, hub *Hub) error {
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
				hub.broadcast(resync)
			}
		case *redis.Message:
			hub.broadcast([]byte(m.Payload))
		}
	}
}
