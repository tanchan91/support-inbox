// Package inbox holds the use cases that touch both databases.
//
// There is no shared transaction between PostgreSQL and MongoDB, so consistency relies
// on a fixed write order, unique indexes on both sides, and every step being repeatable.
// On an error, the sender only has to send again with the same id.
package inbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/ticket"
)

const maxListedMessages = 500

// TicketStore is what inbox needs from the ticket side.
type TicketStore interface {
	Get(ctx context.Context, id int64) (ticket.Ticket, error)
	UpsertActive(ctx context.Context, in ticket.Inbound) (ticket.Ticket, error)
	MarkReplied(ctx context.Context, id int64, preview string, at time.Time) error
}

// MessageStore is what inbox needs from the conversation side.
type MessageStore interface {
	Insert(ctx context.Context, m conversation.Message) (conversation.Message, error)
	FindByExternalID(ctx context.Context, channel, externalID string) (conversation.Message, error)
	FindByClientID(ctx context.Context, ticketID int64, clientMessageID string) (conversation.Message, error)
	ListByTicket(ctx context.Context, ticketID int64, limit int) ([]conversation.Message, error)
	Retry(ctx context.Context, ticketID int64, messageID string, now time.Time) (conversation.Message, error)
}

// DraftStore is what inbox needs from the AI drafts.
type DraftStore interface {
	Request(ctx context.Context, ticketID int64, messageAt time.Time) error
	RecordReply(ctx context.Context, ticketID, draftID int64, body string) error
}

// Notifier tells the open clients that a ticket has just changed. It returns no error:
// the data is already written, and a failed notification must not fail the operation.
type Notifier interface {
	TicketChanged(ctx context.Context, ticketID int64)
}

type Service struct {
	tickets  TicketStore
	messages MessageStore
	drafts   DraftStore
	notifier Notifier
	now      func() time.Time
}

func NewService(tickets TicketStore, messages MessageStore, drafts DraftStore, notifier Notifier, now func() time.Time) *Service {
	return &Service{tickets: tickets, messages: messages, drafts: drafts, notifier: notifier, now: now}
}

type Received struct {
	TicketID  int64
	MessageID string
	// At is when the stored message was received; for a duplicate, the first time.
	At        time.Time
	Duplicate bool
}

// ReceiveInbound accepts one message from a customer. receivedAt is when intake got the
// message, so a message that is reprocessed minutes later still lands in the right place
// in the conversation. Calling it again with the same (channel, externalId) is safe.
func (s *Service) ReceiveInbound(ctx context.Context, in inbound.Message, receivedAt time.Time) (Received, error) {
	in, err := in.Normalize()
	if err != nil {
		return Received{}, err
	}
	result, err := s.store(ctx, in, timestamp(receivedAt))
	if err != nil {
		return Received{}, err
	}
	// Also for a duplicate, in case the process died last time right after storing.
	err = s.drafts.Request(ctx, result.TicketID, result.At)
	// Notify even if that failed: the message is stored and must show up.
	s.notifier.TicketChanged(ctx, result.TicketID)
	if err != nil {
		return Received{}, fmt.Errorf("request draft: %w", err)
	}
	return result, nil
}

func (s *Service) store(ctx context.Context, in inbound.Message, at time.Time) (Received, error) {
	// 1. If this message was already received, do not touch the data again.
	existing, err := s.messages.FindByExternalID(ctx, in.Channel, in.ExternalID)
	if err == nil {
		return duplicateOf(existing), nil
	}
	if !errors.Is(err, conversation.ErrNotFound) {
		return Received{}, fmt.Errorf("find message: %w", err)
	}

	// 2. Write the ticket first because the message needs a ticketId.
	t, err := s.tickets.UpsertActive(ctx, ticket.Inbound{
		Channel:       in.Channel,
		CustomerRef:   in.CustomerRef,
		CustomerEmail: in.CustomerEmail,
		CustomerName:  in.CustomerName,
		Subject:       in.Subject,
		Preview:       preview(in.Body),
		At:            at,
	})
	if err != nil {
		return Received{}, fmt.Errorf("upsert ticket: %w", err)
	}

	// 3. If this step fails, the sender retries: step 2 hits the same open ticket and
	// the message is inserted there, so no extra copy is created.
	m, err := s.messages.Insert(ctx, conversation.Message{
		TicketID:        t.ID,
		TicketCreatedAt: t.CreatedAt,
		Direction:       conversation.Inbound,
		Channel:         in.Channel,
		ExternalID:      in.ExternalID,
		AuthorName:      in.CustomerName,
		Body:            in.Body,
		CreatedAt:       at,
	})
	if errors.Is(err, conversation.ErrDuplicate) {
		// Another request with the same externalId inserted it between steps 1 and 3.
		existing, err := s.messages.FindByExternalID(ctx, in.Channel, in.ExternalID)
		if err != nil {
			return Received{}, fmt.Errorf("find duplicate message: %w", err)
		}
		return duplicateOf(existing), nil
	}
	if err != nil {
		return Received{}, fmt.Errorf("insert message: %w", err)
	}
	return Received{TicketID: t.ID, MessageID: m.ID, At: m.CreatedAt}, nil
}

// Author is the agent who is replying.
type Author struct {
	ID   int64
	Name string
}

// Reply stores an agent's reply. created is false when the clientMessageId was already
// stored.
func (s *Service) Reply(ctx context.Context, ticketID int64, author Author, in ReplyInput) (msg conversation.Message, created bool, err error) {
	in, err = in.normalize()
	if err != nil {
		return msg, false, err
	}
	t, err := s.tickets.Get(ctx, ticketID)
	if err != nil {
		return msg, false, fmt.Errorf("get ticket: %w", err)
	}

	// Look for the old message before checking closed: resending a stored message must
	// still return 200.
	existing, err := s.messages.FindByClientID(ctx, ticketID, in.ClientMessageID)
	if err == nil {
		return s.replayReply(ctx, existing)
	}
	if !errors.Is(err, conversation.ErrNotFound) {
		return msg, false, fmt.Errorf("find message: %w", err)
	}
	if t.Status == ticket.StatusClosed {
		return msg, false, ticket.ErrClosed
	}

	// Write the message first: a ticket that changes status late is better than one that
	// says "replied" with no message.
	at := timestamp(s.now())
	msg, err = s.messages.Insert(ctx, conversation.Message{
		TicketID:        ticketID,
		TicketCreatedAt: t.CreatedAt,
		Direction:       conversation.Outbound,
		Channel:         t.Channel,
		ClientMessageID: in.ClientMessageID,
		AuthorName:      author.Name,
		AuthorID:        author.ID,
		Body:            in.Body,
		CreatedAt:       at,
		Delivery:        newDelivery(t.Channel, t.CustomerRef, at),
	})
	if errors.Is(err, conversation.ErrDuplicate) {
		existing, err := s.messages.FindByClientID(ctx, ticketID, in.ClientMessageID)
		if err != nil {
			return msg, false, fmt.Errorf("find duplicate message: %w", err)
		}
		return s.replayReply(ctx, existing)
	}
	if err != nil {
		return msg, false, fmt.Errorf("insert message: %w", err)
	}
	if err := s.tickets.MarkReplied(ctx, ticketID, preview(msg.Body), msg.CreatedAt); err != nil {
		return msg, false, fmt.Errorf("mark ticket replied: %w", err)
	}
	// Only a measurement: the reply is stored, so a failure here must not fail it. It
	// comes after MarkReplied, from when on no draft can become ready unnoticed.
	if err := s.drafts.RecordReply(ctx, ticketID, in.DraftID, msg.Body); err != nil {
		slog.WarnContext(ctx, "record draft outcome", "ticket_id", ticketID, "error", err)
	}
	s.notifier.TicketChanged(ctx, ticketID)
	return msg, true, nil
}

// replayReply updates the ticket again, in case the previous attempt died between the
// two writes. MarkReplied is conditional, so it does nothing if the ticket already has a
// newer message.
func (s *Service) replayReply(ctx context.Context, m conversation.Message) (conversation.Message, bool, error) {
	// A failed delivery has reopened the ticket on purpose; marking it replied again
	// would hide that the customer got nothing.
	if m.Delivery == nil || m.Delivery.Status != conversation.DeliveryFailed {
		if err := s.tickets.MarkReplied(ctx, m.TicketID, preview(m.Body), m.CreatedAt); err != nil {
			return conversation.Message{}, false, fmt.Errorf("mark ticket replied: %w", err)
		}
	}
	s.notifier.TicketChanged(ctx, m.TicketID)
	return m, false, nil
}

// ListMessages returns the ticket's messages, oldest first.
func (s *Service) ListMessages(ctx context.Context, ticketID int64) ([]conversation.Message, error) {
	if _, err := s.tickets.Get(ctx, ticketID); err != nil {
		return nil, fmt.Errorf("get ticket: %w", err)
	}
	messages, err := s.messages.ListByTicket(ctx, ticketID, maxListedMessages)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	if messages == nil {
		messages = []conversation.Message{}
	}
	return messages, nil
}

// timestamp truncates to milliseconds because MongoDB stores no finer than that. If
// PostgreSQL kept microseconds, the time comparison in MarkReplied would be wrong.
func timestamp(t time.Time) time.Time {
	return t.UTC().Truncate(time.Millisecond)
}

func duplicateOf(m conversation.Message) Received {
	return Received{TicketID: m.TicketID, MessageID: m.ID, At: m.CreatedAt, Duplicate: true}
}
