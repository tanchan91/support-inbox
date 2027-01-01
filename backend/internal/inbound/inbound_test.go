package inbound

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func valid() Message {
	return Message{ExternalID: "m1", Channel: "web", CustomerEmail: "a@example.com", CustomerName: "A", Body: "xin chào"}
}

func TestValidation(t *testing.T) {
	tests := []struct {
		field  string
		mutate func(*Message)
	}{
		{"externalId", func(m *Message) { m.ExternalID = "" }},
		{"externalId", func(m *Message) { m.ExternalID = strings.Repeat("a", 201) }},
		{"channel", func(m *Message) { m.Channel = "Web Chat" }},
		{"channel", func(m *Message) { m.Channel = strings.Repeat("a", 33) }},
		{"customerEmail", func(m *Message) { m.CustomerEmail = "not-an-email" }},
		{"customerEmail", func(m *Message) { m.CustomerEmail = "A <a@example.com>" }},
		{"customerName", func(m *Message) { m.CustomerName = "  " }},
		{"subject", func(m *Message) { m.Subject = strings.Repeat("ă", 201) }},
		{"body", func(m *Message) { m.Body = " \n\t" }},
		{"body", func(m *Message) { m.Body = strings.Repeat("ă", 10001) }},
		{"body", func(m *Message) { m.Body = "a\x00b" }},
	}
	for _, tt := range tests {
		m := valid()
		tt.mutate(&m)
		_, err := m.Normalize()
		var invalid ValidationError
		if !errors.As(err, &invalid) || invalid[tt.field] == "" {
			t.Errorf("%s: err=%v %v", tt.field, err, invalid)
		}
	}
}

func TestNormalize(t *testing.T) {
	m := valid()
	m.CustomerEmail = "  A@Example.COM "
	m.Body = strings.Repeat("ă", 10000) // the limit counts runes, not bytes
	got, err := m.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if got.CustomerEmail != "a@example.com" || got.Subject != defaultSubject {
		t.Fatalf("got email=%q subject=%q", got.CustomerEmail, got.Subject)
	}
}

func TestEnvelopeRoundTrip(t *testing.T) {
	at := time.Date(2027, 1, 1, 8, 0, 0, 123456789, time.UTC)
	body, err := json.Marshal(NewEnvelope(valid(), at))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"version":1,"receivedAt":"2027-01-01T08:00:00.123Z"`) {
		t.Fatalf("body: %s", body)
	}
	got, err := DecodeEnvelope(body)
	if err != nil || got.Message != valid() || !got.ReceivedAt.Equal(at.Truncate(time.Millisecond)) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestDecodeEnvelopeRejects(t *testing.T) {
	tests := []struct {
		body string
		want error
	}{
		{`not json`, ErrInvalidEnvelope},
		{`{"version":2,"receivedAt":"2027-01-01T08:00:00Z","message":{}}`, ErrUnsupportedVersion},
		{`{"receivedAt":"2027-01-01T08:00:00Z","message":{}}`, ErrUnsupportedVersion},
		{`{"version":1,"message":{}}`, ErrInvalidEnvelope},
	}
	for _, tt := range tests {
		if _, err := DecodeEnvelope([]byte(tt.body)); !errors.Is(err, tt.want) {
			t.Errorf("%s: err=%v, want %v", tt.body, err, tt.want)
		}
	}
}

func TestMessageIDFitsAMQP(t *testing.T) {
	m := valid()
	m.ExternalID = strings.Repeat("ữ", 200)
	id := NewEnvelope(m, time.Now()).MessageID()
	if len(id) > 255 || !utf8.ValidString(id) || !strings.HasPrefix(id, "web:ữ") {
		t.Fatalf("len=%d id=%q", len(id), id)
	}
}

func TestNormalizeCustomerRef(t *testing.T) {
	// 210 runes: a valid email, but longer than a ref may be.
	longEmail := strings.Repeat("a", 60) + "@" + strings.Repeat(strings.Repeat("b", 48)+".", 3) + "vn"
	tests := []struct {
		name, channel, email, ref, want string
	}{
		{"defaults to the normalized email", "web", " A@Example.com ", "", "a@example.com"},
		{"kept", "zalo", "a@example.com", "user-1", "user-1"},
		{"email channel ignores it", "email", "a@example.com", "user-1", "a@example.com"},
		{"long email as its own ref", "web", longEmail, "", longEmail},
		{"too long", "web", "a@example.com", strings.Repeat("r", 201), ""},
		{"blank", "web", "a@example.com", "  ", ""},
	}
	for _, tt := range tests {
		m := Message{ExternalID: "1", Channel: tt.channel, CustomerEmail: tt.email, CustomerRef: tt.ref, CustomerName: "A", Body: "x"}
		got, err := m.Normalize()
		if (err != nil) != (tt.want == "") || (err == nil && got.CustomerRef != tt.want) {
			t.Errorf("%s: %q %v", tt.name, got.CustomerRef, err)
		}
		// The worker normalizes the queued message a second time.
		if err == nil {
			if again, err := got.Normalize(); err != nil || again != got {
				t.Errorf("%s again: %+v %v", tt.name, again, err)
			}
		}
	}
}
