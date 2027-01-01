// Package inbox chứa các use case đụng tới cả hai database.
//
// Không có transaction chung giữa PostgreSQL và MongoDB, nên tính nhất quán dựa
// vào: thứ tự ghi cố định, unique index ở cả hai bên, và mọi bước lặp lại được.
// Bên gửi chỉ cần gửi lại cùng id khi gặp lỗi.
package inbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/ticket"
)

const maxListedMessages = 500

// TicketStore là những gì inbox cần từ phía ticket.
type TicketStore interface {
	Get(ctx context.Context, id int64) (ticket.Ticket, error)
	UpsertActive(ctx context.Context, in ticket.Inbound) (ticket.Ticket, error)
	MarkReplied(ctx context.Context, id int64, preview string, at time.Time) error
}

// MessageStore là những gì inbox cần từ phía hội thoại.
type MessageStore interface {
	Insert(ctx context.Context, m conversation.Message) (conversation.Message, error)
	FindByExternalID(ctx context.Context, channel, externalID string) (conversation.Message, error)
	FindByClientID(ctx context.Context, ticketID int64, clientMessageID string) (conversation.Message, error)
	ListByTicket(ctx context.Context, ticketID int64, limit int) ([]conversation.Message, error)
}

// Notifier báo cho các client đang mở rằng một ticket vừa đổi. Không trả lỗi:
// dữ liệu đã ghi xong, gửi thông báo hỏng thì không được làm hỏng thao tác.
type Notifier interface {
	TicketChanged(ctx context.Context, ticketID int64)
}

type Service struct {
	tickets  TicketStore
	messages MessageStore
	notifier Notifier
	now      func() time.Time
}

func NewService(tickets TicketStore, messages MessageStore, notifier Notifier, now func() time.Time) *Service {
	return &Service{tickets: tickets, messages: messages, notifier: notifier, now: now}
}

type Received struct {
	TicketID  int64
	MessageID string
	Duplicate bool
}

// ReceiveInbound nhận một tin từ khách. receivedAt là lúc intake nhận tin, nên
// tin phải xử lý lại sau vài phút vẫn nằm đúng chỗ trong hội thoại.
// Gọi lại với cùng (channel, externalId) là an toàn.
func (s *Service) ReceiveInbound(ctx context.Context, in inbound.Message, receivedAt time.Time) (Received, error) {
	in, err := in.Normalize()
	if err != nil {
		return Received{}, err
	}
	result, err := s.store(ctx, in, timestamp(receivedAt))
	if err != nil {
		return Received{}, err
	}
	// Báo cả khi là bản trùng, phòng lần trước tiến trình chết ngay trước lúc báo.
	s.notifier.TicketChanged(ctx, result.TicketID)
	return result, nil
}

func (s *Service) store(ctx context.Context, in inbound.Message, at time.Time) (Received, error) {
	// 1. Đã nhận tin này rồi thì không đụng vào dữ liệu nữa.
	existing, err := s.messages.FindByExternalID(ctx, in.Channel, in.ExternalID)
	if err == nil {
		return duplicateOf(existing), nil
	}
	if !errors.Is(err, conversation.ErrNotFound) {
		return Received{}, fmt.Errorf("find message: %w", err)
	}

	// 2. Ghi ticket trước vì tin nhắn cần ticketId.
	t, err := s.tickets.UpsertActive(ctx, ticket.Inbound{
		Channel:       in.Channel,
		CustomerEmail: in.CustomerEmail,
		CustomerName:  in.CustomerName,
		Subject:       in.Subject,
		Preview:       preview(in.Body),
		At:            at,
	})
	if err != nil {
		return Received{}, fmt.Errorf("upsert ticket: %w", err)
	}

	// 3. Nếu bước này lỗi, bên gửi thử lại: bước 2 trúng đúng ticket đang mở
	// và tin được chèn vào đó, không sinh ra bản thừa.
	m, err := s.messages.Insert(ctx, conversation.Message{
		TicketID:   t.ID,
		Direction:  conversation.Inbound,
		Channel:    in.Channel,
		ExternalID: in.ExternalID,
		AuthorName: in.CustomerName,
		Body:       in.Body,
		CreatedAt:  at,
	})
	if errors.Is(err, conversation.ErrDuplicate) {
		// Một request khác cùng externalId vừa chèn xong giữa bước 1 và 3.
		existing, err := s.messages.FindByExternalID(ctx, in.Channel, in.ExternalID)
		if err != nil {
			return Received{}, fmt.Errorf("find duplicate message: %w", err)
		}
		return duplicateOf(existing), nil
	}
	if err != nil {
		return Received{}, fmt.Errorf("insert message: %w", err)
	}
	return Received{TicketID: t.ID, MessageID: m.ID}, nil
}

// Author là nhân viên đang trả lời.
type Author struct {
	ID   int64
	Name string
}

// Reply lưu câu trả lời của nhân viên. created là false khi clientMessageId đã được lưu trước đó.
func (s *Service) Reply(ctx context.Context, ticketID int64, author Author, in ReplyInput) (msg conversation.Message, created bool, err error) {
	in, err = in.normalize()
	if err != nil {
		return msg, false, err
	}
	t, err := s.tickets.Get(ctx, ticketID)
	if err != nil {
		return msg, false, fmt.Errorf("get ticket: %w", err)
	}

	// Tìm tin cũ trước khi kiểm tra closed: gửi lại một tin đã lưu vẫn phải trả 200.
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

	// Ghi tin trước: thà ticket chậm chuyển trạng thái còn hơn báo "đã trả lời" mà không có tin.
	msg, err = s.messages.Insert(ctx, conversation.Message{
		TicketID:        ticketID,
		Direction:       conversation.Outbound,
		Channel:         t.Channel,
		ClientMessageID: in.ClientMessageID,
		AuthorName:      author.Name,
		AuthorID:        author.ID,
		Body:            in.Body,
		CreatedAt:       timestamp(s.now()),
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
	s.notifier.TicketChanged(ctx, ticketID)
	return msg, true, nil
}

// replayReply cập nhật lại ticket phòng khi lần trước chết giữa hai lần ghi.
// MarkReplied có điều kiện nên không làm gì nếu ticket đã có tin mới hơn.
func (s *Service) replayReply(ctx context.Context, m conversation.Message) (conversation.Message, bool, error) {
	if err := s.tickets.MarkReplied(ctx, m.TicketID, preview(m.Body), m.CreatedAt); err != nil {
		return conversation.Message{}, false, fmt.Errorf("mark ticket replied: %w", err)
	}
	s.notifier.TicketChanged(ctx, m.TicketID)
	return m, false, nil
}

// ListMessages trả các tin của ticket, cũ trước mới sau.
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

// timestamp cắt về mili giây vì MongoDB chỉ lưu tới đó. Nếu PostgreSQL giữ micro
// giây thì điều kiện so sánh thời gian trong MarkReplied sẽ sai.
func timestamp(t time.Time) time.Time {
	return t.UTC().Truncate(time.Millisecond)
}

func duplicateOf(m conversation.Message) Received {
	return Received{TicketID: m.TicketID, MessageID: m.ID, Duplicate: true}
}
