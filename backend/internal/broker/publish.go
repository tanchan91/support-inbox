package broker

import (
	"context"
	"errors"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

// publishChannels is how many messages can be waiting for confirmation at once.
const publishChannels = 8

// publishChannel serves only one publish at a time. That way a confirm or return
// received on it is certain to belong to that publish.
type publishChannel struct {
	ch      *amqp.Channel
	returns chan amqp.Return
}

// Publish sends msg to the queue and returns nil only when RabbitMQ confirms that it
// has stored it.
func (c *Client) Publish(ctx context.Context, queue string, msg amqp.Publishing) error {
	var p *publishChannel
	select {
	case p = <-c.publishers:
	case <-ctx.Done():
		return fmt.Errorf("wait for publish channel: %w", ctx.Err())
	}

	// The library does not honor ctx while opening a channel or writing to the socket.
	// Run this in a separate goroutine so the caller still gets an answer in time. The
	// channel goes back to the pool only when the goroutine finishes, so the number of
	// stuck goroutines is bounded.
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

// publishOn returns the channel for reuse, or nil if it must be discarded.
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
		// A late confirm or return would be mistaken for the next publish's, so discard
		// the channel.
		_ = p.ch.Close()
		return nil, err
	}
	return p, nil
}

func (p *publishChannel) publish(ctx context.Context, queue string, msg amqp.Publishing) error {
	msg.DeliveryMode = amqp.Persistent
	// mandatory: a message that reaches no queue is returned instead of silently dropped.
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
	// An unroutable message is still acked, but basic.return always arrives before the ack.
	select {
	case r, ok := <-p.returns:
		if ok {
			return fmt.Errorf("unroutable message: %s", r.ReplyText)
		}
	default:
	}
	return nil
}
