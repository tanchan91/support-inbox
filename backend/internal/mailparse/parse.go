// Package mailparse turns a raw email from outside into the few fields we need. The
// input is hostile by nature, so every loop and recursion here has a limit.
package mailparse

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	netmail "net/mail"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/emersion/go-message"
	"github.com/emersion/go-message/charset" // importing it registers the charsets
	"golang.org/x/net/html"

	"support-inbox/backend/internal/inbound"
)

const (
	maxDepth        = 10
	maxParts        = 100
	maxIDRunes      = 200
	maxSubjectRunes = 200
	maxNameRunes    = 120
	maxBodyRunes    = 10000
)

var (
	// ErrIgnored is an automatic email: answering it could start an endless exchange
	// between two systems.
	ErrIgnored = errors.New("automatic email")
	ErrInvalid = errors.New("unreadable email")
	ErrEmpty   = errors.New("email has no content")
)

type Email struct {
	MessageID string
	FromEmail string
	FromName  string
	Subject   string
	Body      string
}

// Parse reads a raw email. ownAddress is the address we send from.
func Parse(raw []byte, ownAddress string) (Email, error) {
	// An unknown charset or transfer encoding still gives a readable entity.
	entity, err := message.Read(bytes.NewReader(raw))
	if entity == nil || (err != nil && !message.IsUnknownCharset(err) && !message.IsUnknownEncoding(err)) {
		return Email{}, ErrInvalid
	}
	header := entity.Header

	if isAutomatic(header) {
		return Email{}, ErrIgnored
	}
	parser := netmail.AddressParser{WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader}}
	from, err := parser.Parse(header.Get("From"))
	if err != nil {
		// Bounces often come from a bare "MAILER-DAEMON", which is not a full address.
		if strings.Contains(strings.ToLower(header.Get("From")), "mailer-daemon") {
			return Email{}, ErrIgnored
		}
		return Email{}, ErrInvalid
	}
	local, _, _ := strings.Cut(from.Address, "@")
	if strings.EqualFold(from.Address, ownAddress) ||
		strings.EqualFold(local, "mailer-daemon") || strings.EqualFold(local, "postmaster") {
		return Email{}, ErrIgnored
	}

	var c content
	c.walk(entity, 0)
	body := c.body()
	if body == "" {
		return Email{}, ErrEmpty
	}

	name := truncate(clean(from.Name), maxNameRunes)
	if name == "" {
		name = truncate(local, maxNameRunes)
	}
	subject, err := header.Text("Subject")
	if err != nil {
		subject = header.Get("Subject")
	}
	return Email{
		MessageID: messageID(header.Get("Message-Id"), raw),
		FromEmail: from.Address,
		FromName:  name,
		Subject:   truncate(clean(subject), maxSubjectRunes),
		Body:      body,
	}, nil
}

func isAutomatic(h message.Header) bool {
	value, _, _ := strings.Cut(h.Get("Auto-Submitted"), ";")
	if v := strings.ToLower(strings.TrimSpace(value)); v != "" && v != "no" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "bulk", "junk", "list":
		return true
	}
	return false
}

// messageID is what makes a second delivery of the same email recognizable. Without a
// usable Message-ID, a hash of the whole email does the same job.
func messageID(value string, raw []byte) string {
	id := strings.TrimSpace(value)
	if id == "" || id != clean(id) || utf8.RuneCountInString(id) > maxIDRunes {
		sum := sha256.Sum256(raw)
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	return id
}

// clean makes a header value safe to store: valid UTF-8 on a single line.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
	return strings.TrimSpace(s)
}

func truncate(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:maxRunes]))
}

// content collects what we keep from the MIME tree.
type content struct {
	plain       []string
	html        []string
	attachments int
	parts       int
}

func (c *content) walk(e *message.Entity, depth int) {
	c.parts++
	if depth > maxDepth || c.parts > maxParts {
		return
	}
	if reader := e.MultipartReader(); reader != nil {
		for c.parts <= maxParts {
			part, err := reader.NextPart()
			// A broken or truncated structure ends the loop; what was read is kept.
			if part == nil || (err != nil && !message.IsUnknownCharset(err) && !message.IsUnknownEncoding(err)) {
				return
			}
			c.walk(part, depth+1)
		}
		return
	}

	mediaType, _, err := e.Header.ContentType()
	if err != nil || mediaType == "" {
		mediaType = "text/plain" // the MIME default
	}
	disposition, _, _ := e.Header.ContentDisposition()
	isText := mediaType == "text/plain" || mediaType == "text/html"
	// A multipart without a usable boundary cannot be read and is not a file either.
	if strings.HasPrefix(mediaType, "multipart/") {
		return
	}
	if strings.EqualFold(disposition, "attachment") || !isText {
		c.attachments++
		return
	}
	// A decoding error leaves the text read so far, which is better than nothing.
	data, _ := io.ReadAll(e.Body)
	// PostgreSQL cannot store a 0 byte.
	text := strings.ReplaceAll(strings.ToValidUTF8(string(data), "�"), "\x00", "")
	if mediaType == "text/html" {
		c.html = append(c.html, text)
	} else {
		c.plain = append(c.plain, text)
	}
}

// body prefers the plain text version and falls back to the HTML one.
func (c *content) body() string {
	text := stripQuoted(strings.Join(c.plain, "\n"))
	if text == "" {
		converted := make([]string, len(c.html))
		for i, h := range c.html {
			converted[i] = htmlToText(h)
		}
		text = stripQuoted(strings.Join(converted, "\n"))
	}

	note := ""
	if c.attachments > 0 {
		note = fmt.Sprintf("[Có %d tệp đính kèm, chưa hỗ trợ xem]", c.attachments)
	}
	if note == "" {
		return truncate(text, maxBodyRunes)
	}
	if text == "" {
		return note
	}
	return truncate(text, maxBodyRunes-utf8.RuneCountInString(note)-2) + "\n\n" + note
}

// stripQuoted removes our own earlier reply that the mail client quoted below the
// customer's answer.
func stripQuoted(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	marker := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, inbound.ReplyMarker) })
	if marker < 0 {
		return strings.TrimSpace(strings.Join(lines, "\n"))
	}
	end := marker
	introDropped := false
	for end > 0 {
		line := strings.TrimSpace(lines[end-1])
		switch {
		case line == "" || strings.HasPrefix(line, ">"):
		case !introDropped && strings.HasSuffix(line, ":"): // "On ..., X wrote:"
			introDropped = true
		default:
			return strings.TrimSpace(strings.Join(lines[:end], "\n"))
		}
		end--
	}
	return ""
}

// htmlToText keeps the visible text. It uses the tokenizer, which reads the input once
// and builds no tree, so deeply nested HTML costs nothing extra.
func htmlToText(source string) string {
	z := html.NewTokenizer(strings.NewReader(source))
	var b strings.Builder
	hidden := "" // name of the element whose content is being skipped
	for {
		switch z.Next() {
		case html.ErrorToken: // the end of the input
			return tidyLines(b.String())
		case html.TextToken:
			if hidden == "" {
				// Line breaks in HTML source are only spaces on screen.
				b.WriteString(strings.Map(func(r rune) rune {
					if r == '\n' || r == '\r' || r == '\t' {
						return ' '
					}
					return r
				}, string(z.Text())))
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			raw, _ := z.TagName()
			name := string(raw)
			switch name {
			case "script", "style", "title":
				switch {
				case hidden == "":
					hidden = name
				case hidden == name:
					hidden = ""
				}
			case "br", "p", "div", "li", "tr", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
				b.WriteByte('\n')
			case "td", "th":
				b.WriteByte(' ')
			}
		}
	}
}

// tidyLines collapses the spaces in each line and keeps at most one empty line in a row.
func tidyLines(s string) string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" && (len(lines) == 0 || lines[len(lines)-1] == "") {
			continue
		}
		lines = append(lines, line)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
