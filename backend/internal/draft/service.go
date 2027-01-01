package draft

import (
	"context"
	"fmt"
	"slices"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/ticket"
)

// recentMessages is how far back to look for the customer's last message.
const recentMessages = 500

type Store interface {
	Current(ctx context.Context, ticketID int64) (*Draft, error)
	Regenerate(ctx context.Context, ticketID int64, messageAt time.Time) (Draft, error)
	Dismiss(ctx context.Context, ticketID, draftID int64) (bool, error)
}

type Tickets interface {
	Get(ctx context.Context, id int64) (ticket.Ticket, error)
}

type Messages interface {
	ListByTicket(ctx context.Context, ticketID int64, limit int) ([]conversation.Message, error)
}

// Notifier tells the open clients that a ticket has just changed.
type Notifier interface {
	TicketChanged(ctx context.Context, ticketID int64)
}

// Service is what the agent does with drafts.
type Service struct {
	store    Store
	tickets  Tickets
	messages Messages
	notifier Notifier
}

func NewService(store Store, tickets Tickets, messages Messages, notifier Notifier) *Service {
	return &Service{store: store, tickets: tickets, messages: messages, notifier: notifier}
}

// Get returns nil when there is no draft to show.
func (s *Service) Get(ctx context.Context, ticketID int64) (*Draft, error) {
	t, err := s.tickets.Get(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("get ticket: %w", err)
	}
	if t.Status != ticket.StatusOpen {
		return nil, nil
	}
	return s.store.Current(ctx, ticketID)
}

// Regenerate returns nil when the ticket has no customer message to answer.
func (s *Service) Regenerate(ctx context.Context, ticketID int64) (*Draft, error) {
	t, err := s.tickets.Get(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("get ticket: %w", err)
	}
	if t.Status != ticket.StatusOpen {
		return nil, ErrTicketNotOpen
	}
	messages, err := s.messages.ListByTicket(ctx, ticketID, recentMessages)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	for _, m := range slices.Backward(messages) {
		if m.Direction != conversation.Inbound {
			continue
		}
		d, err := s.store.Regenerate(ctx, ticketID, m.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("regenerate: %w", err)
		}
		s.notifier.TicketChanged(ctx, ticketID)
		return &d, nil
	}
	return nil, nil
}

func (s *Service) Dismiss(ctx context.Context, ticketID, draftID int64) error {
	dismissed, err := s.store.Dismiss(ctx, ticketID, draftID)
	if err != nil {
		return fmt.Errorf("dismiss: %w", err)
	}
	if dismissed {
		s.notifier.TicketChanged(ctx, ticketID)
	}
	return nil
}
