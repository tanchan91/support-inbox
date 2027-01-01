//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"support-inbox/backend/internal/chattoken"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/ticket"
)

// customer is one browser with the chat window open.
type customer struct {
	q      *queues
	client *http.Client
}

type chatView struct {
	Customer struct{ Name, Email string } `json:"customer"`
	Messages []struct {
		ID              string `json:"id"`
		ClientMessageID string `json:"clientMessageId"`
		From            string `json:"from"`
		AuthorName      string `json:"authorName"`
		Body            string `json:"body"`
	} `json:"messages"`
	Closed bool `json:"closed"`
}

// request sends to intake or the api and returns the status and body.
func (c *customer) request(t *testing.T, method, url, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	must(t, err)
	resp, err := c.client.Do(req)
	must(t, err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	must(t, err)
	return resp.StatusCode, data
}

func (q *queues) newCustomer(t *testing.T, name, email string) *customer {
	t.Helper()
	// Cookies ignore the port, so the jar serves intake and api like one nginx host.
	jar, err := cookiejar.New(nil)
	must(t, err)
	c := &customer{q: q, client: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
	body := fmt.Sprintf(`{"name":%q,"email":%q}`, name, email)
	if status, data := c.request(t, "POST", q.intake+"/api/inbound/chat/session", body); status != 201 {
		t.Fatalf("session: %d %s", status, data)
	}
	return c
}

func (c *customer) send(t *testing.T, clientMessageID, text string) {
	t.Helper()
	body := fmt.Sprintf(`{"clientMessageId":%q,"body":%q}`, clientMessageID, text)
	if status, data := c.request(t, "POST", c.q.intake+"/api/inbound/chat/messages", body); status != 202 {
		t.Fatalf("send: %d %s", status, data)
	}
}

func (c *customer) view(t *testing.T) (chatView, string) {
	t.Helper()
	status, data := c.request(t, "GET", c.q.app.url+"/api/chat/messages", "")
	if status != 200 {
		t.Fatalf("read: %d %s", status, data)
	}
	var v chatView
	must(t, json.Unmarshal(data, &v))
	return v, string(data)
}

func (c *customer) waitView(t *testing.T, messages int) chatView {
	t.Helper()
	var v chatView
	eventually(t, func() bool {
		v, _ = c.view(t)
		return len(v.Messages) == messages
	})
	return v
}

func (c *customer) dial() (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url := c.q.app.url
	return websocket.Dial(ctx, url+"/api/chat/ws", &websocket.DialOptions{
		HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {url}},
	})
}

func (c *customer) connect(t *testing.T) *websocket.Conn {
	t.Helper()
	conn, _, err := c.dial()
	must(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() })
	if e := read(t, conn); e.Type != "ready" {
		t.Fatalf("first event: %+v", e)
	}
	return conn
}

func TestChatEndToEnd(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	q.startWorker(t)
	c := q.newCustomer(t, "Lan", "Lan@Example.com")

	if v, raw := c.view(t); v.Customer.Email != "lan@example.com" || len(v.Messages) != 0 || v.Closed || !strings.Contains(raw, `"messages":[]`) {
		t.Fatalf("empty chat: %s", raw)
	}
	conn := c.connect(t)
	clientID := newUUID()
	c.send(t, clientID, "Xin chào\nTôi cần giúp")
	// A changed event must mean the data can be read, and carries no ticket id.
	if e := readType(t, conn, "changed"); e.TicketID != 0 {
		t.Fatalf("event leaks the ticket: %+v", e)
	}
	v := c.waitView(t, 1)
	if m := v.Messages[0]; m.From != "customer" || m.ClientMessageID != clientID || m.Body != "Xin chào\nTôi cần giúp" {
		t.Fatalf("own message: %+v", m)
	}

	tickets := a.tickets(t)
	if len(tickets) != 1 || tickets[0].Channel != "web" || tickets[0].Subject != "Xin chào" {
		t.Fatalf("tickets: %+v", tickets)
	}
	id := tickets[0].ID
	reply := a.reply(t, id, "Chào bạn")
	if reply.Delivery == nil || reply.Delivery.Status != conversation.DeliverySent {
		t.Fatalf("delivery: %+v", reply.Delivery)
	}
	readType(t, conn, "changed")
	v, raw := c.view(t)
	if len(v.Messages) != 2 || v.Messages[1].From != "agent" || v.Messages[1].AuthorName != "Agent" || v.Messages[1].Body != "Chào bạn" {
		t.Fatalf("chat: %s", raw)
	}
	for _, secret := range []string{"ticketId", agentEmail, "delivery", "status", "customerRef"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("chat response contains %q: %s", secret, raw)
		}
	}

	// After the ticket is closed, the next message opens a new one and history stays.
	a.do(t, "PATCH", fmt.Sprintf("/api/tickets/%d", id), map[string]string{"status": "closed"}, 200, nil)
	readType(t, conn, "changed")
	if v, _ := c.view(t); !v.Closed {
		t.Fatal("not reported closed")
	}
	c.send(t, newUUID(), "Còn một việc nữa")
	if v := c.waitView(t, 3); v.Closed {
		t.Fatal("still closed")
	}
	if n := len(a.tickets(t)); n != 2 {
		t.Fatalf("%d tickets", n)
	}
}

// Typing somebody else's email must not show their conversation.
func TestChatSessionsWithSameEmailAreSeparate(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	q.startWorker(t)
	victim := q.newCustomer(t, "Lan", "lan@example.com")
	intruder := q.newCustomer(t, "Lan", "lan@example.com")
	// An email ticket and a generic web ticket of the same person are just as private.
	a.emailTicket(t, "<m1@x>", "lan@example.com")
	a.receive(t, "generic", "lan@example.com")

	// The same client message id from two sessions must not be taken for a duplicate.
	clientID := newUUID()
	victim.send(t, clientID, "bí mật")
	victim.waitView(t, 1)
	if v, raw := intruder.view(t); len(v.Messages) != 0 {
		t.Fatalf("intruder sees: %s", raw)
	}
	spy := intruder.connect(t)
	intruder.send(t, clientID, "tôi là người khác")
	if v := intruder.waitView(t, 1); v.Messages[0].Body != "tôi là người khác" {
		t.Fatalf("intruder: %+v", v)
	}
	if v := victim.waitView(t, 1); v.Messages[0].Body != "bí mật" {
		t.Fatalf("victim: %+v", v)
	}
	if n := len(a.tickets(t)); n != 4 {
		t.Fatalf("%d tickets", n)
	}

	// Only events of its own session reach a socket.
	readType(t, spy, "changed")
	for _, tk := range a.tickets(t) {
		for _, m := range a.messages(t, tk.ID) {
			if m.Body == "bí mật" {
				a.reply(t, tk.ID, "chỉ cho Lan")
			}
		}
	}
	victim.waitView(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, data, err := spy.Read(ctx); err == nil {
		t.Fatalf("intruder got an event: %s", data)
	}
}

func TestChatAndAgentSessionsDoNotMix(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	c := q.newCustomer(t, "Lan", "lan@example.com")

	// The agent's cookie jar has no chat session.
	a.do(t, "GET", "/api/chat/messages", nil, 401, nil)
	if _, resp, err := a.chatDialAsAgent(); err == nil || resp == nil || resp.StatusCode != 401 {
		t.Fatalf("agent on the chat socket: %v %v", resp, err)
	}

	if status, _ := c.request(t, "GET", a.url+"/api/tickets", ""); status != 401 {
		t.Fatalf("customer lists tickets: %d", status)
	}
	// Even renamed to the agent cookie, the chat token is refused.
	var token string
	req, err := http.NewRequest("GET", a.url+"/api/chat/messages", nil)
	must(t, err)
	for _, cookie := range c.client.Jar.Cookies(req.URL) {
		if cookie.Name == chattoken.CookieName {
			token = cookie.Value
		}
	}
	req, err = http.NewRequest("GET", a.url+"/api/tickets", nil)
	must(t, err)
	req.AddCookie(&http.Cookie{Name: "session", Value: token})
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	_ = resp.Body.Close()
	if token == "" || resp.StatusCode != 401 {
		t.Fatalf("chat token as agent session: %d", resp.StatusCode)
	}

	// Ending the session removes the cookie.
	if status, _ := c.request(t, "DELETE", q.intake+"/api/inbound/chat/session", ""); status != 204 {
		t.Fatalf("delete: %d", status)
	}
	if status, _ := c.request(t, "GET", a.url+"/api/chat/messages", ""); status != 401 {
		t.Fatalf("after delete: %d", status)
	}
}

func (a *app) chatDialAsAgent() (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return websocket.Dial(ctx, a.url+"/api/chat/ws", &websocket.DialOptions{HTTPClient: a.client})
}

func TestChatSocketLimits(t *testing.T) {
	a := newApp(t, options{})
	q := newQueues(t, a, "")
	c := q.newCustomer(t, "Lan", "lan@example.com")
	for range 5 {
		c.connect(t)
	}
	sixth, _, err := c.dial()
	must(t, err)
	defer sixth.CloseNow()
	if got := closeStatus(t, sixth); got != websocket.StatusPolicyViolation {
		t.Fatalf("sixth connection: %v", got)
	}
	// Another customer has their own limit.
	q.newCustomer(t, "An", "an@example.com").connect(t)

	// Another site must not be able to open a socket with the customer's cookie.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, a.url+"/api/chat/ws", &websocket.DialOptions{
		HTTPClient: c.client, HTTPHeader: http.Header{"Origin": {"http://evil.test"}},
	})
	if err == nil || resp == nil || resp.StatusCode != 403 {
		t.Fatalf("foreign origin: %v %v", resp, err)
	}
}

func TestGenericWebTicketReplyIsUnsupported(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	id := a.receive(t, "m1", "a@example.com").TicketID
	reply := a.reply(t, id, "Chào")
	if reply.Delivery == nil || reply.Delivery.Status != conversation.DeliveryUnsupported {
		t.Fatalf("%+v", reply.Delivery)
	}
	if got := a.ticket(t, id).Status; got != ticket.StatusPending {
		t.Fatalf("status %s", got)
	}
}

// A message queued before customerRef existed must still be processed.
func TestOldQueueMessage(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	q.publish(t, []byte(`{"version":1,"receivedAt":"2027-01-01T08:00:00Z","message":{"externalId":"old","channel":"web",`+
		`"customerEmail":"a@example.com","customerName":"A","subject":"s","body":"b"}}`))
	q.startWorker(t)
	id := a.waitMessages(t, 1)
	var ref string
	must(t, a.pool.QueryRow(context.Background(), `SELECT customer_ref FROM tickets WHERE id = $1`, id).Scan(&ref))
	if ref != "a@example.com" {
		t.Fatalf("ref %q", ref)
	}
}
