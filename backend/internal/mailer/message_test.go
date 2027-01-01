package mailer

import (
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
	"time"
)

var from = mail.Address{Name: "Hỗ trợ", Address: "support@example.com"}

// parse decodes a built email the way a receiving program would.
func parse(t *testing.T, data []byte) (mail.Header, string) {
	t.Helper()
	for line := range strings.SplitSeq(string(data), "\r\n") {
		if len(line) > 998 || strings.ContainsAny(line, "\r\n") {
			t.Fatalf("illegal SMTP line (%d bytes): %q", len(line), line)
		}
	}
	m, err := mail.ReadMessage(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	if err != nil {
		t.Fatal(err)
	}
	return m.Header, strings.ReplaceAll(string(body), "\r\n", "\n")
}

func decoded(t *testing.T, value string) string {
	t.Helper()
	s, err := new(mime.WordDecoder).DecodeHeader(value)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBuild(t *testing.T) {
	subject := strings.Repeat("Không đăng nhập được vào tài khoản ", 6)
	body := strings.Repeat("Chào bạn, mình đã kiểm tra lại đơn hàng. ", 60) + "\n.\n.dòng bắt đầu bằng dấu chấm"
	data, err := Build(from, Message{
		ID: "65f0", To: "khach@example.com", Subject: subject, Body: body,
		AgentName: "Nguyễn Thị Hương", InReplyTo: "<abc@mail.example.com>",
	}, time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	header, text := parse(t, data)

	sender, err := header.AddressList("From")
	if err != nil || sender[0].Name != "Hỗ trợ" || sender[0].Address != "support@example.com" {
		t.Fatalf("From: %v %v", sender, err)
	}
	for name, want := range map[string]string{
		"To":           "<khach@example.com>",
		"Message-Id":   "<msg-65f0@example.com>",
		"In-Reply-To":  "<abc@mail.example.com>",
		"References":   "<abc@mail.example.com>",
		"Content-Type": "text/plain; charset=utf-8",
		"Date":         "Fri, 01 Jan 2027 09:00:00 +0000",
	} {
		if got := header.Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := decoded(t, header.Get("Subject")); got != "Re: "+strings.TrimSpace(subject) {
		t.Errorf("Subject: %q", got)
	}
	want := "-- Trả lời phía trên dòng này --\n\n" + body + "\n\nNguyễn Thị Hương\n"
	if text != want {
		t.Errorf("body:\n%q\nwant\n%q", text, want)
	}
}

func TestBuildSubjectAlreadyReply(t *testing.T) {
	data, err := Build(from, Message{To: "a@example.com", Subject: "RE: Đơn hàng"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	header, _ := parse(t, data)
	if got := decoded(t, header.Get("Subject")); got != "RE: Đơn hàng" {
		t.Fatalf("Subject: %q", got)
	}
}

func TestBuildHeaderInjection(t *testing.T) {
	data, err := Build(mail.Address{Name: "A\r\nBcc: x@evil.test", Address: "support@example.com"}, Message{
		To: "a@example.com", Subject: "Hi\r\nBcc: x@evil.test\r\n\r\nfake body", Body: "ok",
		AgentName: "B\r\nC", InReplyTo: "<a@b>\r\nBcc: x@evil.test",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	header, text := parse(t, data)
	if header.Get("Bcc") != "" || header.Get("In-Reply-To") != "" || strings.Contains(text, "fake body") {
		t.Fatalf("injected: %s", data)
	}

	for _, to := range []string{
		"", "a@example.com\r\nBcc: x@evil.test", "Name <a@example.com>",
		"a@example.com, b@example.com", "not an address",
	} {
		if _, err := Build(from, Message{To: to}, time.Now()); err == nil {
			t.Errorf("recipient %q accepted", to)
		}
	}
}

// An id that is only a hash of the email is not a Message-ID and must not be echoed.
func TestBuildSkipsUnusableInReplyTo(t *testing.T) {
	for _, id := range []string{"", "sha256:abc", "<có dấu@example.com>", "<a b>"} {
		data, err := Build(from, Message{To: "a@example.com", InReplyTo: id}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if header, _ := parse(t, data); header.Get("In-Reply-To") != "" || header.Get("References") != "" {
			t.Errorf("%q: %v", id, header)
		}
	}
}
