// Package ticket manages tickets and only works with PostgreSQL.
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
	StatusOpen    Status = "open"    // waiting for an agent
	StatusPending Status = "pending" // replied, waiting for the customer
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
	// CustomerRef is not exposed: on web chat it is the id of the customer's session.
	CustomerRef string `json:"-"`
}

// Inbound is the data needed to open or update a ticket when a customer sends a message.
type Inbound struct {
	Channel       string
	CustomerRef   string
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

// Filter holds the list conditions; an empty field means no filtering on that field.
type Filter struct {
	Status        Status
	Query         string // searches name, email, subject and last message
	CustomerEmail string // exact match
}

// Cursor points to the last ticket of the previous page (keyset pagination).
type Cursor struct {
	LastMessageAt time.Time
	ID            int64
}

func (c Cursor) Encode() string {
	// RFC3339Nano keeps PostgreSQL's microseconds; rounding would skip or repeat rows.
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
