// Package ticket quản lý ticket, chỉ làm việc với PostgreSQL.
package ticket

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

type Status string

const (
	StatusOpen    Status = "open"    // chờ nhân viên
	StatusPending Status = "pending" // đã trả lời, chờ khách
	StatusClosed  Status = "closed"
)

type Ticket struct {
	ID                 int64     `json:"id"`
	Channel            string    `json:"channel"`
	CustomerEmail      string    `json:"customerEmail"`
	CustomerName       string    `json:"customerName"`
	Subject            string    `json:"subject"`
	Status             Status    `json:"status"`
	LastMessagePreview string    `json:"lastMessagePreview"`
	LastMessageAt      time.Time `json:"lastMessageAt"`
	CreatedAt          time.Time `json:"createdAt"`
}

// Inbound là dữ liệu cần để mở hoặc cập nhật ticket khi khách gửi tin.
type Inbound struct {
	Channel       string
	CustomerEmail string
	CustomerName  string
	Subject       string
	Preview       string
	At            time.Time
}

var (
	ErrNotFound         = errors.New("ticket not found")
	ErrClosed           = errors.New("ticket is closed")
	ErrOpenTicketExists = errors.New("customer already has an active ticket")
	ErrInvalidStatus    = errors.New("invalid status")
	ErrInvalidCursor    = errors.New("invalid cursor")
)

// Filter là điều kiện lọc danh sách; trường rỗng nghĩa là không lọc theo trường đó.
type Filter struct {
	Status        Status
	Query         string // tìm trong tên, email, tiêu đề và tin cuối
	CustomerEmail string // khớp chính xác
}

// Cursor trỏ tới ticket cuối của trang trước (keyset pagination).
type Cursor struct {
	LastMessageAt time.Time
	ID            int64
}

func (c Cursor) Encode() string {
	// RFC3339Nano giữ nguyên micro giây của PostgreSQL; làm tròn sẽ sót hoặc lặp dòng.
	raw := c.LastMessageAt.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func DecodeCursor(s string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, ErrInvalidCursor
	}
	at, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, ErrInvalidCursor
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return Cursor{}, ErrInvalidCursor
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return Cursor{}, ErrInvalidCursor
	}
	return Cursor{LastMessageAt: t, ID: n}, nil
}
