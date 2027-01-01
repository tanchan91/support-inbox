//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type event struct {
	Type     string `json:"type"`
	TicketID int64  `json:"ticketId"`
}

// dial opens a WebSocket with a's cookie. An empty origin means no Origin header is sent.
func (a *app) dial(origin string) (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	return websocket.Dial(ctx, a.url+"/api/ws", &websocket.DialOptions{HTTPClient: a.client, HTTPHeader: header})
}

func (a *app) connect(t *testing.T) *websocket.Conn {
	t.Helper()
	conn, _, err := a.dial(a.url) // same host, like a browser
	must(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() })
	if e := read(t, conn); e.Type != "ready" {
		t.Fatalf("first event: %+v", e)
	}
	return conn
}

func read(t *testing.T, conn *websocket.Conn) event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	must(t, err)
	var e event
	must(t, json.Unmarshal(data, &e))
	return e
}

// readType skips other events, such as the resync from the first Redis subscription.
func readType(t *testing.T, conn *websocket.Conn, kind string) event {
	t.Helper()
	for {
		if e := read(t, conn); e.Type == kind {
			return e
		}
	}
}

// closeStatus reads until the server closes the connection.
func closeStatus(t *testing.T, conn *websocket.Conn) websocket.StatusCode {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			return websocket.CloseStatus(err)
		}
	}
}

func TestPipelineToWebSocket(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	q.startWorker(t)
	conn := a.connect(t)

	if status := q.send(t, message("m1", "a@example.com")); status != 202 {
		t.Fatalf("status %d", status)
	}
	e := readType(t, conn, "ticket.changed")
	// Once the event arrives, the data can be read right away.
	if got := a.ticket(t, e.TicketID); got.Subject != "Hỏi m1" {
		t.Fatalf("ticket: %+v", got)
	}
	if msgs := a.messages(t, e.TicketID); len(msgs) != 1 || msgs[0].Body != "Nội dung m1" {
		t.Fatalf("messages: %+v", msgs)
	}

	// Agent actions are notified too.
	path := fmt.Sprintf("/api/tickets/%d", e.TicketID)
	a.do(t, "POST", path+"/messages", map[string]string{"clientMessageId": "11111111-2222-3333-4444-555555555555", "body": "Chào"}, 201, nil)
	if got := readType(t, conn, "ticket.changed"); got.TicketID != e.TicketID {
		t.Fatalf("after reply: %+v", got)
	}
	a.do(t, "PATCH", path, map[string]string{"status": "closed"}, 200, nil)
	if got := readType(t, conn, "ticket.changed"); got.TicketID != e.TicketID {
		t.Fatalf("after patch: %+v", got)
	}
}

func TestWebSocketRejects(t *testing.T) {
	a := newApp(t, options{})
	rejected := func(origin string, status int) {
		t.Helper()
		conn, resp, err := a.dial(origin)
		if err == nil {
			_ = conn.CloseNow()
			t.Fatalf("origin %q: connected", origin)
		}
		if resp == nil || resp.StatusCode != status {
			t.Fatalf("origin %q: %v", origin, err)
		}
	}
	rejected(a.url, 401)
	a.login(t)
	rejected("https://evil.example.com", 403)
	// The same machine on a different port is also a different origin.
	rejected("http://127.0.0.1:1", 403)
}

// The socket must outlive both the server's WriteTimeout and the 5 second request
// deadline. WriteTimeout also covers the login, whose bcrypt check can take over a
// second with -race on a slow CI machine, so it must not be shorter than the deadline.
func TestWebSocketOutlivesRequestTimeouts(t *testing.T) {
	a := newApp(t, options{writeTimeout: 5 * time.Second})
	a.login(t)
	conn := a.connect(t)

	events := make(chan event, 1)
	go func() { events <- readType(t, conn, "ticket.changed") }()
	time.Sleep(5500 * time.Millisecond)
	r := a.receive(t, "m1", "a@example.com")
	if e := <-events; e.TicketID != r.TicketID {
		t.Fatalf("event: %+v", e)
	}
}

func TestWebSocketClosesWhenSessionExpires(t *testing.T) {
	// Set the server clock back so a newly issued session has only two seconds left.
	a := newApp(t, options{now: func() time.Time { return time.Now().Add(-12*time.Hour + 2*time.Second) }})
	a.login(t)
	if got := closeStatus(t, a.connect(t)); got != websocket.StatusPolicyViolation {
		t.Fatalf("close status %v", got)
	}
}

func TestWebSocketClosedOnShutdown(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	conn := a.connect(t)
	status := make(chan websocket.StatusCode, 1)
	go func() { status <- closeStatus(t, conn) }()
	a.hub.Close()
	if got := <-status; got != websocket.StatusGoingAway {
		t.Fatalf("close status %v", got)
	}
}

func TestResyncAfterRedisReconnect(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	conn := a.connect(t)
	// Write a ticket to know that any resync from the first subscription has passed.
	a.receive(t, "m1", "a@example.com")
	readType(t, conn, "ticket.changed")

	// Cut only this test's subscriber connection.
	list, err := a.rdb.ClientList(context.Background()).Result()
	must(t, err)
	killed := 0
	for line := range strings.Lines(list) {
		if !strings.Contains(line, "name="+a.name+" ") || !strings.Contains(line, " sub=1 ") {
			continue
		}
		var id string
		_, err := fmt.Sscanf(line, "id=%s", &id)
		must(t, err)
		must(t, a.rdb.ClientKillByFilter(context.Background(), "ID", id).Err())
		killed++
	}
	if killed != 1 {
		t.Fatalf("killed %d subscribers: %s", killed, list)
	}

	readType(t, conn, "resync")
	r := a.receive(t, "m2", "a@example.com")
	if e := readType(t, conn, "ticket.changed"); e.TicketID != r.TicketID {
		t.Fatalf("event after reconnect: %+v", e)
	}
}

func TestLoginRateLimit(t *testing.T) {
	a := newApp(t, options{trustProxy: true})
	login := func(ip, email, password string) *http.Response {
		t.Helper()
		body := fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)
		req, err := http.NewRequest("POST", a.url+"/api/auth/login", strings.NewReader(body))
		must(t, err)
		req.Header.Set("X-Real-IP", ip)
		resp, err := http.DefaultClient.Do(req)
		must(t, err)
		_ = resp.Body.Close()
		return resp
	}
	expect := func(resp *http.Response, want int) {
		t.Helper()
		if resp.StatusCode != want {
			t.Fatalf("status %d, want %d", resp.StatusCode, want)
		}
	}

	for range 5 {
		expect(login("203.0.113.1", agentEmail, "wrong"), 401)
	}
	blocked := login("203.0.113.1", strings.ToUpper(agentEmail), agentPassword)
	expect(blocked, 429)
	// A few seconds of the 15 minute window have passed, depending on machine speed.
	if seconds, err := strconv.Atoi(blocked.Header.Get("Retry-After")); err != nil || seconds < 840 || seconds > 900 {
		t.Fatalf("Retry-After %q", blocked.Header.Get("Retry-After"))
	}
	expect(login("203.0.113.1", "other@example.com", "wrong"), 401)
	expect(login("203.0.113.2", agentEmail, agentPassword), 200)

	// A successful login clears the counter.
	for range 2 {
		for range 4 {
			expect(login("203.0.113.3", agentEmail, "wrong"), 401)
		}
		expect(login("203.0.113.3", agentEmail, agentPassword), 200)
	}

	keys, err := a.rdb.Keys(context.Background(), a.name+":login:*").Result()
	must(t, err)
	if len(keys) == 0 {
		t.Fatal("no counter keys")
	}
	for _, key := range keys {
		if ttl := a.rdb.PTTL(context.Background(), key).Val(); ttl <= 0 || ttl > 15*time.Minute {
			t.Errorf("%s: ttl %v", key, ttl)
		}
	}
}
