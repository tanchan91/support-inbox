package broker

import (
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// DefaultRetryDelays là các mức chờ trong docs/messaging.md.
var DefaultRetryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// deliveryLimit là số lần RabbitMQ giao lại một tin chưa được ack trước khi bỏ sang dead.
const deliveryLimit = 10

// Topology là bộ queue nhận tin. Prefix và RetryDelays đổi được để test chạy
// cách ly và không phải chờ hàng phút.
type Topology struct {
	Prefix      string
	RetryDelays []time.Duration
}

func (t Topology) Main() string { return t.Prefix + "inbound.messages" }

func (t Topology) Dead() string { return t.Prefix + "inbound.dead" }

// Retry trả tên queue chờ cho lần thử lại thứ n, bắt đầu từ 1.
func (t Topology) Retry(n int) string { return fmt.Sprintf("%sinbound.retry.%d", t.Prefix, n) }

// declare tạo các queue; gọi lại nhiều lần không sao. Queue đích phải có trước
// queue trỏ dead-letter vào nó.
func (t Topology) declare(ch *amqp.Channel) error {
	// Queue dead mặc định cũng có giới hạn giao lại và không có nơi để chuyển tiếp,
	// tức là tin sẽ bị xoá nếu replay thất bại nhiều lần. Bỏ giới hạn.
	if err := declareQuorum(ch, t.Dead(), amqp.Table{"x-delivery-limit": -1}); err != nil {
		return err
	}
	main := deadLetterTo(t.Dead())
	main["x-delivery-limit"] = deliveryLimit
	if err := declareQuorum(ch, t.Main(), main); err != nil {
		return err
	}
	// Mỗi mức chờ một queue: RabbitMQ chỉ xét hết hạn ở đầu queue.
	for i, delay := range t.RetryDelays {
		args := deadLetterTo(t.Main())
		args["x-message-ttl"] = delay.Milliseconds()
		if err := declareQuorum(ch, t.Retry(i+1), args); err != nil {
			return err
		}
	}
	return nil
}

// deadLetterTo cấu hình chuyển tin sang queue khác qua default exchange.
// at-least-once (bắt buộc đi cùng reject-publish) để tin không mất khi đang chuyển.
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
