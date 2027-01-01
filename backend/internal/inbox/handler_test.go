package inbox

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const validInbound = `{"externalId":"m1","channel":"web","customerEmail":"a@example.com","customerName":"A","body":"hi"}`

func TestReceiveHandler(t *testing.T) {
	f := newFixture()
	handler := RequireToken("secret-token", NewHandler(f.service).Receive)

	send := func(token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/inbound/messages", strings.NewReader(body))
		if token != "" {
			r.Header.Set("X-Inbound-Token", token)
		}
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}

	for _, token := range []string{"", "wrong", "secret-token-longer"} {
		if w := send(token, validInbound); w.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: got %d", token, w.Code)
		}
	}
	if len(f.messages.rows) != 0 {
		t.Fatal("unauthorized request stored a message")
	}

	tests := []struct {
		body   string
		status int
		want   string
	}{
		{validInbound, 201, `"duplicate":false`},
		{validInbound, 200, `"duplicate":true`},
		{`{}`, 400, `"fields"`},
		{`{"extra":1}`, 400, `"invalid_request"`},
	}
	for _, tt := range tests {
		if w := send("secret-token", tt.body); w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s: got %d %s", tt.body, w.Code, w.Body)
		}
	}
}
