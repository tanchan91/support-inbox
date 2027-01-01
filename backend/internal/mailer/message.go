// Package mailer builds the reply email and hands it to an SMTP server.
package mailer

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"support-inbox/backend/internal/inbound"
)

// Message is one reply to a customer.
type Message struct {
	ID        string // id of the stored message, used to build Message-ID
	To        string
	Subject   string // subject of the ticket
	Body      string
	AgentName string
	InReplyTo string // Message-ID of the customer's latest email, or empty
}

var errInvalidRecipient = errors.New("invalid recipient address")

// Build returns the email ready to be sent.
func Build(from mail.Address, m Message, now time.Time) ([]byte, error) {
	// The address goes into a header and an SMTP command, so accept a bare address only.
	to, err := mail.ParseAddress(m.To)
	if err != nil || to.Address != m.To || strings.ContainsAny(m.To, "\r\n<>") {
		return nil, errInvalidRecipient
	}
	from.Name = oneLine(from.Name)

	subject := oneLine(m.Subject)
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	id := m.ID
	if id == "" {
		id = rand.Text()
	}
	domain := from.Address[strings.LastIndexByte(from.Address, '@')+1:]

	var b bytes.Buffer
	header := func(name, value string) {
		fmt.Fprintf(&b, "%s: %s\r\n", name, value)
	}
	header("From", fold(from.String()))
	header("To", (&mail.Address{Address: to.Address}).String())
	header("Subject", fold(mime.QEncoding.Encode("utf-8", subject)))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", "<msg-"+id+"@"+domain+">")
	if isMessageID(m.InReplyTo) {
		header("In-Reply-To", m.InReplyTo)
		header("References", m.InReplyTo)
	}
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	// SMTP limits a line to 998 bytes, and one Vietnamese paragraph easily exceeds that.
	// Quoted-printable wraps lines and the recipient's client joins them again.
	header("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")

	w := quotedprintable.NewWriter(&b)
	text := inbound.ReplyMarker + "\n\n" + m.Body + "\n\n" + oneLine(m.AgentName) + "\n"
	if _, err := w.Write([]byte(text)); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// oneLine removes line breaks and other control characters, which would otherwise let a
// subject or a name add its own headers.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// fold breaks a long encoded header between its encoded words.
func fold(value string) string {
	return strings.ReplaceAll(value, "?= =?", "?=\r\n =?")
}

// isMessageID reports whether s can be copied into a header. The value comes from the
// outside, and an id that is a hash of the email is not a real Message-ID.
func isMessageID(s string) bool {
	if len(s) < 3 || len(s) > 900 || s[0] != '<' || s[len(s)-1] != '>' {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r > '~' {
			return false
		}
	}
	return true
}
