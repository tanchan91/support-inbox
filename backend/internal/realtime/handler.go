package realtime

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"support-inbox/backend/internal/auth"
)

const (
	pingInterval = 30 * time.Second
	writeTimeout = 5 * time.Second
)

var (
	ready  = []byte(`{"type":"ready"}`)
	resync = []byte(`{"type":"resync"}`)
)

// Handler serves GET /api/ws. It must be wrapped by auth RequireUser.
func Handler(hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// By default Accept rejects an Origin from a different host. Do not turn this
		// off, or another website could open a socket with the agent's cookie.
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return // Accept already sent the error to the client
		}
		// CloseNow frees the connection if we exit without a proper Close.
		defer conn.CloseNow()

		// Subscribe before sending ready so no event slips through in between.
		events, done, ok := hub.subscribe()
		if !ok {
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
			return
		}
		defer done()

		// The socket lives much longer than a request deadline. CloseRead reads in the
		// background to handle ping/pong/close; its ctx is canceled when the connection
		// closes.
		ctx := conn.CloseRead(context.WithoutCancel(r.Context()))

		expired := time.NewTimer(time.Until(auth.SessionExpiry(r.Context())))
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
}

func write(ctx context.Context, conn *websocket.Conn, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}
