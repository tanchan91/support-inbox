package mailer

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"support-inbox/backend/internal/smtptest"
)

var email = Message{ID: "1", To: "a@example.com", Subject: "Hỏi", Body: "Chào\n.\n.. hai chấm\nhết"}

func newMailer(addr string) *SMTP {
	return New(Config{Addr: addr, From: from})
}

func TestSendAccepted(t *testing.T) {
	server := smtptest.New(t)
	if err := newMailer(server.Addr).Send(context.Background(), email); err != nil {
		t.Fatal(err)
	}
	mails := server.Mails()
	if len(mails) != 1 || mails[0].To != "a@example.com" {
		t.Fatalf("mails: %+v", mails)
	}
	// On the wire the dots are doubled; the recipient gets them back as written.
	if !strings.Contains(mails[0].Raw, "\r\n..\r\n") || !strings.Contains(mails[0].Text(), "\r\n.\r\n.. hai ch") {
		t.Fatalf("dot-stuffing: %q", mails[0].Raw)
	}
}

func TestSendFailures(t *testing.T) {
	tests := []struct {
		name, stage, answer string
		permanent           bool
		received            int
	}{
		{"recipient refused", smtptest.Rcpt, "550 no such user", true, 0},
		{"recipient busy", smtptest.Rcpt, "451 try later", false, 0},
		{"data refused", smtptest.Data, "554 no", true, 0},
		{"content refused", smtptest.EndData, "552 too big", true, 0},
		{"content delayed", smtptest.EndData, "451 try later", false, 0},
		{"sender refused is our problem", smtptest.From, "550 not allowed", false, 0},
		{"greeting refused", smtptest.Greeting, "554 go away", false, 0},
		// The server may well have the email, but we cannot know.
		{"dropped after data", smtptest.EndData, smtptest.Drop, false, 1},
		{"hangs", smtptest.Rcpt, smtptest.Hang, false, 0},
		{"hangs after data", smtptest.EndData, smtptest.Hang, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			server := smtptest.New(t)
			server.Answer(func(stage, _ string) string {
				if stage == tt.stage {
					return tt.answer
				}
				return ""
			})
			m := newMailer(server.Addr)
			m.timeout = 300 * time.Millisecond
			start := time.Now()
			err := m.Send(context.Background(), email)
			if err == nil || IsPermanent(err) != tt.permanent {
				t.Fatalf("err=%v permanent=%v", err, IsPermanent(err))
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Fatalf("took %v", took)
			}
			// The fake records a hung email only once the client has gone away.
			deadline := time.Now().Add(2 * time.Second)
			for len(server.Mails()) < tt.received && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if n := len(server.Mails()); n != tt.received {
				t.Fatalf("server received %d", n)
			}
		})
	}
}

func TestSendAuthFailureIsTransient(t *testing.T) {
	server := smtptest.New(t)
	server.Answer(func(stage, _ string) string {
		if stage == smtptest.Auth {
			return "535 bad password"
		}
		return ""
	})
	// PlainAuth allows an unencrypted connection only to localhost, which this is.
	m := New(Config{Addr: server.Addr, Username: "u", Password: "p", From: from})
	if err := m.Send(context.Background(), email); err == nil || IsPermanent(err) {
		t.Fatalf("err=%v", err)
	}
}

func TestSendNoServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	if err := newMailer(addr).Send(context.Background(), email); err == nil || IsPermanent(err) {
		t.Fatalf("err=%v", err)
	}
}

func TestSendInvalidRecipientIsPermanent(t *testing.T) {
	err := newMailer("127.0.0.1:1").Send(context.Background(), Message{To: "a@b>\r\nRCPT TO:<x@y"})
	if !IsPermanent(err) {
		t.Fatalf("err=%v", err)
	}
}
