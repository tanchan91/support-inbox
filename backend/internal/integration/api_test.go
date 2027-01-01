//go:build integration

// Package integration chạy API thật trên PostgreSQL và MongoDB thật.
//
//	TEST_DATABASE_URL=... TEST_MONGO_URI=... go test -tags integration ./internal/integration
package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/server"
	"support-inbox/backend/internal/ticket"
)

const (
	inboundToken  = "test-inbound-token"
	agentEmail    = "agent@example.com"
	agentPassword = "test-password"
)

type app struct {
	url    string
	client *http.Client
	pool   *pgxpool.Pool
}

// newApp dựng server trên một schema PostgreSQL và một database Mongo riêng,
// và chỉ xoá đúng hai thứ đó khi xong.
func newApp(t *testing.T, now func() time.Time) *app {
	t.Helper()
	databaseURL, mongoURI := os.Getenv("TEST_DATABASE_URL"), os.Getenv("TEST_MONGO_URI")
	if databaseURL == "" || mongoURI == "" {
		t.Fatal("TEST_DATABASE_URL and TEST_MONGO_URI must be set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := "it_" + strings.ToLower(rand.Text()[:12])

	admin, err := database.ConnectPostgres(ctx, databaseURL)
	must(t, err)
	t.Cleanup(admin.Close)
	schema := pgx.Identifier{name}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	must(t, err)
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(databaseURL)
	must(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	t.Cleanup(pool.Close) // cleanup chạy ngược: pool đóng trước khi xoá schema
	must(t, database.Migrate(ctx, pool))

	mongoClient, err := database.ConnectMongo(ctx, mongoURI)
	must(t, err)
	mongoDB := mongoClient.Database(name)
	t.Cleanup(func() {
		if err := mongoDB.Drop(context.Background()); err != nil {
			t.Errorf("drop mongo database: %v", err)
		}
		_ = mongoClient.Disconnect(context.Background())
	})
	must(t, conversation.NewRepo(mongoDB).EnsureIndexes(ctx))
	must(t, auth.Seed(ctx, auth.NewRepo(pool), agentEmail, agentPassword, "Agent"))

	handler, err := server.New(server.Deps{
		Postgres:     pool,
		Mongo:        mongoDB,
		JWTSecret:    strings.Repeat("k", 32),
		InboundToken: inboundToken,
		Logger:       slog.New(slog.NewJSONHandler(io.Discard, nil)),
		Now:          now,
	})
	must(t, err)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	jar, err := cookiejar.New(nil)
	must(t, err)
	return &app{url: srv.URL, client: &http.Client{Jar: jar, Timeout: 20 * time.Second}, pool: pool}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// request gọi API và giải mã response vào out (nếu khác nil).
// Không gọi t.Fatal để dùng được trong goroutine.
func (a *app) request(method, path string, body, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.url+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Inbound-Token", inboundToken)
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// do gọi API và yêu cầu đúng status mong đợi.
func (a *app) do(t *testing.T, method, path string, body any, wantStatus int, out any) {
	t.Helper()
	var raw json.RawMessage
	var target any
	if wantStatus != http.StatusNoContent {
		target = &raw
	}
	status, err := a.request(method, path, body, target)
	must(t, err)
	if status != wantStatus {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, status, wantStatus, raw)
	}
	if out != nil {
		must(t, json.Unmarshal(raw, out))
	}
}

func (a *app) login(t *testing.T) {
	t.Helper()
	a.do(t, "POST", "/api/auth/login", map[string]string{"email": agentEmail, "password": agentPassword}, 200, nil)
}

type received struct {
	TicketID  int64  `json:"ticketId"`
	MessageID string `json:"messageId"`
	Duplicate bool   `json:"duplicate"`
}

type ticketPage struct {
	Tickets    []ticket.Ticket `json:"tickets"`
	NextCursor *string         `json:"nextCursor"`
}

type messageList struct {
	Messages []conversation.Message `json:"messages"`
}

type errorBody struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func inboundBody(externalID, email string) map[string]string {
	return map[string]string{
		"externalId": externalID, "channel": "web", "customerEmail": email,
		"customerName": "Khách", "subject": "Hỏi " + externalID, "body": "Nội dung " + externalID,
	}
}

func (a *app) ticket(t *testing.T, id int64) ticket.Ticket {
	t.Helper()
	var out struct {
		Ticket ticket.Ticket `json:"ticket"`
	}
	a.do(t, "GET", fmt.Sprintf("/api/tickets/%d", id), nil, 200, &out)
	return out.Ticket
}

func (a *app) messages(t *testing.T, id int64) []conversation.Message {
	t.Helper()
	var out messageList
	a.do(t, "GET", fmt.Sprintf("/api/tickets/%d/messages", id), nil, 200, &out)
	return out.Messages
}

func TestTicketLifecycle(t *testing.T) {
	a := newApp(t, time.Now)
	a.do(t, "GET", "/readyz", nil, 200, nil)
	a.do(t, "GET", "/api/tickets", nil, 401, nil)
	a.login(t)
	a.do(t, "GET", "/api/auth/me", nil, 200, nil)

	var empty ticketPage
	a.do(t, "GET", "/api/tickets", nil, 200, &empty)
	if empty.Tickets == nil || len(empty.Tickets) != 0 || empty.NextCursor != nil {
		t.Fatalf("empty list: %+v", empty)
	}

	var first received
	a.do(t, "POST", "/api/inbound/messages", inboundBody("m1", "a@example.com"), 201, &first)
	var again received
	a.do(t, "POST", "/api/inbound/messages", inboundBody("m1", "a@example.com"), 200, &again)
	if !again.Duplicate || again.MessageID != first.MessageID || again.TicketID != first.TicketID {
		t.Fatalf("duplicate: %+v vs %+v", again, first)
	}

	var page ticketPage
	a.do(t, "GET", "/api/tickets?status=open", nil, 200, &page)
	if len(page.Tickets) != 1 || page.Tickets[0].ID != first.TicketID {
		t.Fatalf("list: %+v", page)
	}
	if msgs := a.messages(t, first.TicketID); len(msgs) != 1 || msgs[0].Direction != conversation.Inbound {
		t.Fatalf("messages: %+v", msgs)
	}

	path := fmt.Sprintf("/api/tickets/%d", first.TicketID)
	reply := map[string]string{"clientMessageId": "11111111-2222-3333-4444-555555555555", "body": "Chào bạn"}
	var sent, resent struct {
		Message conversation.Message `json:"message"`
	}
	a.do(t, "POST", path+"/messages", reply, 201, &sent)
	a.do(t, "POST", path+"/messages", reply, 200, &resent)
	if resent.Message != sent.Message {
		t.Fatalf("resent: %+v vs %+v", resent.Message, sent.Message)
	}
	if got := a.ticket(t, first.TicketID); got.Status != ticket.StatusPending || got.LastMessagePreview != "Chào bạn" {
		t.Fatalf("after reply: %+v", got)
	}

	var second received
	a.do(t, "POST", "/api/inbound/messages", inboundBody("m2", "a@example.com"), 201, &second)
	got := a.ticket(t, first.TicketID)
	if second.TicketID != first.TicketID || got.Status != ticket.StatusOpen || got.Subject != "Hỏi m1" {
		t.Fatalf("customer reply: %+v %+v", second, got)
	}
	// Lần gửi lại đến muộn không được đè lên tin mới hơn của khách.
	a.do(t, "POST", path+"/messages", reply, 200, nil)
	if got := a.ticket(t, first.TicketID); got.Status != ticket.StatusOpen || got.LastMessagePreview != "Nội dung m2" {
		t.Fatalf("after late retry: %+v", got)
	}
	if msgs := a.messages(t, first.TicketID); len(msgs) != 3 || msgs[0].ID != first.MessageID || msgs[2].ID != second.MessageID {
		t.Fatalf("message order: %+v", msgs)
	}

	a.do(t, "PATCH", path, map[string]string{"status": "closed"}, 200, nil)
	var apiErr errorBody
	a.do(t, "POST", path+"/messages",
		map[string]string{"clientMessageId": "99999999-2222-3333-4444-555555555555", "body": "muộn"}, 409, &apiErr)
	if apiErr.Error.Code != "ticket_closed" {
		t.Fatalf("code: %q", apiErr.Error.Code)
	}

	var third received
	a.do(t, "POST", "/api/inbound/messages", inboundBody("m3", "a@example.com"), 201, &third)
	if third.TicketID == first.TicketID {
		t.Fatal("inbound after close must create a new ticket")
	}
	a.do(t, "PATCH", path, map[string]string{"status": "open"}, 409, &apiErr)
	if apiErr.Error.Code != "open_ticket_exists" {
		t.Fatalf("code: %q", apiErr.Error.Code)
	}

	a.do(t, "GET", "/api/tickets/999999", nil, 404, nil)
	a.do(t, "POST", "/api/auth/logout", nil, 204, nil)
	a.do(t, "GET", "/api/auth/me", nil, 401, nil)
}

// concurrently gửi n request inbound cùng lúc và trả về kết quả.
func (a *app) concurrently(t *testing.T, n int, externalID func(int) string) (results []received, created int) {
	t.Helper()
	results = make([]received, n)
	statuses := make([]int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			status, err := a.request("POST", "/api/inbound/messages", inboundBody(externalID(i), "c@example.com"), &results[i])
			if err != nil {
				t.Errorf("request %d: %v", i, err)
			}
			statuses[i] = status
		})
	}
	close(start)
	wg.Wait()
	for i, s := range statuses {
		switch s {
		case 201:
			created++
		case 200:
		default:
			t.Errorf("request %d: status %d", i, s)
		}
	}
	return results, created
}

func TestConcurrentInboundSameCustomer(t *testing.T) {
	a := newApp(t, time.Now)
	a.login(t)
	results, created := a.concurrently(t, 20, func(i int) string { return fmt.Sprintf("m%d", i) })
	if created != 20 {
		t.Fatalf("created %d", created)
	}
	for _, r := range results {
		if r.TicketID != results[0].TicketID {
			t.Fatalf("more than one ticket: %+v", results)
		}
	}
	if n := len(a.messages(t, results[0].TicketID)); n != 20 {
		t.Fatalf("messages: %d", n)
	}
}

func TestConcurrentSameExternalID(t *testing.T) {
	a := newApp(t, time.Now)
	a.login(t)
	results, created := a.concurrently(t, 20, func(int) string { return "same" })
	if created != 1 {
		t.Fatalf("created %d, want 1", created)
	}
	for _, r := range results {
		if r.MessageID != results[0].MessageID || r.TicketID != results[0].TicketID {
			t.Fatalf("different results: %+v", results)
		}
	}
	if n := len(a.messages(t, results[0].TicketID)); n != 1 {
		t.Fatalf("messages: %d", n)
	}
}

func TestPaginationWithEqualTimestamps(t *testing.T) {
	// Năm ticket trùng hệt lastMessageAt, chỉ id phân biệt.
	fixed := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	a := newApp(t, time.Now)
	a.login(t)
	want := map[int64]bool{}
	// Chèn thẳng vào schema của test để có cả dòng trùng giờ lẫn dòng lệch nhau 1 micro giây.
	for i, offset := range []time.Duration{0, 0, 0, 0, 0, time.Microsecond, 2 * time.Microsecond} {
		var id int64
		err := a.pool.QueryRow(context.Background(), `
			INSERT INTO tickets (channel, customer_email, customer_name, subject, last_message_at)
			VALUES ('web', $1, 'P', 'P', $2) RETURNING id`,
			fmt.Sprintf("p%d@example.com", i), fixed.Add(offset)).Scan(&id)
		must(t, err)
		want[id] = true
	}

	seen := map[int64]bool{}
	path := "/api/tickets?limit=2"
	for range len(want) + 1 {
		var page ticketPage
		a.do(t, "GET", path, nil, 200, &page)
		for _, tk := range page.Tickets {
			if seen[tk.ID] {
				t.Fatalf("ticket %d returned twice", tk.ID)
			}
			seen[tk.ID] = true
		}
		if page.NextCursor == nil {
			break
		}
		path = "/api/tickets?limit=2&cursor=" + *page.NextCursor
	}
	if len(seen) != len(want) {
		t.Fatalf("saw %d tickets, want %d", len(seen), len(want))
	}
}
