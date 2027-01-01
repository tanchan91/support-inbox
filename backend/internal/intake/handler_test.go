package intake

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"

	"support-inbox/backend/internal/inbound"
)

type fakePublisher struct {
	err  error
	sent []amqp.Publishing
}

func (f *fakePublisher) Publish(ctx context.Context, _ string, msg amqp.Publishing) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("publish without deadline")
	}
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, msg)
	return nil
}

const valid = `{"externalId":"m1","channel":"web","customerEmail":" A@Example.com ","customerName":"A","body":"hi"}`

func TestHandler(t *testing.T) {
	publisher := &fakePublisher{}
	handler := newHandlers(Options{InboundToken: "secret-token"}, publisher, "q", slog.New(slog.DiscardHandler)).webhook
	send := func(token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/inbound/messages", strings.NewReader(body))
		if token != "" {
			r.Header.Set("X-Inbound-Token", token)
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}

	tests := []struct {
		name, token, body string
		status            int
		want              string
	}{
		{"no token", "", valid, 401, `"unauthorized"`},
		{"wrong token", "wrong", valid, 401, `"unauthorized"`},
		{"longer token", "secret-token-longer", valid, 401, `"unauthorized"`},
		{"empty object", "secret-token", `{}`, 400, `"fields"`},
		{"unknown field", "secret-token", `{"extra":1}`, 400, `"invalid_request"`},
		{"too large", "secret-token", `{"body":"` + strings.Repeat("a", 64<<10) + `"}`, 413, `"payload_too_large"`},
	}
	for _, tt := range tests {
		if w := send(tt.token, tt.body); w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s: got %d %s", tt.name, w.Code, w.Body)
		}
	}
	if len(publisher.sent) != 0 {
		t.Fatal("rejected request was published")
	}

	if w := send("secret-token", valid); w.Code != 202 || strings.TrimSpace(w.Body.String()) != `{"status":"accepted"}` {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	msg := publisher.sent[0]
	envelope, err := inbound.DecodeEnvelope(msg.Body)
	if err != nil || envelope.Message.CustomerEmail != "a@example.com" || msg.MessageId != "web:m1" || msg.ContentType != "application/json" {
		t.Fatalf("published %+v %+v %v", msg, envelope, err)
	}

	publisher.err = errors.New("broker down")
	if w := send("secret-token", valid); w.Code != 503 || !strings.Contains(w.Body.String(), `"unavailable"`) {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}
