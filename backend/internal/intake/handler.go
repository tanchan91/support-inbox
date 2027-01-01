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

	"support-inbox/backend/internal/chattoken"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbound"
)

const publishTimeout = 3 * time.Second

type Publisher interface {
	Publish(ctx context.Context, queue string, msg amqp.Publishing) error
}

type Options struct {
	InboundToken string // for the webhooks
	ChatSecret   string // signs chat sessions
	CookieSecure bool
	MailFrom     string // our own address, to ignore our emails coming back
}

// handlers serves every way a customer message can come in.
type handlers struct {
	options   Options
	tokenHash [sha256.Size]byte
	chat      *chattoken.Tokens
	publisher Publisher
	queue     string
	logger    *slog.Logger
}

func newHandlers(options Options, publisher Publisher, queue string, logger *slog.Logger) *handlers {
	return &handlers{
		options:   options,
		tokenHash: sha256.Sum256([]byte(options.InboundToken)),
		chat:      chattoken.New(options.ChatSecret, time.Now),
		publisher: publisher,
		queue:     queue,
		logger:    logger,
	}
}

// tokenOK checks the X-Inbound-Token header.
func (h *handlers) tokenOK(r *http.Request) bool {
	// Hash first so both sides always have the same length: ConstantTimeCompare
	// returns immediately when lengths differ, which leaks the token length.
	got := sha256.Sum256([]byte(r.Header.Get("X-Inbound-Token")))
	return subtle.ConstantTimeCompare(got[:], h.tokenHash[:]) == 1
}

// webhook serves POST /api/inbound/messages.
func (h *handlers) webhook(w http.ResponseWriter, r *http.Request) {
	if !h.tokenOK(r) {
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	var msg inbound.Message
	if err := httpx.Decode(w, r, &msg); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.accept(w, r, msg)
}

// accept validates right here so the sender learns about the error, instead of the
// message ending up in the dead queue, then queues the message.
func (h *handlers) accept(w http.ResponseWriter, r *http.Request, msg inbound.Message) {
	msg, err := msg.Normalize()
	if err != nil {
		var invalid inbound.ValidationError
		if errors.As(err, &invalid) {
			err = httpx.Invalid("Dữ liệu không hợp lệ", invalid)
		}
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.publish(r.Context(), msg); err != nil {
		h.logger.Warn("publish inbound message", "request_id", httpx.RequestID(r.Context()), "error", err)
		httpx.WriteError(w, r, httpx.Unavailable("Chưa nhận được tin, vui lòng gửi lại"))
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

func (h *handlers) publish(ctx context.Context, msg inbound.Message) error {
	envelope := inbound.NewEnvelope(msg, time.Now())
	body, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()
	return h.publisher.Publish(ctx, h.queue, amqp.Publishing{
		ContentType:   "application/json",
		MessageId:     envelope.MessageID(),
		CorrelationId: httpx.RequestID(ctx),
		Body:          body,
	})
}
