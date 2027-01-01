package inbox

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/ticket"
)

// fakeTickets mô phỏng trong bộ nhớ các quy tắc mà SQL thật đảm bảo.
type fakeTickets struct {
	rows       []ticket.Ticket
	failMarkAs error
}

func (f *fakeTickets) Get(_ context.Context, id int64) (ticket.Ticket, error) {
	if id < 1 || int(id) > len(f.rows) {
		return ticket.Ticket{}, ticket.ErrNotFound
	}
	return f.rows[id-1], nil
}

func (f *fakeTickets) UpsertActive(_ context.Context, in ticket.Inbound) (ticket.Ticket, error) {
	for i := range f.rows {
		t := &f.rows[i]
		if t.Channel == in.Channel && t.CustomerEmail == in.CustomerEmail && t.Status != ticket.StatusClosed {
			t.Status, t.LastMessagePreview, t.LastMessageAt = ticket.StatusOpen, in.Preview, in.At
			return *t, nil
		}
	}
	t := ticket.Ticket{
		ID: int64(len(f.rows) + 1), Channel: in.Channel, CustomerEmail: in.CustomerEmail, Subject: in.Subject,
		Status: ticket.StatusOpen, LastMessagePreview: in.Preview, LastMessageAt: in.At,
	}
	f.rows = append(f.rows, t)
	return t, nil
}

func (f *fakeTickets) MarkReplied(_ context.Context, id int64, preview string, at time.Time) error {
	if err := f.failMarkAs; err != nil {
		f.failMarkAs = nil
		return err
	}
	t := &f.rows[id-1]
	if t.Status != ticket.StatusClosed && !t.LastMessageAt.After(at) {
		t.Status, t.LastMessagePreview, t.LastMessageAt = ticket.StatusPending, preview, at
	}
	return nil
}

type fakeMessages struct {
	rows           []conversation.Message
	failInsert     error // lỗi cho đúng một lần Insert tiếp theo
	hideOnFirstGet bool  // giả lập request khác chèn xen giữa bước tìm và bước chèn
}

func (f *fakeMessages) Insert(_ context.Context, m conversation.Message) (conversation.Message, error) {
	if err := f.failInsert; err != nil {
		f.failInsert = nil
		return conversation.Message{}, err
	}
	for _, x := range f.rows {
		sameExternal := m.ExternalID != "" && x.Channel == m.Channel && x.ExternalID == m.ExternalID
		sameClient := m.ClientMessageID != "" && x.TicketID == m.TicketID && x.ClientMessageID == m.ClientMessageID
		if sameExternal || sameClient {
			return conversation.Message{}, conversation.ErrDuplicate
		}
	}
	m.ID = strconv.Itoa(len(f.rows) + 1)
	f.rows = append(f.rows, m)
	return m, nil
}

func (f *fakeMessages) find(match func(conversation.Message) bool) (conversation.Message, error) {
	if f.hideOnFirstGet {
		f.hideOnFirstGet = false
		return conversation.Message{}, conversation.ErrNotFound
	}
	for _, m := range f.rows {
		if match(m) {
			return m, nil
		}
	}
	return conversation.Message{}, conversation.ErrNotFound
}

func (f *fakeMessages) FindByExternalID(_ context.Context, channel, externalID string) (conversation.Message, error) {
	return f.find(func(m conversation.Message) bool { return m.Channel == channel && m.ExternalID == externalID })
}

func (f *fakeMessages) FindByClientID(_ context.Context, ticketID int64, id string) (conversation.Message, error) {
	return f.find(func(m conversation.Message) bool { return m.TicketID == ticketID && m.ClientMessageID == id })
}

func (f *fakeMessages) ListByTicket(context.Context, int64, int) ([]conversation.Message, error) {
	return nil, nil
}

type fixture struct {
	tickets  *fakeTickets
	messages *fakeMessages
	clock    time.Time
	service  *Service
}

func newFixture() *fixture {
	f := &fixture{
		tickets:  &fakeTickets{},
		messages: &fakeMessages{},
		clock:    time.Date(2027, 1, 1, 9, 0, 0, 123456789, time.UTC),
	}
	f.service = NewService(f.tickets, f.messages, func() time.Time { return f.clock })
	return f
}

// receive gửi một tin inbound, mỗi lần cách nhau một phút.
func (f *fixture) receive(t *testing.T, externalID string) Received {
	t.Helper()
	f.clock = f.clock.Add(time.Minute)
	r, err := f.service.ReceiveInbound(context.Background(), inbound(externalID))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *fixture) reply(t *testing.T, in ReplyInput) (conversation.Message, bool) {
	t.Helper()
	f.clock = f.clock.Add(time.Minute)
	m, created, err := f.service.Reply(context.Background(), 1, Author{ID: 9, Name: "Agent"}, in)
	if err != nil {
		t.Fatal(err)
	}
	return m, created
}

func inbound(externalID string) InboundMessage {
	return InboundMessage{
		ExternalID: externalID, Channel: "web", CustomerEmail: "a@example.com",
		CustomerName: "A", Body: "xin chào " + externalID,
	}
}

var replyInput = ReplyInput{ClientMessageID: "11111111-2222-3333-4444-555555555555", Body: "chào bạn"}

func TestReceiveDuplicate(t *testing.T) {
	f := newFixture()
	first := f.receive(t, "m1")
	before := f.tickets.rows[0]
	again := f.receive(t, "m1")

	if first.Duplicate || !again.Duplicate || again.MessageID != first.MessageID || again.TicketID != first.TicketID {
		t.Fatalf("first=%+v again=%+v", first, again)
	}
	if len(f.messages.rows) != 1 || f.tickets.rows[0] != before {
		t.Fatal("duplicate changed data")
	}
	if got := f.messages.rows[0].CreatedAt.Nanosecond() % int(time.Millisecond); got != 0 {
		t.Fatalf("createdAt not truncated to ms: %d", got)
	}
}

func TestReceiveDuplicateRace(t *testing.T) {
	f := newFixture()
	first := f.receive(t, "m1")
	f.messages.hideOnFirstGet = true
	again := f.receive(t, "m1")
	if !again.Duplicate || again.MessageID != first.MessageID || len(f.messages.rows) != 1 {
		t.Fatalf("again=%+v", again)
	}
}

func TestReceiveRetryAfterMessageFailure(t *testing.T) {
	f := newFixture()
	f.messages.failInsert = errors.New("mongo down")
	if _, err := f.service.ReceiveInbound(context.Background(), inbound("m1")); err == nil {
		t.Fatal("want error")
	}
	r := f.receive(t, "m1")
	if r.Duplicate || len(f.tickets.rows) != 1 || len(f.messages.rows) != 1 {
		t.Fatalf("tickets=%d messages=%d result=%+v", len(f.tickets.rows), len(f.messages.rows), r)
	}
}

func TestReply(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	msg, created := f.reply(t, replyInput)
	if !created || msg.AuthorName != "Agent" || msg.Direction != conversation.Outbound {
		t.Fatalf("msg=%+v created=%v", msg, created)
	}
	if tk := f.tickets.rows[0]; tk.Status != ticket.StatusPending || !tk.LastMessageAt.Equal(msg.CreatedAt) {
		t.Fatalf("ticket=%+v", tk)
	}
}

func TestReplyClosed(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	f.tickets.rows[0].Status = ticket.StatusClosed
	_, _, err := f.service.Reply(context.Background(), 1, Author{}, replyInput)
	if !errors.Is(err, ticket.ErrClosed) || len(f.messages.rows) != 1 {
		t.Fatalf("err=%v messages=%d", err, len(f.messages.rows))
	}
}

func TestReplyUnknownTicket(t *testing.T) {
	_, _, err := newFixture().service.Reply(context.Background(), 1, Author{}, replyInput)
	if !errors.Is(err, ticket.ErrNotFound) {
		t.Fatalf("err=%v", err)
	}
}

func TestReplyRetry(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	first, _ := f.reply(t, replyInput)
	f.tickets.rows[0].Status = ticket.StatusClosed // đã đóng vẫn trả lại tin cũ

	again, created := f.reply(t, replyInput)
	if created || again.ID != first.ID || len(f.messages.rows) != 2 {
		t.Fatalf("again=%+v created=%v", again, created)
	}
	if f.tickets.rows[0].Status != ticket.StatusClosed {
		t.Fatal("retry reopened a closed ticket")
	}
}

func TestReplyRetryRepairsTicket(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	f.tickets.failMarkAs = errors.New("postgres down")
	f.clock = f.clock.Add(time.Minute)
	if _, _, err := f.service.Reply(context.Background(), 1, Author{}, replyInput); err == nil {
		t.Fatal("want error")
	}

	_, created := f.reply(t, replyInput)
	if created || f.tickets.rows[0].Status != ticket.StatusPending || len(f.messages.rows) != 2 {
		t.Fatalf("ticket=%+v created=%v", f.tickets.rows[0], created)
	}
}

func TestLateReplyRetryKeepsNewerInbound(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	f.reply(t, replyInput)
	f.receive(t, "m2")
	want := f.tickets.rows[0]

	f.reply(t, replyInput)
	if f.tickets.rows[0] != want || want.Status != ticket.StatusOpen {
		t.Fatalf("ticket=%+v, want %+v", f.tickets.rows[0], want)
	}
}

func TestListMessagesNeverNil(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	messages, err := f.service.ListMessages(context.Background(), 1)
	if err != nil || messages == nil {
		t.Fatalf("messages=%#v err=%v", messages, err)
	}
}

func TestInboundValidation(t *testing.T) {
	tests := []struct {
		field  string
		mutate func(*InboundMessage)
	}{
		{"externalId", func(m *InboundMessage) { m.ExternalID = "" }},
		{"externalId", func(m *InboundMessage) { m.ExternalID = strings.Repeat("a", 201) }},
		{"channel", func(m *InboundMessage) { m.Channel = "Web Chat" }},
		{"channel", func(m *InboundMessage) { m.Channel = strings.Repeat("a", 33) }},
		{"customerEmail", func(m *InboundMessage) { m.CustomerEmail = "not-an-email" }},
		{"customerEmail", func(m *InboundMessage) { m.CustomerEmail = "A <a@example.com>" }},
		{"customerName", func(m *InboundMessage) { m.CustomerName = "  " }},
		{"subject", func(m *InboundMessage) { m.Subject = strings.Repeat("ă", 201) }},
		{"body", func(m *InboundMessage) { m.Body = " \n\t" }},
		{"body", func(m *InboundMessage) { m.Body = strings.Repeat("ă", 10001) }},
		{"body", func(m *InboundMessage) { m.Body = "a\x00b" }},
	}
	for _, tt := range tests {
		in := inbound("m1")
		tt.mutate(&in)
		_, err := in.normalize()
		var invalid ValidationError
		if !errors.As(err, &invalid) || invalid[tt.field] == "" {
			t.Errorf("%s: err=%v %v", tt.field, err, invalid)
		}
	}
}

func TestInboundNormalize(t *testing.T) {
	in := inbound("m1")
	in.CustomerEmail = "  A@Example.COM "
	in.Body = strings.Repeat("ă", 10000) // giới hạn tính theo rune, không theo byte
	got, err := in.normalize()
	if err != nil {
		t.Fatal(err)
	}
	if got.CustomerEmail != "a@example.com" || got.Subject != defaultSubject {
		t.Fatalf("got email=%q subject=%q", got.CustomerEmail, got.Subject)
	}
	if n := len([]rune(preview(got.Body))); n != previewRunes {
		t.Fatalf("preview has %d runes", n)
	}
}

func TestReplyValidation(t *testing.T) {
	for _, in := range []ReplyInput{
		{ClientMessageID: "abc", Body: "x"},
		{ClientMessageID: replyInput.ClientMessageID, Body: "   "},
	} {
		var invalid ValidationError
		if _, err := in.normalize(); !errors.As(err, &invalid) {
			t.Errorf("%+v: err=%v", in, err)
		}
	}
}
