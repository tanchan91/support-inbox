package broker

import (
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// DefaultRetryDelays are the delay levels in docs/messaging.md.
var DefaultRetryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// deliveryLimit is how many times RabbitMQ redelivers an unacked message before moving
// it to dead.
const deliveryLimit = 10

// Topology is the set of queues that receive messages. Prefix and RetryDelays can be
// changed so tests run in isolation and do not have to wait for minutes.
type Topology struct {
	Prefix      string
	RetryDelays []time.Duration
}

func (t Topology) Main() string { return t.Prefix + "inbound.messages" }

func (t Topology) Dead() string { return t.Prefix + "inbound.dead" }

// Retry returns the name of the wait queue for the nth retry, starting at 1.
func (t Topology) Retry(n int) string { return fmt.Sprintf("%sinbound.retry.%d", t.Prefix, n) }

// declare creates the queues; calling it repeatedly is safe. A target queue must exist
// before any queue that dead-letters into it.
func (t Topology) declare(ch *amqp.Channel) error {
	// By default the dead queue also has a delivery limit and nowhere to forward to, so
	// a message would be deleted if replay failed many times. Remove the limit.
	if err := declareQuorum(ch, t.Dead(), amqp.Table{"x-delivery-limit": -1}); err != nil {
		return err
	}
	main := deadLetterTo(t.Dead())
	main["x-delivery-limit"] = deliveryLimit
	if err := declareQuorum(ch, t.Main(), main); err != nil {
		return err
	}
	// One queue per delay level: RabbitMQ only checks expiry at the head of a queue.
	for i, delay := range t.RetryDelays {
		args := deadLetterTo(t.Main())
		args["x-message-ttl"] = delay.Milliseconds()
		if err := declareQuorum(ch, t.Retry(i+1), args); err != nil {
			return err
		}
	}
	return nil
}

// deadLetterTo configures moving messages to another queue through the default
// exchange. It uses at-least-once (which requires reject-publish) so that no message is
// lost while being moved.
func deadLetterTo(queue string) amqp.Table {
	return amqp.Table{
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": queue,
		"x-dead-letter-strategy":    "at-least-once",
		"x-overflow":                "reject-publish",
	}
}

func declareQuorum(ch *amqp.Channel, name string, args amqp.Table) error {
	args["x-queue-type"] = "quorum"
	if _, err := ch.QueueDeclare(name, true, false, false, false, args); err != nil {
		return fmt.Errorf("declare %s: %w", name, err)
	}
	return nil
}
