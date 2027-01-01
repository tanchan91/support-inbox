package inbox

import (
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ValidationError là lỗi theo từng trường. Kiểm tra nằm ở đây chứ không ở HTTP
// handler, để consumer RabbitMQ sau này dùng lại được cùng quy tắc.
type ValidationError map[string]string

func (ValidationError) Error() string { return "validation failed" }

type InboundMessage struct {
	ExternalID    string `json:"externalId"`
	Channel       string `json:"channel"`
	CustomerEmail string `json:"customerEmail"`
	CustomerName  string `json:"customerName"`
	Subject       string `json:"subject"`
	Body          string `json:"body"`
}

type ReplyInput struct {
	ClientMessageID string `json:"clientMessageId"`
	Body            string `json:"body"`
}

const (
	defaultSubject = "(không có tiêu đề)"
	previewRunes   = 140
)

var (
	channelPattern = regexp.MustCompile(`^[a-z0-9_-]+$`)
	uuidPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// normalize trả về bản đã chuẩn hoá, hoặc ValidationError.
func (in InboundMessage) normalize() (InboundMessage, error) {
	in.CustomerEmail = strings.ToLower(strings.TrimSpace(in.CustomerEmail))
	in.CustomerName = strings.TrimSpace(in.CustomerName)
	in.Subject = strings.TrimSpace(in.Subject)
	if in.Subject == "" {
		in.Subject = defaultSubject
	}

	errs := ValidationError{}
	errs.checkText("externalId", in.ExternalID, 200)
	errs.checkText("channel", in.Channel, 32)
	errs.checkText("customerEmail", in.CustomerEmail, 254)
	errs.checkText("customerName", in.CustomerName, 120)
	errs.checkText("subject", in.Subject, 200)
	errs.checkText("body", in.Body, 10000)
	if errs["channel"] == "" && !channelPattern.MatchString(in.Channel) {
		errs["channel"] = "chỉ gồm a-z, 0-9, _ và -"
	}
	if errs["customerEmail"] == "" {
		// So Address với chuỗi gốc để loại dạng "Tên <a@b.com>".
		addr, err := mail.ParseAddress(in.CustomerEmail)
		if err != nil || addr.Address != in.CustomerEmail {
			errs["customerEmail"] = "email không hợp lệ"
		}
	}
	if len(errs) > 0 {
		return in, errs
	}
	return in, nil
}

func (in ReplyInput) normalize() (ReplyInput, error) {
	in.ClientMessageID = strings.ToLower(in.ClientMessageID)
	errs := ValidationError{}
	if !uuidPattern.MatchString(in.ClientMessageID) {
		errs["clientMessageId"] = "phải là UUID"
	}
	errs.checkText("body", in.Body, 10000)
	if len(errs) > 0 {
		return in, errs
	}
	return in, nil
}

func (e ValidationError) checkText(field, value string, maxRunes int) {
	switch {
	case strings.TrimSpace(value) == "":
		e[field] = "không được để trống"
	case utf8.RuneCountInString(value) > maxRunes:
		e[field] = "tối đa " + strconv.Itoa(maxRunes) + " ký tự"
	case strings.ContainsRune(value, 0):
		// PostgreSQL không lưu được byte 0; chặn ở đây để trả 400 thay vì 500.
		e[field] = "chứa ký tự không hợp lệ"
	}
}

// preview gộp khoảng trắng rồi cắt theo rune, không cắt đôi ký tự tiếng Việt.
func preview(body string) string {
	s := []rune(strings.Join(strings.Fields(body), " "))
	if len(s) > previewRunes {
		s = s[:previewRunes]
	}
	return string(s)
}
