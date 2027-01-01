// Package intake receives messages from external channels and puts them into a queue. It
// does not touch the database, so messages are still accepted when the database is down.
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

// Handler serves POST /api/inbound/messages, protected by the X-Inbound-Token header.
func Handler(token string, publisher Publisher, queue string, logger *slog.Logger) http.HandlerFunc {
	want := sha256.Sum256([]byte(token))
	return func(w http.ResponseWriter, r *http.Request) {
		// Hash first so both sides always have the same length: ConstantTimeCompare
		// returns immediately when lengths differ, which leaks the token length.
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

// decode validates right here so the sender learns about the error, instead of the
// message ending up in the dead queue.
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
