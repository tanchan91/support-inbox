package worker

import (
	"context"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"support-inbox/backend/internal/broker"
)

// ReplayDead moves the messages in the dead queue back to the main queue and returns how
// many it moved.
func ReplayDead(ctx context.Context, client *broker.Client, topology broker.Topology) (int, error) {
	// This command is run by hand: fail early instead of waiting forever when RabbitMQ
	// is not running.
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ch, err := client.Channel(connectCtx)
	if err != nil {
		return 0, err
	}
	// Closing the channel returns to the queue every message taken but not acked.
	defer ch.Close()

	queue, err := ch.QueueDeclarePassive(topology.Dead(), true, false, false, false, nil)
	if err != nil {
		return 0, fmt.Errorf("inspect dead queue: %w", err)
	}
	// Move only the number of messages present at the start: a replayed broken message
	// can return to dead right away, so reading until the queue is empty would loop
	// forever.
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

// republish sets a deadline per message, not for the whole command: the dead queue can
// be very long.
func republish(ctx context.Context, client *broker.Client, queue string, msg amqp.Publishing) error {
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	return client.Publish(ctx, queue, msg)
}
