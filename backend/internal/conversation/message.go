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
	TicketCreatedAt time.Time `json:"-"` // copied from the ticket, which never changes it
	Direction       Direction `json:"direction"`
	Channel         string    `json:"-"`
	ExternalID      string    `json:"-"` // only on inbound messages
	ClientMessageID string    `json:"-"` // only on outbound messages
	AuthorName      string    `json:"authorName"`
	AuthorID        int64     `json:"-"` // only on outbound messages
	Body            string    `json:"body"`
	CreatedAt       time.Time `json:"createdAt"`
	Delivery        *Delivery `json:"delivery,omitempty"` // only on outbound messages
}

type DeliveryStatus string

const (
	DeliveryPending     DeliveryStatus = "pending"
	DeliverySent        DeliveryStatus = "sent"
	DeliveryFailed      DeliveryStatus = "failed"
	DeliveryUnsupported DeliveryStatus = "unsupported"
)

type DeliveryError string

const (
	ErrorRejected    DeliveryError = "rejected"    // refused for good, a resend is refused too
	ErrorUnreachable DeliveryError = "unreachable" // every retry failed
)

// Delivery is how far an agent's reply got on its way to the customer. It is stored in
// the message itself, so a reply can never be saved without also being queued to send.
type Delivery struct {
	Status        DeliveryStatus `json:"status"`
	Error         DeliveryError  `json:"error,omitempty"`
	Attempts      int            `json:"-"`
	NextAttemptAt time.Time      `json:"-"`
}

var (
	ErrNotFound  = errors.New("message not found")
	ErrDuplicate = errors.New("message already exists")
	// ErrNotRetryable is returned when resending a message that has not failed.
	ErrNotRetryable = errors.New("message delivery has not failed")
)
