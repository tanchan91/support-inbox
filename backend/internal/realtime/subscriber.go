package realtime

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/redis/go-redis/v9"
)

// idleTimeout là thời gian im lặng tối đa trước khi hỏi thăm Redis.
const idleTimeout = 30 * time.Second

// Subscribe chuyển sự kiện từ Redis vào hub cho tới khi ctx bị huỷ.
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

// receive đọc từ một subscription cho tới khi nó hỏng. Tự đọc bằng ReceiveTimeout
// thay vì dùng PubSub.Channel() vì Channel() nối lại âm thầm, ta sẽ không biết
// lúc nào có thể đã lỡ sự kiện.
func receive(ctx context.Context, rdb *redis.Client, channel string, hub *Hub) error {
	pubsub := rdb.Subscribe(ctx, channel)
	defer pubsub.Close()
	// ReceiveTimeout không dừng khi ctx bị huỷ, phải đóng kết nối để nó trả về.
	stop := context.AfterFunc(ctx, func() { _ = pubsub.Close() })
	defer stop()

	pinged := false
	for {
		msg, err := pubsub.ReceiveTimeout(ctx, idleTimeout)
		if err != nil {
			// Kết nối chết mà không đóng (đứt mạng) chỉ lộ ra khi ping không có hồi âm.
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
			// Redis xác nhận đăng ký: lần đầu, hoặc vừa nối lại (kể cả do go-redis
			// tự làm). Sự kiện trong lúc mất kết nối không được gửi lại.
			if m.Kind == "subscribe" {
				hub.broadcast(resync)
			}
		case *redis.Message:
			hub.broadcast([]byte(m.Payload))
		}
	}
}
