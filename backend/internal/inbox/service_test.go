package inbox

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"testing"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/ticket"
)

// fakeTickets simulates in memory the rules that the real SQL guarantees.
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
		if t.Channel == in.Channel && t.CustomerRef == in.CustomerRef && t.Status != ticket.StatusClosed {
			t.Status, t.LastMessagePreview, t.LastMessageAt = ticket.StatusOpen, in.Preview, in.At
			return *t, nil
		}
	}
	t := ticket.Ticket{
		ID: int64(len(f.rows) + 1), Channel: in.Channel, CustomerRef: in.CustomerRef, CustomerEmail: in.CustomerEmail, Subject: in.Subject,
		Status: ticket.StatusOpen, LastMessagePreview: in.Preview, LastMessageAt: in.At, CreatedAt: in.At,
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
	failInsert     error // error for only the next Insert
	hideOnFirstGet bool  // simulates another request inserting between find and insert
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

func (f *fakeMessages) Retry(_ context.Context, ticketID int64, id string, _ time.Time) (conversation.Message, error) {
	for i, m := range f.rows {
		if m.ID != id || m.TicketID != ticketID {
			continue
		}
		if m.Delivery == nil || m.Delivery.Status != conversation.DeliveryFailed {
			return conversation.Message{}, conversation.ErrNotRetryable
		}
		f.rows[i].Delivery = &conversation.Delivery{Status: conversation.DeliveryPending}
		return f.rows[i], nil
	}
	return conversation.Message{}, conversation.ErrNotFound
}

type fakeNotifier struct{ ids []int64 }

func (f *fakeNotifier) TicketChanged(_ context.Context, id int64) { f.ids = append(f.ids, id) }

// fakeDrafts records the calls, as "ticket@time" for requests.
type fakeDrafts struct {
	requests []string
	replies  []string
	fail     error
}

func (f *fakeDrafts) Request(_ context.Context, id int64, at time.Time) error {
	f.requests = append(f.requests, strconv.FormatInt(id, 10)+"@"+at.Format(time.RFC3339Nano))
	return f.fail
}

func (f *fakeDrafts) RecordReply(_ context.Context, id, draftID int64, body string) error {
	f.replies = append(f.replies, strconv.FormatInt(id, 10)+":"+strconv.FormatInt(draftID, 10)+":"+body)
	return f.fail
}

type fixture struct {
	drafts   *fakeDrafts
	notifier *fakeNotifier
	tickets  *fakeTickets
	messages *fakeMessages
	clock    time.Time
	service  *Service
}

func newFixture() *fixture {
	f := &fixture{
		tickets:  &fakeTickets{},
		messages: &fakeMessages{},
		notifier: &fakeNotifier{},
		drafts:   &fakeDrafts{},
		clock:    time.Date(2027, 1, 1, 9, 0, 0, 123456789, time.UTC),
	}
	f.service = NewService(f.tickets, f.messages, f.drafts, f.notifier, func() time.Time { return f.clock })
	return f
}

// receive sends one inbound message, each one a minute after the last.
func (f *fixture) receive(t *testing.T, externalID string) Received {
	t.Helper()
	f.clock = f.clock.Add(time.Minute)
	r, err := f.service.ReceiveInbound(context.Background(), message(externalID), f.clock)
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

func message(externalID string) inbound.Message {
	return inbound.Message{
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
	if _, err := f.service.ReceiveInbound(context.Background(), message("m1"), f.clock); err == nil {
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
	f.tickets.rows[0].Status = ticket.StatusClosed // even when closed, the old message is returned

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

func TestNewDelivery(t *testing.T) {
	tests := []struct {
		channel, ref string
		want         conversation.DeliveryStatus
	}{
		{"email", "a@example.com", conversation.DeliveryPending},
		{"web", "chat:ABC", conversation.DeliverySent},
		{"web", "a@example.com", conversation.DeliveryUnsupported},
		{"web", "user-1", conversation.DeliveryUnsupported},
		{"zalo", "chat:ABC", conversation.DeliveryUnsupported},
	}
	for _, tt := range tests {
		if got := newDelivery(tt.channel, tt.ref, time.Time{}); got.Status != tt.want || got.Error != "" {
			t.Errorf("%s %s: %+v, want %s", tt.channel, tt.ref, got, tt.want)
		}
	}
}

func TestRetryDelivery(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	msg, _ := f.reply(t, replyInput)

	if _, err := f.service.Retry(context.Background(), 1, msg.ID); !errors.Is(err, conversation.ErrNotRetryable) {
		t.Fatalf("retry of a message that has not failed: %v", err)
	}

	// What the sender does on a final failure.
	f.messages.rows[1].Delivery = &conversation.Delivery{Status: conversation.DeliveryFailed}
	f.tickets.rows[0].Status = ticket.StatusOpen

	// Sending the same reply request again must not mark the ticket replied.
	if again, _ := f.reply(t, replyInput); again.Delivery.Status != conversation.DeliveryFailed || f.tickets.rows[0].Status != ticket.StatusOpen {
		t.Fatalf("replay: %+v ticket %s", again.Delivery, f.tickets.rows[0].Status)
	}

	got, err := f.service.Retry(context.Background(), 1, msg.ID)
	if err != nil || got.Delivery.Status != conversation.DeliveryPending || f.tickets.rows[0].Status != ticket.StatusPending {
		t.Fatalf("retry: %+v %v ticket %s", got.Delivery, err, f.tickets.rows[0].Status)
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

func TestReplyValidation(t *testing.T) {
	for _, in := range []ReplyInput{
		{ClientMessageID: "abc", Body: "x"},
		{ClientMessageID: replyInput.ClientMessageID, Body: "   "},
	} {
		var invalid inbound.ValidationError
		if _, err := in.normalize(); !errors.As(err, &invalid) {
			t.Errorf("%+v: err=%v", in, err)
		}
	}
}

func TestNotifications(t *testing.T) {
	f := newFixture()
	f.receive(t, "m1")
	f.receive(t, "m1") // a duplicate must still notify again
	f.reply(t, replyInput)
	if !slices.Equal(f.notifier.ids, []int64{1, 1, 1}) {
		t.Fatalf("notified %v", f.notifier.ids)
	}
}

// A dead Redis must not break or slow down a write, even when the client disconnected
// right after the data was stored.
func TestNotifyFailureDoesNotFailWrite(t *testing.T) {
	rdb, err := database.NewRedis("redis://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()
	f := newFixture()
	f.receive(t, "m1")
	f.service = NewService(f.tickets, f.messages, f.drafts,
		realtime.NewPublisher(rdb, "test", slog.New(slog.DiscardHandler)), time.Now)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, created, err := f.service.Reply(ctx, 1, Author{ID: 9, Name: "Agent"}, replyInput); err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("reply took %v", took)
	}
}

func TestInboundRequestsDraft(t *testing.T) {
	f := newFixture()
	in := inbound.Message{ExternalID: "m1", Channel: "web", CustomerEmail: "a@example.com", CustomerName: "A", Body: "hỏi"}
	first := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	f.drafts.fail = errors.New("database down")

	// The message is stored even though the request fails, and the error is returned so
	// that the worker retries.
	if _, err := f.service.ReceiveInbound(context.Background(), in, first); err == nil {
		t.Fatal("no error")
	}
	if len(f.messages.rows) != 1 || len(f.notifier.ids) != 1 {
		t.Fatalf("stored %d, notified %d", len(f.messages.rows), len(f.notifier.ids))
	}

	// The retry is a duplicate and asks again, with the time of the stored message.
	f.drafts.fail = nil
	got, err := f.service.ReceiveInbound(context.Background(), in, first.Add(time.Minute))
	if err != nil || !got.Duplicate {
		t.Fatalf("%+v %v", got, err)
	}
	want := []string{"1@2027-01-01T08:00:00Z", "1@2027-01-01T08:00:00Z"}
	if !slices.Equal(f.drafts.requests, want) {
		t.Fatalf("requests %v", f.drafts.requests)
	}
}

func TestReplyRecordsDraftOutcome(t *testing.T) {
	f := newFixture()
	in := inbound.Message{ExternalID: "m1", Channel: "web", CustomerEmail: "a@example.com", CustomerName: "A", Body: "hỏi"}
	if _, err := f.service.ReceiveInbound(context.Background(), in, f.clock); err != nil {
		t.Fatal(err)
	}
	// A failure to record must not fail the reply.
	f.drafts.fail = errors.New("database down")
	reply := ReplyInput{ClientMessageID: "11111111-1111-1111-1111-111111111111", Body: "đáp", DraftID: 7}
	if _, created, err := f.service.Reply(context.Background(), 1, Author{ID: 1, Name: "B"}, reply); err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	if !slices.Equal(f.drafts.replies, []string{"1:7:đáp"}) {
		t.Fatalf("replies %v", f.drafts.replies)
	}
}
