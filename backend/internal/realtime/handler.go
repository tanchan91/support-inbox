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

// Handler phục vụ GET /api/ws. Phải được bọc bởi auth RequireUser.
func Handler(hub *Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Accept mặc định từ chối Origin khác host. Đừng tắt: nếu không, trang web
		// khác có thể mở socket kèm cookie của nhân viên.
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return // Accept đã trả lỗi cho client
		}
		// CloseNow giải phóng kết nối nếu thoát mà chưa Close đàng hoàng.
		defer conn.CloseNow()

		// Đăng ký trước khi gửi ready để không lọt sự kiện nào ở giữa.
		events, done, ok := hub.subscribe()
		if !ok {
			_ = conn.Close(websocket.StatusGoingAway, "server shutting down")
			return
		}
		defer done()

		// Socket sống lâu hơn nhiều so với hạn của một request. CloseRead đọc ở nền
		// để xử lý ping/pong/close; ctx của nó bị huỷ khi kết nối đóng.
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
