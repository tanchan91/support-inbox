package broker

import (
	"context"
	"errors"
	"fmt"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Consume calls handle for each message, at most prefetch messages at a time, and
// subscribes again when the connection is lost. handle must ack or nack the message.
//
// When ctx is canceled, it stops taking new messages and waits for the running handle
// calls to finish before returning.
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
	// An ack must go on the channel that delivered the message, so close the channel
	// only after every handle call is done.
	defer ch.Close()
	if err := c.topology.declare(ch); err != nil {
		return err
	}
	// The broker delivers at most prefetch unacked messages, which is also the maximum
	// number of goroutines.
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return fmt.Errorf("qos: %w", err)
	}
	deliveries, err := ch.ConsumeWithContext(ctx, queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume: %w", err)
	}
	// Subscribed successfully: after the next disconnect, start again from the shortest
	// wait.
	*retry = backoff{}

	var running sync.WaitGroup
	defer running.Wait()
	for d := range deliveries {
		// Shutting down: leave the remaining messages unacked, and RabbitMQ will
		// redeliver them when the channel closes.
		if ctx.Err() != nil {
			continue
		}
		running.Go(func() { handle(d) })
	}
	return errors.New("delivery channel closed")
}
