// Package chat is the read side of the web chat: what a customer can see. Who the
// customer is comes only from the verified chat token.
package chat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"support-inbox/backend/internal/chattoken"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/ticket"
)

const (
	maxMessages    = 200
	maxTickets     = 100
	maxConnections = 5 // per session: a few tabs
)

type TicketStore interface {
	ListByCustomerRef(ctx context.Context, channel, ref string, limit int) ([]ticket.Ticket, error)
}

type MessageStore interface {
	ListByTickets(ctx context.Context, ticketIDs []int64, limit int) ([]conversation.Message, error)
}

type Handler struct {
	tokens   *chattoken.Tokens
	tickets  TicketStore
	messages MessageStore
	hub      *realtime.Hub
}

func NewHandler(tokens *chattoken.Tokens, tickets TicketStore, messages MessageStore, hub *realtime.Hub) *Handler {
	return &Handler{tokens: tokens, tickets: tickets, messages: messages, hub: hub}
}

// Message is what a customer sees: no ticket id, status or agent email.
type Message struct {
	ID              string    `json:"id"`
	ClientMessageID string    `json:"clientMessageId,omitempty"`
	From            string    `json:"from"`
	AuthorName      string    `json:"authorName"`
	Body            string    `json:"body"`
	CreatedAt       time.Time `json:"createdAt"`
}

type conversationView struct {
	Customer struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"customer"`
	Messages []Message `json:"messages"`
	Closed   bool      `json:"closed"`
}

// Messages serves GET /api/chat/messages.
func (h *Handler) Messages(w http.ResponseWriter, r *http.Request) {
	session, err := h.tokens.FromRequest(r)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	view, err := h.load(r.Context(), session)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, view)
}

func (h *Handler) load(ctx context.Context, session chattoken.Session) (conversationView, error) {
	view := conversationView{Messages: []Message{}}
	view.Customer.Name, view.Customer.Email = session.Name, session.Email

	tickets, err := h.tickets.ListByCustomerRef(ctx, inbound.ChannelWeb, session.Ref(), maxTickets)
	if err != nil {
		return view, fmt.Errorf("list tickets: %w", err)
	}
	if len(tickets) == 0 {
		return view, nil
	}
	view.Closed = tickets[0].Status == ticket.StatusClosed

	ids := make([]int64, len(tickets))
	for i, t := range tickets {
		ids[i] = t.ID
	}
	messages, err := h.messages.ListByTickets(ctx, ids, maxMessages)
	if err != nil {
		return view, fmt.Errorf("list messages: %w", err)
	}
	for _, m := range messages {
		out := Message{ID: m.ID, From: "agent", AuthorName: m.AuthorName, Body: m.Body, CreatedAt: m.CreatedAt}
		if m.Direction == conversation.Inbound {
			out.From = "customer"
			// intake built the external id as "<session id>:<client message id>".
			out.ClientMessageID, _ = strings.CutPrefix(m.ExternalID, session.ID+":")
		}
		view.Messages = append(view.Messages, out)
	}
	return view, nil
}

// Socket serves GET /api/chat/ws.
func (h *Handler) Socket(w http.ResponseWriter, r *http.Request) {
	session, err := h.tokens.FromRequest(r)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	realtime.Serve(w, r, h.hub, session.Ref(), maxConnections, session.ExpiresAt)
}

// RefLookup finds which chat customer a changed ticket belongs to.
func RefLookup(tickets interface {
	Get(ctx context.Context, id int64) (ticket.Ticket, error)
}) func(context.Context, int64) (string, error) {
	return func(ctx context.Context, ticketID int64) (string, error) {
		t, err := tickets.Get(ctx, ticketID)
		if errors.Is(err, ticket.ErrNotFound) {
			return "", nil
		}
		if err != nil || t.Channel != inbound.ChannelWeb || !strings.HasPrefix(t.CustomerRef, chattoken.RefPrefix) {
			return "", err
		}
		return t.CustomerRef, nil
	}
}
