package worker

import (
	"context"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"support-inbox/backend/internal/broker"
)

// ReplayDead đưa các tin đang nằm trong queue dead về queue chính và trả về số lượng.
func ReplayDead(ctx context.Context, client *broker.Client, topology broker.Topology) (int, error) {
	// Lệnh chạy tay: báo lỗi sớm thay vì chờ mãi khi RabbitMQ không chạy.
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ch, err := client.Channel(connectCtx)
	if err != nil {
		return 0, err
	}
	// Đóng channel sẽ trả lại queue mọi tin đã lấy mà chưa ack.
	defer ch.Close()

	queue, err := ch.QueueDeclarePassive(topology.Dead(), true, false, false, false, nil)
	if err != nil {
		return 0, fmt.Errorf("inspect dead queue: %w", err)
	}
	// Chỉ chuyển số tin có lúc bắt đầu: tin hỏng vừa replay có thể quay lại dead
	// ngay, lấy tới khi queue rỗng sẽ lặp mãi.
	moved := 0
	for moved < queue.Messages {
		d, ok, err := ch.Get(topology.Dead(), false)
		if err != nil {
			return moved, fmt.Errorf("get: %w", err)
		}
		if !ok {
			break
		}
		err = republish(ctx, client, topology.Main(), amqp.Publishing{
			ContentType:   d.ContentType,
			MessageId:     d.MessageId,
			CorrelationId: d.CorrelationId,
			Headers:       amqp.Table{headerAttempt: int32(0)},
			Body:          d.Body,
		})
		if err != nil {
			return moved, fmt.Errorf("publish: %w", err)
		}
		if err := d.Ack(false); err != nil {
			return moved, fmt.Errorf("ack: %w", err)
		}
		moved++
	}
	return moved, nil
}

// republish đặt hạn cho từng tin, không đặt cho cả lệnh: queue dead có thể rất dài.
func republish(ctx context.Context, client *broker.Client, queue string, msg amqp.Publishing) error {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	return client.Publish(ctx, queue, msg)
}
