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
	m.Body = strings.Repeat("ă", 10000) // giới hạn tính theo rune, không theo byte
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
