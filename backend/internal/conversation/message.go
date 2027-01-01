// Package conversation manages messages and only works with MongoDB.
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

// Message is one message in a conversation. Fields tagged `json:"-"` are not exposed by
// the API.
type Message struct {
	ID              string    `json:"id"`
	TicketID        int64     `json:"ticketId"`
	Direction       Direction `json:"direction"`
	Channel         string    `json:"-"`
	ExternalID      string    `json:"-"` // only on inbound messages
	ClientMessageID string    `json:"-"` // only on outbound messages
	AuthorName      string    `json:"authorName"`
	AuthorID        int64     `json:"-"` // only on outbound messages
	Body            string    `json:"body"`
	CreatedAt       time.Time `json:"createdAt"`
}

var (
	ErrNotFound  = errors.New("message not found")
	ErrDuplicate = errors.New("message already exists")
)
