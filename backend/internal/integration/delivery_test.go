//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/mailer"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/sender"
	"support-inbox/backend/internal/smtptest"
	"support-inbox/backend/internal/ticket"
)

var mailFrom = mail.Address{Name: "Hỗ trợ", Address: "support@example.com"}

// fastTiming keeps the real number of retries but does not wait minutes for them.
var fastTiming = sender.Timing{
	Poll:  20 * time.Millisecond,
	Lease: 30 * time.Second,
	RetryDelays: []time.Duration{
		50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond,
	},
}

// startSender runs a real sender against the fake mail server until the test ends.
func (a *app) startSender(t *testing.T, smtpAddr string, timing sender.Timing) {
	t.Helper()
	s := sender.New(conversation.NewRepo(a.mongo), ticket.NewRepo(a.pool),
		mailer.New(mailer.Config{Addr: smtpAddr, From: mailFrom}),
		realtime.NewPublisher(a.rdb, a.channel, logger), timing, logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// emailTicket stores a customer email the way the worker does.
func (a *app) emailTicket(t *testing.T, externalID, address string) int64 {
	t.Helper()
	m := message(externalID, address)
	m.Channel = inbound.ChannelEmail
	r, err := a.inbox.ReceiveInbound(context.Background(), m, time.Now())
	must(t, err)
	return r.TicketID
}

// newUUID returns a random value in the shape of a UUID.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (a *app) reply(t *testing.T, ticketID int64, body string) conversation.Message {
	t.Helper()
	var out struct {
		Message conversation.Message `json:"message"`
	}
	a.do(t, "POST", fmt.Sprintf("/api/tickets/%d/messages", ticketID),
		map[string]string{"clientMessageId": newUUID(), "body": body}, 201, &out)
	return out.Message
}

// delivery reads the state of one reply through the API.
func (a *app) delivery(t *testing.T, ticketID int64, messageID string) conversation.Delivery {
	t.Helper()
	for _, m := range a.messages(t, ticketID) {
		if m.ID == messageID && m.Delivery != nil {
			return *m.Delivery
		}
	}
	t.Fatalf("no delivery on message %s", messageID)
	return conversation.Delivery{}
}

func (a *app) waitDelivery(t *testing.T, ticketID int64, messageID string, want conversation.DeliveryStatus) conversation.Delivery {
	t.Helper()
	var d conversation.Delivery
	eventually(t, func() bool {
		d = a.delivery(t, ticketID, messageID)
		return d.Status == want
	})
	return d
}

// postEmail delivers a raw email to intake, like a mail receiving service.
func (q *queues) postEmail(t *testing.T, raw string) {
	t.Helper()
	req, err := http.NewRequest("POST", q.intake+"/api/inbound/email", strings.NewReader(raw))
	must(t, err)
	req.Header.Set("X-Inbound-Token", inboundToken)
	req.Header.Set("Content-Type", "message/rfc822")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	must(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 202 {
		t.Fatalf("email: %d %s", resp.StatusCode, body)
	}
}

// The whole round trip: a customer emails, an agent replies, the customer answers.
func TestEmailRoundTrip(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	q.startWorker(t)
	server := smtptest.New(t)

	first := strings.Join([]string{
		"From: Lan <Lan@Example.com>", "Subject: Đơn hàng", "Message-ID: <first@mail.test>",
		"Content-Type: text/plain; charset=utf-8", "", "Đơn của tôi đâu?",
	}, "\r\n")
	q.postEmail(t, first)
	id := a.waitMessages(t, 1)
	if got := a.ticket(t, id); got.Channel != "email" || got.CustomerEmail != "lan@example.com" || got.Subject != "Đơn hàng" {
		t.Fatalf("ticket: %+v", got)
	}

	conn := a.connect(t)
	reply := a.reply(t, id, "Đang giao ạ")
	if reply.Delivery == nil || reply.Delivery.Status != conversation.DeliveryPending {
		t.Fatalf("new reply: %+v", reply.Delivery)
	}
	a.startSender(t, server.Addr, fastTiming)
	a.waitDelivery(t, id, reply.ID, conversation.DeliverySent)
	readType(t, conn, "ticket.changed")
	if got := a.ticket(t, id).Status; got != ticket.StatusPending {
		t.Fatalf("status %s", got)
	}

	time.Sleep(200 * time.Millisecond) // several polls: a sent message must not go out again
	mails := server.Mails()
	if len(mails) != 1 || mails[0].To != "lan@example.com" {
		t.Fatalf("mails: %+v", mails)
	}
	sent, err := mail.ReadMessage(strings.NewReader(mails[0].Text()))
	must(t, err)
	if sent.Header.Get("In-Reply-To") != "<first@mail.test>" || sent.Header.Get("Message-Id") != "<msg-"+reply.ID+"@example.com>" {
		t.Fatalf("headers: %v", sent.Header)
	}

	// The customer answers with our email quoted; it joins the same ticket, without the quote.
	q.postEmail(t, strings.Join([]string{
		"From: lan@example.com", "Subject: Re: Đơn hàng", "Message-ID: <second@mail.test>",
		"Content-Type: text/plain; charset=utf-8", "",
		"Cảm ơn nhé", "", "Vào hôm nay, Hỗ trợ đã viết:", "> " + inbound.ReplyMarker, ">", "> Đang giao ạ",
	}, "\r\n"))
	if got := a.waitMessages(t, 3); got != id {
		t.Fatalf("ticket %d, want %d", got, id)
	}
	if last := a.messages(t, id)[2]; last.Body != "Cảm ơn nhé" || last.Direction != conversation.Inbound {
		t.Fatalf("answer: %+v", last)
	}
	if got := a.ticket(t, id).Status; got != ticket.StatusOpen {
		t.Fatalf("status %s", got)
	}
}

func TestDeliveryRetriesThenSucceeds(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	server := smtptest.New(t)
	var mu sync.Mutex
	attempts := 0
	server.Answer(func(stage, _ string) string {
		mu.Lock()
		defer mu.Unlock()
		if stage != smtptest.Rcpt {
			return ""
		}
		attempts++
		if attempts <= 2 {
			return "451 try later"
		}
		return ""
	})
	id := a.emailTicket(t, "<m1@x>", "a@example.com")
	reply := a.reply(t, id, "Chào")
	a.startSender(t, server.Addr, fastTiming)

	a.waitDelivery(t, id, reply.ID, conversation.DeliverySent)
	mu.Lock()
	defer mu.Unlock()
	if attempts != 3 || len(server.Mails()) != 1 || a.ticket(t, id).Status != ticket.StatusPending {
		t.Fatalf("attempts=%d mails=%d", attempts, len(server.Mails()))
	}
}

func TestDeliveryFailureAndManualRetry(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	server := smtptest.New(t)
	refuse := func(stage, _ string) string {
		if stage == smtptest.Rcpt {
			return "550 no such user"
		}
		return ""
	}
	server.Answer(refuse)
	id := a.emailTicket(t, "<m1@x>", "a@example.com")
	other := a.emailTicket(t, "<m2@x>", "b@example.com")
	var first struct {
		Message conversation.Message `json:"message"`
	}
	request := map[string]string{"clientMessageId": newUUID(), "body": "Chào"}
	path := fmt.Sprintf("/api/tickets/%d/messages", id)
	a.do(t, "POST", path, request, 201, &first)
	reply := first.Message
	retry := func(ticketID int64, messageID string, status int, out any) {
		t.Helper()
		a.do(t, "POST", fmt.Sprintf("/api/tickets/%d/messages/%s/retry", ticketID, messageID), nil, status, out)
	}
	var problem errorBody
	retry(id, reply.ID, 409, &problem) // still pending
	if problem.Error.Code != "not_retryable" {
		t.Fatalf("code %q", problem.Error.Code)
	}

	a.startSender(t, server.Addr, fastTiming)
	failed := a.waitDelivery(t, id, reply.ID, conversation.DeliveryFailed)
	if failed.Error != conversation.ErrorRejected || a.ticket(t, id).Status != ticket.StatusOpen {
		t.Fatalf("%+v, ticket %s", failed, a.ticket(t, id).Status)
	}
	// Resending the original request returns the failed message and changes nothing.
	a.do(t, "POST", path, request, 200, nil)
	if got := a.ticket(t, id).Status; got != ticket.StatusOpen {
		t.Fatalf("status after replay %s", got)
	}

	retry(other, reply.ID, 404, nil) // another ticket's message
	retry(id, "ffffffffffffffffffffffff", 404, nil)
	retry(id, "nonsense", 404, nil)
	retry(999999, reply.ID, 404, nil)

	server.Answer(nil)
	var out struct {
		Message conversation.Message `json:"message"`
	}
	retry(id, reply.ID, 200, &out)
	if out.Message.Delivery == nil || out.Message.Delivery.Status != conversation.DeliveryPending || out.Message.Delivery.Error != "" {
		t.Fatalf("retried: %+v", out.Message.Delivery)
	}
	a.waitDelivery(t, id, reply.ID, conversation.DeliverySent)
	if len(server.Mails()) != 1 || a.ticket(t, id).Status != ticket.StatusPending {
		t.Fatalf("mails=%d status=%s", len(server.Mails()), a.ticket(t, id).Status)
	}
}

func TestDeliveryGivesUp(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	server := smtptest.New(t)
	var mu sync.Mutex
	attempts := 0
	server.Answer(func(stage, _ string) string {
		mu.Lock()
		defer mu.Unlock()
		if stage == smtptest.Rcpt {
			attempts++
			return "451 try later"
		}
		return ""
	})
	id := a.emailTicket(t, "<m1@x>", "a@example.com")
	reply := a.reply(t, id, "Chào")
	// A closed ticket must stay closed when its reply fails.
	a.do(t, "PATCH", fmt.Sprintf("/api/tickets/%d", id), map[string]string{"status": "closed"}, 200, nil)
	a.startSender(t, server.Addr, fastTiming)

	failed := a.waitDelivery(t, id, reply.ID, conversation.DeliveryFailed)
	mu.Lock()
	defer mu.Unlock()
	if failed.Error != conversation.ErrorUnreachable || attempts != 5 || a.ticket(t, id).Status != ticket.StatusClosed {
		t.Fatalf("%+v attempts=%d status=%s", failed, attempts, a.ticket(t, id).Status)
	}
}

// A sender that takes a message and dies leaves it to be taken again after the lease.
func TestCrashedSenderIsPickedUp(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	server := smtptest.New(t)
	id := a.emailTicket(t, "<m1@x>", "a@example.com")
	reply := a.reply(t, id, "Chào")

	ctx := context.Background()
	repo := conversation.NewRepo(a.mongo)
	const lease = time.Second
	claimedAt := time.Now()
	claimed, err := repo.ClaimPending(ctx, claimedAt, lease)
	must(t, err)
	if claimed.ID != reply.ID || claimed.Delivery.Attempts != 1 {
		t.Fatalf("claimed %+v", claimed)
	}

	timing := fastTiming
	timing.Lease = lease
	a.startSender(t, server.Addr, timing)
	time.Sleep(lease / 2)
	if n := len(server.Mails()); n != 0 {
		t.Fatalf("sent %d during the lease", n)
	}
	a.waitDelivery(t, id, reply.ID, conversation.DeliverySent)
	if took := time.Since(claimedAt); took < lease-100*time.Millisecond {
		t.Fatalf("picked up after only %v", took)
	}

	// The dead sender waking up must not overwrite the newer result.
	must(t, repo.MarkFailed(ctx, claimed.ID, claimed.Delivery.Attempts, conversation.ErrorUnreachable))
	if got := a.delivery(t, id, reply.ID); got.Status != conversation.DeliverySent {
		t.Fatalf("overwritten: %+v", got)
	}
}

func TestTwoSendersSendEachMessageOnce(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	server := smtptest.New(t)
	const total = 50
	id := a.emailTicket(t, "<m1@x>", "a@example.com")
	want := map[string]bool{}
	for i := range total {
		want["<msg-"+a.reply(t, id, fmt.Sprint("trả lời ", i)).ID+"@example.com>"] = true
	}

	a.startSender(t, server.Addr, fastTiming)
	a.startSender(t, server.Addr, fastTiming)
	eventually(t, func() bool {
		for _, m := range a.messages(t, id) {
			if m.Delivery != nil && m.Delivery.Status != conversation.DeliverySent {
				return false
			}
		}
		return true
	})

	mails := server.Mails()
	if len(mails) != total {
		t.Fatalf("sent %d emails, want %d", len(mails), total)
	}
	for _, m := range mails {
		sent, err := mail.ReadMessage(strings.NewReader(m.Text()))
		must(t, err)
		messageID := sent.Header.Get("Message-Id")
		if !want[messageID] {
			t.Fatalf("unknown or repeated %q", messageID)
		}
		delete(want, messageID)
	}
}
