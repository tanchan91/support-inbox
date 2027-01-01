// Package realtime đưa thông báo "ticket đã đổi" từ nơi ghi dữ liệu, qua Redis
// pub/sub, tới trình duyệt đang mở WebSocket.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// Channel là kênh Redis chung của api và worker.
const Channel = "tickets.events"

// publishTimeout nhỏ vì người dùng đang chờ phản hồi của thao tác đã ghi xong.
const publishTimeout = 300 * time.Millisecond

// event cố ý không chứa nội dung: trình duyệt nhận được thì tải lại qua API.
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

// TicketChanged không trả lỗi: sự kiện chỉ là lời nhắc, mất thì polling bù lại.
func (p *Publisher) TicketChanged(ctx context.Context, ticketID int64) {
	// Dữ liệu đã ghi xong, nên client ngắt kết nối không được huỷ luôn thông báo.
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
