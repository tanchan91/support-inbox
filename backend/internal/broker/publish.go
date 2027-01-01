package broker

import (
	"context"
	"errors"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

// publishChannels là số tin có thể đang chờ xác nhận cùng lúc.
const publishChannels = 8

// publishChannel chỉ phục vụ một lần gửi tại một thời điểm. Nhờ vậy confirm và
// return nhận được trên nó chắc chắn thuộc về lần gửi đó.
type publishChannel struct {
	ch      *amqp.Channel
	returns chan amqp.Return
}

// Publish gửi msg vào queue và chỉ trả nil khi RabbitMQ xác nhận đã lưu.
func (c *Client) Publish(ctx context.Context, queue string, msg amqp.Publishing) error {
	var p *publishChannel
	select {
	case p = <-c.publishers:
	case <-ctx.Done():
		return fmt.Errorf("wait for publish channel: %w", ctx.Err())
	}

	// Thư viện không dừng theo ctx khi mở channel hay ghi xuống socket. Chạy ở
	// goroutine riêng để người gọi vẫn được trả lời đúng hạn; channel chỉ quay
	// lại bể khi goroutine xong, nên số goroutine bị kẹt có giới hạn.
	done := make(chan error, 1)
	go func() {
		next, err := c.publishOn(ctx, p, queue, msg)
		c.publishers <- next
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("publish: %w", ctx.Err())
	}
}

// publishOn trả về channel để dùng lại, hoặc nil nếu phải bỏ.
func (c *Client) publishOn(ctx context.Context, p *publishChannel, queue string, msg amqp.Publishing) (*publishChannel, error) {
	if p == nil || p.ch.IsClosed() {
		ch, err := c.Channel(ctx)
		if err != nil {
			return nil, err
		}
		if err := ch.Confirm(false); err != nil {
			_ = ch.Close()
			return nil, fmt.Errorf("enable confirms: %w", err)
		}
		p = &publishChannel{ch: ch, returns: ch.NotifyReturn(make(chan amqp.Return, 1))}
	}
	if err := p.publish(ctx, queue, msg); err != nil {
		// Confirm hoặc return đến muộn sẽ bị gán nhầm cho lần gửi sau, nên bỏ channel.
		_ = p.ch.Close()
		return nil, err
	}
	return p, nil
}

func (p *publishChannel) publish(ctx context.Context, queue string, msg amqp.Publishing) error {
	msg.DeliveryMode = amqp.Persistent
	// mandatory: tin không tới được queue nào sẽ bị trả lại thay vì âm thầm bỏ đi.
	confirmation, err := p.ch.PublishWithDeferredConfirmWithContext(ctx, "", queue, true, false, msg)
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	acked, err := confirmation.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("wait for confirm: %w", err)
	}
	if !acked {
		return errors.New("publish rejected by broker")
	}
	// Tin không định tuyến được vẫn được ack, nhưng basic.return luôn đến trước ack.
	select {
	case r, ok := <-p.returns:
		if ok {
			return fmt.Errorf("unroutable message: %s", r.ReplyText)
		}
	default:
	}
	return nil
}
