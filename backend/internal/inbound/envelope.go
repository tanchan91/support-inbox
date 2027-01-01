package inbound

import (
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
)

const version = 1

var (
	ErrInvalidEnvelope    = errors.New("invalid envelope")
	ErrUnsupportedVersion = errors.New("unsupported envelope version")
)

// Envelope là nội dung một tin trong queue, xem docs/messaging.md.
type Envelope struct {
	Version    int       `json:"version"`
	ReceivedAt time.Time `json:"receivedAt"`
	Message    Message   `json:"message"`
}

// NewEnvelope cắt giờ về mili giây vì MongoDB chỉ lưu tới đó. Nếu PostgreSQL giữ
// micro giây thì các điều kiện so sánh thời gian của ticket sẽ sai.
func NewEnvelope(m Message, receivedAt time.Time) Envelope {
	return Envelope{Version: version, ReceivedAt: receivedAt.UTC().Truncate(time.Millisecond), Message: m}
}

// DecodeEnvelope đọc body lấy từ queue.
func DecodeEnvelope(body []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(body, &e); err != nil {
		return Envelope{}, ErrInvalidEnvelope
	}
	if e.Version != version {
		return Envelope{}, ErrUnsupportedVersion
	}
	if e.ReceivedAt.IsZero() {
		return Envelope{}, ErrInvalidEnvelope
	}
	return e, nil
}

// MessageID dùng cho thuộc tính message_id của AMQP. Thuộc tính này dài tối đa
// 255 byte, còn externalId tiếng Việt có thể dài hơn thế, nên phải cắt bớt.
// Cắt không ảnh hưởng chống trùng: worker đọc externalId đầy đủ trong body.
func (e Envelope) MessageID() string {
	id := e.Message.Channel + ":" + e.Message.ExternalID
	if len(id) <= 255 {
		return id
	}
	end := 255
	for !utf8.RuneStart(id[end]) {
		end--
	}
	return id[:end]
}
