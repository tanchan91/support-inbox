package intake

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"support-inbox/backend/internal/chattoken"
	"support-inbox/backend/internal/inbound"
)

func newTestMux(publisher Publisher) *http.ServeMux {
	mux := http.NewServeMux()
	newHandlers(Options{
		InboundToken: "secret-token", ChatSecret: strings.Repeat("c", 32),
		CookieSecure: true, MailFrom: "support@example.com",
	}, publisher, "q", slog.New(slog.DiscardHandler)).register(mux)
	return mux
}

func serve(mux *http.ServeMux, method, path, body string, setup ...func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, f := range setup {
		f(r)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func lastMessage(t *testing.T, publisher *fakePublisher) inbound.Message {
	t.Helper()
	envelope, err := inbound.DecodeEnvelope(publisher.sent[len(publisher.sent)-1].Body)
	if err != nil {
		t.Fatal(err)
	}
	return envelope.Message
}

func TestEmail(t *testing.T) {
	publisher := &fakePublisher{}
	mux := newTestMux(publisher)
	token := func(r *http.Request) { r.Header.Set("X-Inbound-Token", "secret-token") }
	send := func(body string) *httptest.ResponseRecorder {
		return serve(mux, "POST", "/api/inbound/email", body, token)
	}

	if w := serve(mux, "POST", "/api/inbound/email", "From: a@b.test\r\n\r\nx"); w.Code != 401 {
		t.Fatalf("no token: %d", w.Code)
	}
	for name, tt := range map[string]struct {
		body   string
		status int
		want   string
	}{
		"ignored":   {"From: a@b.test\r\nAuto-Submitted: auto-generated\r\n\r\nx", 202, `"ignored"`},
		"garbage":   {"nonsense", 400, `"invalid_request"`},
		"empty":     {"From: a@b.test\r\n\r\n", 400, `"invalid_request"`},
		"too large": {"From: a@b.test\r\n\r\n" + strings.Repeat("a", 1<<20), 413, `"payload_too_large"`},
	} {
		if w := send(tt.body); w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if len(publisher.sent) != 0 {
		t.Fatal("rejected email was published")
	}

	// Larger than the JSON limit but within the email one.
	w := send("From: An <An@Example.com>\r\nMessage-ID: <1@x>\r\n\r\n" + strings.Repeat("chào\r\n", 20000))
	if w.Code != 202 || !strings.Contains(w.Body.String(), `"accepted"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	m := lastMessage(t, publisher)
	if m.Channel != "email" || m.CustomerEmail != "an@example.com" || m.CustomerRef != "an@example.com" ||
		m.ExternalID != "<1@x>" || m.CustomerName != "An" || m.Subject == "" {
		t.Fatalf("%+v", m)
	}
}

func TestChat(t *testing.T) {
	publisher := &fakePublisher{}
	mux := newTestMux(publisher)

	for _, body := range []string{`{}`, `{"name":"A","email":"bad"}`, `{"name":"` + strings.Repeat("a", 121) + `","email":"a@b.test"}`} {
		if w := serve(mux, "POST", "/api/inbound/chat/session", body); w.Code != 400 || len(w.Result().Cookies()) != 0 {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	w := serve(mux, "POST", "/api/inbound/chat/session", `{"name":" Lan ","email":" Lan@Example.com "}`)
	if w.Code != 201 || strings.TrimSpace(w.Body.String()) != `{"customer":{"email":"lan@example.com","name":"Lan"}}` {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	cookie := w.Result().Cookies()[0]
	if cookie.Name != chattoken.CookieName || !cookie.HttpOnly || !cookie.Secure || cookie.Path != "/api" ||
		cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 30*24*3600 {
		t.Fatalf("cookie: %+v", cookie)
	}
	withCookie := func(r *http.Request) { r.AddCookie(cookie) }

	const message = `{"clientMessageId":"11111111-2222-3333-4444-555555555555","body":"Dòng đầu\ndòng hai"}`
	if w := serve(mux, "POST", "/api/inbound/chat/messages", message); w.Code != 401 {
		t.Fatalf("no session: %d", w.Code)
	}
	for _, body := range []string{`{"clientMessageId":"x","body":"a"}`, `{"clientMessageId":"11111111-2222-3333-4444-555555555555","body":"  "}`,
		`{"clientMessageId":"11111111-2222-3333-4444-555555555555","body":"a","customerRef":"chat:other"}`} {
		if w := serve(mux, "POST", "/api/inbound/chat/messages", body, withCookie); w.Code != 400 {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
	if w := serve(mux, "POST", "/api/inbound/chat/messages", message, withCookie); w.Code != 202 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	session, err := chattoken.New(strings.Repeat("c", 32), time.Now).Verify(cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	m := lastMessage(t, publisher)
	if m.Channel != "web" || m.CustomerRef != session.Ref() || m.Subject != "Dòng đầu" ||
		m.ExternalID != session.ID+":11111111-2222-3333-4444-555555555555" || m.CustomerEmail != "lan@example.com" {
		t.Fatalf("%+v", m)
	}

	w = serve(mux, "DELETE", "/api/inbound/chat/session", "")
	if w.Code != 204 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("%d %v", w.Code, w.Result().Cookies())
	}
}
