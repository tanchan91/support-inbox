package realtime

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"support-inbox/backend/internal/auth"
)

const (
	pingInterval = 30 * time.Second
	writeTimeout = 5 * time.Second
)

const (
	audienceAgent    = "agent"
	audienceCustomer = "customer"
)

var connections = promauto.NewGaugeVec(prometheus.GaugeOpts{
	Name: "websocket_connections",
	Help: "Open WebSocket connections.",
}, []string{"audience"})

var (
	ready  = []byte(`{"type":"ready"}`)
	resync = []byte(`{"type":"resync"}`)
)

// Handler serves GET /api/ws. It must be wrapped by auth RequireUser.
func Handler(hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		Serve(w, r, hub, "", 0, auth.SessionExpiry(r.Context()))
	}
}

// Serve upgrades an already authenticated request and forwards the events of one topic
// until the client leaves, the session expires or the hub closes. limit is the most
// connections the topic may have, 0 for no limit.
func Serve(w http.ResponseWriter, r *http.Request, hub *Hub, topic string, limit int, expiresAt time.Time) {
	// By default Accept rejects an Origin from a different host. Do not turn this off, or
	// another website could open a socket with the user's cookie.
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept already sent the error to the client
	}
	// CloseNow frees the connection if we exit without a proper Close.
	defer conn.CloseNow()

	// Subscribe before sending ready so no event slips through in between.
	events, done, err := hub.subscribe(topic, limit)
	if errors.Is(err, errTopicFull) {
		_ = conn.Close(websocket.StatusPolicyViolation, "too many connections")
		return
	}
	if err != nil {
		_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
		return
	}
	defer done()

	audience := audienceAgent
	if topic != "" {
		audience = audienceCustomer
	}
	open := connections.WithLabelValues(audience)
	open.Inc()
	defer open.Dec()

	// The socket lives much longer than a request deadline. CloseRead reads in the
	// background to handle ping/pong/close; its ctx is canceled when the connection
	// closes.
	ctx := conn.CloseRead(context.WithoutCancel(r.Context()))

	expired := time.NewTimer(time.Until(expiresAt))
	defer expired.Stop()
	ping := time.NewTicker(pingInterval)
	defer ping.Stop()

	if write(ctx, conn, ready) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-expired.C:
			_ = conn.Close(websocket.StatusPolicyViolation, "session expired")
			return
		case <-ping.C:
			pingCtx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return
			}
		case event, ok := <-events:
			if !ok {
				if hub.isClosed() {
					_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
				} else {
					_ = conn.Close(websocket.StatusTryAgainLater, "client too slow")
				}
				return
			}
			if write(ctx, conn, event) != nil {
				return
			}
		}
	}
}

func write(ctx context.Context, conn *websocket.Conn, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}
