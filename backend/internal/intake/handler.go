// Package intake nhận tin từ kênh ngoài và đưa vào queue. Không đụng database,
// nên database chết thì vẫn nhận được tin.
package intake

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbound"
)

const publishTimeout = 3 * time.Second

type Publisher interface {
	Publish(ctx context.Context, queue string, msg amqp.Publishing) error
}

// Handler phục vụ POST /api/inbound/messages, bảo vệ bằng header X-Inbound-Token.
func Handler(token string, publisher Publisher, queue string, logger *slog.Logger) http.HandlerFunc {
	want := sha256.Sum256([]byte(token))
	return func(w http.ResponseWriter, r *http.Request) {
		// Băm trước để hai vế luôn dài bằng nhau: ConstantTimeCompare trả về
		// ngay khi độ dài khác nhau, tức là lộ độ dài token.
		got := sha256.Sum256([]byte(r.Header.Get("X-Inbound-Token")))
		if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			httpx.WriteError(w, r, httpx.Unauthorized())
			return
		}
		msg, err := decode(w, r)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if err := publish(r.Context(), publisher, queue, msg); err != nil {
			logger.Warn("publish inbound message", "request_id", httpx.RequestID(r.Context()), "error", err)
			httpx.WriteError(w, r, httpx.Unavailable("Chưa nhận được tin, vui lòng gửi lại"))
			return
		}
		httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
	}
}

// decode kiểm tra ngay tại đây để bên gửi biết lỗi, thay vì tin nằm trong queue dead.
func decode(w http.ResponseWriter, r *http.Request) (inbound.Message, error) {
	var in inbound.Message
	if err := httpx.Decode(w, r, &in); err != nil {
		return in, err
	}
	in, err := in.Normalize()
	var invalid inbound.ValidationError
	if errors.As(err, &invalid) {
		return in, httpx.Invalid("Dữ liệu không hợp lệ", invalid)
	}
	return in, err
}

func publish(ctx context.Context, publisher Publisher, queue string, msg inbound.Message) error {
	envelope := inbound.NewEnvelope(msg, time.Now())
	body, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	return publisher.Publish(ctx, queue, amqp.Publishing{
		ContentType:   "application/json",
		MessageId:     envelope.MessageID(),
		CorrelationId: httpx.RequestID(ctx),
		Body:          body,
	})
}
