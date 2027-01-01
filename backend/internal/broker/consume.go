package broker

import (
	"context"
	"errors"
	"fmt"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Consume gọi handle cho từng tin, tối đa prefetch tin cùng lúc, và tự đăng ký
// lại khi mất kết nối. handle phải ack hoặc nack tin.
//
// Khi ctx bị huỷ: ngừng lấy tin mới, chờ các handle đang chạy xong rồi mới trả về.
func (c *Client) Consume(ctx context.Context, queue string, prefetch int, handle func(amqp.Delivery)) {
	var retry backoff
	for ctx.Err() == nil {
		err := c.consumeOnce(ctx, queue, prefetch, handle, &retry)
		if ctx.Err() != nil {
			return
		}
		c.logger.Warn("consumer stopped", "queue", queue, "error", err)
		retry.wait(ctx)
	}
}

func (c *Client) consumeOnce(ctx context.Context, queue string, prefetch int, handle func(amqp.Delivery), retry *backoff) error {
	ch, err := c.Channel(ctx)
	if err != nil {
		return err
	}
	// Ack phải gửi trên đúng channel đã giao tin, nên chỉ đóng sau khi mọi handle xong.
	defer ch.Close()
	if err := c.topology.declare(ch); err != nil {
		return err
	}
	// Broker không giao quá prefetch tin chưa ack, đó cũng là số goroutine tối đa.
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return fmt.Errorf("qos: %w", err)
	}
	deliveries, err := ch.ConsumeWithContext(ctx, queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume: %w", err)
	}
	// Đã đăng ký được: lần mất kết nối sau lại thử từ khoảng chờ ngắn nhất.
	*retry = backoff{}

	var running sync.WaitGroup
	defer running.Wait()
	for d := range deliveries {
		// Đang tắt: tin còn sót không ack, RabbitMQ sẽ giao lại khi channel đóng.
		if ctx.Err() != nil {
			continue
		}
		running.Go(func() { handle(d) })
	}
	return errors.New("delivery channel closed")
}
