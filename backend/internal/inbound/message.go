// Package inbound định nghĩa tin khách gửi vào: dữ liệu, quy tắc kiểm tra và
// phong bì trong queue. Package này cố ý chỉ dùng thư viện chuẩn, để intake
// không kéo theo driver database.
package inbound

import (
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Message struct {
	ExternalID    string `json:"externalId"`
	Channel       string `json:"channel"`
	CustomerEmail string `json:"customerEmail"`
	CustomerName  string `json:"customerName"`
	Subject       string `json:"subject"`
	Body          string `json:"body"`
}

const defaultSubject = "(không có tiêu đề)"

var channelPattern = regexp.MustCompile(`^[a-z0-9_-]+$`)

// Normalize trả về bản đã chuẩn hoá, hoặc ValidationError.
func (m Message) Normalize() (Message, error) {
	m.CustomerEmail = strings.ToLower(strings.TrimSpace(m.CustomerEmail))
	m.CustomerName = strings.TrimSpace(m.CustomerName)
	m.Subject = strings.TrimSpace(m.Subject)
	if m.Subject == "" {
		m.Subject = defaultSubject
	}

	errs := ValidationError{}
	errs.CheckText("externalId", m.ExternalID, 200)
	errs.CheckText("channel", m.Channel, 32)
	errs.CheckText("customerEmail", m.CustomerEmail, 254)
	errs.CheckText("customerName", m.CustomerName, 120)
	errs.CheckText("subject", m.Subject, 200)
	errs.CheckText("body", m.Body, 10000)
	if errs["channel"] == "" && !channelPattern.MatchString(m.Channel) {
		errs["channel"] = "chỉ gồm a-z, 0-9, _ và -"
	}
	if errs["customerEmail"] == "" {
		// So Address với chuỗi gốc để loại dạng "Tên <a@b.com>".
		addr, err := mail.ParseAddress(m.CustomerEmail)
		if err != nil || addr.Address != m.CustomerEmail {
			errs["customerEmail"] = "email không hợp lệ"
		}
	}
	if len(errs) > 0 {
		return m, errs
	}
	return m, nil
}

// ValidationError là lỗi theo từng trường.
type ValidationError map[string]string

func (ValidationError) Error() string { return "validation failed" }

// CheckText ghi lỗi cho trường rỗng, quá dài hoặc chứa byte 0.
func (e ValidationError) CheckText(field, value string, maxRunes int) {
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
