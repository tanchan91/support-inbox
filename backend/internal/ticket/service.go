package ticket

import (
	"context"
	"slices"
)

// Store is the part of Repo that the service needs.
type Store interface {
	Get(ctx context.Context, id int64) (Ticket, error)
	List(ctx context.Context, filter Filter, cursor *Cursor, limit int) ([]Ticket, error)
	Counts(ctx context.Context) (map[Status]int, error)
	SetStatus(ctx context.Context, id int64, status Status) (Ticket, error)
	SetLabels(ctx context.Context, id int64, topic *Topic, urgent *bool) (Ticket, error)
}

// Notifier tells the open clients that a ticket has just changed.
type Notifier interface {
	TicketChanged(ctx context.Context, ticketID int64)
}

type Service struct {
	store    Store
	notifier Notifier
}

func NewService(store Store, notifier Notifier) *Service {
	return &Service{store: store, notifier: notifier}
}

func (s *Service) Get(ctx context.Context, id int64) (Ticket, error) {
	return s.store.Get(ctx, id)
}

// List returns one page of tickets; next is nil when there are no more.
func (s *Service) List(ctx context.Context, filter Filter, cursor *Cursor, limit int) (page []Ticket, next *Cursor, err error) {
	// Fetch one extra row to know whether there is a next page without a COUNT.
	tickets, err := s.store.List(ctx, filter, cursor, limit+1)
	if err != nil {
		return nil, nil, err
	}
	if len(tickets) > limit {
		tickets = tickets[:limit]
		last := tickets[limit-1]
		next = &Cursor{LastMessageAt: last.LastMessageAt, ID: last.ID}
	}
	if tickets == nil {
		tickets = []Ticket{} // JSON must be [] rather than null
	}
	return tickets, next, nil
}

func (s *Service) Counts(ctx context.Context) (map[Status]int, error) {
	return s.store.Counts(ctx)
}

// SetStatus accepts only open or closed; the system sets pending when a reply is sent.
func (s *Service) SetStatus(ctx context.Context, id int64, status Status) (Ticket, error) {
	if status != StatusOpen && status != StatusClosed {
		return Ticket{}, ErrInvalidStatus
	}
	t, err := s.store.SetStatus(ctx, id, status)
	if err != nil {
		return Ticket{}, err
	}
	s.notifier.TicketChanged(ctx, t.ID)
	return t, nil
}

// SetLabels is an agent correcting or confirming labels, on a ticket of any status. A nil
// label is left as it was.
func (s *Service) SetLabels(ctx context.Context, id int64, topic *Topic, urgent *bool) (Ticket, error) {
	if topic == nil && urgent == nil {
		return Ticket{}, ErrNoLabels
	}
	if topic != nil && !slices.Contains(Topics, *topic) {
		return Ticket{}, ErrInvalidTopic
	}
	t, err := s.store.SetLabels(ctx, id, topic, urgent)
	if err != nil {
		return Ticket{}, err
	}
	s.notifier.TicketChanged(ctx, t.ID)
	return t, nil
}
