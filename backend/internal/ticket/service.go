package ticket

import "context"

// Store là phần của Repo mà service cần.
type Store interface {
	Get(ctx context.Context, id int64) (Ticket, error)
	List(ctx context.Context, filter Filter, cursor *Cursor, limit int) ([]Ticket, error)
	Counts(ctx context.Context) (map[Status]int, error)
	SetStatus(ctx context.Context, id int64, status Status) (Ticket, error)
}

// Notifier báo cho các client đang mở rằng một ticket vừa đổi.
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

// List trả một trang ticket; next là nil khi đã hết.
func (s *Service) List(ctx context.Context, filter Filter, cursor *Cursor, limit int) (page []Ticket, next *Cursor, err error) {
	// Lấy dư một dòng để biết còn trang sau mà không cần COUNT.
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
		tickets = []Ticket{} // JSON phải là [] chứ không phải null
	}
	return tickets, next, nil
}

func (s *Service) Counts(ctx context.Context) (map[Status]int, error) {
	return s.store.Counts(ctx)
}

// SetStatus chỉ nhận open hoặc closed; pending do hệ thống đặt khi trả lời.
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
