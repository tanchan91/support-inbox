package database

import (
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
)

// NewRedis không ping: Redis chỉ là phần phụ, thiếu nó tiến trình vẫn phải chạy.
func NewRedis(url string) (*redis.Client, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("redis config: %w", err)
	}
	// Mặc định go-redis bỏ qua deadline của context khi đọc ghi mạng. Bật lên để
	// Redis treo không làm request chờ lâu hơn hạn ta đặt.
	opts.ContextTimeoutEnabled = true
	opts.DialTimeout = time.Second
	// Tính năng dành riêng cho Redis Cloud/Enterprise, tắt để khỏi log cảnh báo.
	opts.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
	return redis.NewClient(opts), nil
}
