// Package conversation quản lý tin nhắn, chỉ làm việc với MongoDB.
package conversation

import (
	"errors"
	"time"
)

type Direction string

const (
	Inbound  Direction = "inbound"
	Outbound Direction = "outbound"
)

// Message là một tin trong hội thoại. Các trường `json:"-"` không lộ ra API.
type Message struct {
	ID              string    `json:"id"`
	TicketID        int64     `json:"ticketId"`
	Direction       Direction `json:"direction"`
	Channel         string    `json:"-"`
	ExternalID      string    `json:"-"` // chỉ có ở tin inbound
	ClientMessageID string    `json:"-"` // chỉ có ở tin outbound
	AuthorName      string    `json:"authorName"`
	AuthorID        int64     `json:"-"` // chỉ có ở tin outbound
	Body            string    `json:"body"`
	CreatedAt       time.Time `json:"createdAt"`
}

var (
	ErrNotFound  = errors.New("message not found")
	ErrDuplicate = errors.New("message already exists")
)
