package inbox

import (
	"context"
	"fmt"
	"strings"
	"time"

	"support-inbox/backend/internal/chattoken"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/inbound"
)

// newDelivery decides what happens to a reply, see docs/channels.md.
func newDelivery(channel, customerRef string, at time.Time) *conversation.Delivery {
	status := conversation.DeliveryUnsupported
	switch {
	case channel == inbound.ChannelEmail:
		status = conversation.DeliveryPending // the sender picks it up
	case channel == inbound.ChannelWeb && strings.HasPrefix(customerRef, chattoken.RefPrefix):
		status = conversation.DeliverySent // the chat window reads it from the database
	}
	return &conversation.Delivery{Status: status, NextAttemptAt: at}
}

// Retry sends a failed reply again.
func (s *Service) Retry(ctx context.Context, ticketID int64, messageID string) (conversation.Message, error) {
	if _, err := s.tickets.Get(ctx, ticketID); err != nil {
		return conversation.Message{}, fmt.Errorf("get ticket: %w", err)
	}
	m, err := s.messages.Retry(ctx, ticketID, messageID, timestamp(s.now()))
	if err != nil {
		return conversation.Message{}, fmt.Errorf("retry message: %w", err)
	}
	// With the message's own time, a ticket the customer has written to since stays open.
	if err := s.tickets.MarkReplied(ctx, ticketID, preview(m.Body), m.CreatedAt); err != nil {
		return conversation.Message{}, fmt.Errorf("mark ticket replied: %w", err)
	}
	s.notifier.TicketChanged(ctx, ticketID)
	return m, nil
}
