//go:build integration

package integration

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/ticket"
)

func TestTicketLifecycle(t *testing.T) {
	a := newApp(t, options{})
	a.do(t, "GET", "/readyz", nil, 200, nil)
	a.do(t, "GET", "/api/tickets", nil, 401, nil)
	a.login(t)
	a.do(t, "GET", "/api/auth/me", nil, 200, nil)

	var empty ticketPage
	a.do(t, "GET", "/api/tickets", nil, 200, &empty)
	if empty.Tickets == nil || len(empty.Tickets) != 0 || empty.NextCursor != nil {
		t.Fatalf("empty list: %+v", empty)
	}

	first := a.receive(t, "m1", "a@example.com")
	again := a.receive(t, "m1", "a@example.com")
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
	// DeepEqual because Delivery is a pointer.
	if !reflect.DeepEqual(resent.Message, sent.Message) {
		t.Fatalf("resent: %+v vs %+v", resent.Message, sent.Message)
	}
	if got := a.ticket(t, first.TicketID); got.Status != ticket.StatusPending || got.LastMessagePreview != "Chào bạn" {
		t.Fatalf("after reply: %+v", got)
	}

	second := a.receive(t, "m2", "a@example.com")
	got := a.ticket(t, first.TicketID)
	if second.TicketID != first.TicketID || got.Status != ticket.StatusOpen || got.Subject != "Hỏi m1" {
		t.Fatalf("customer reply: %+v %+v", second, got)
	}
	// A late resend must not overwrite a newer message from the customer.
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

	third := a.receive(t, "m3", "a@example.com")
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

// concurrently receives n messages at once, like several workers running in parallel.
func (a *app) concurrently(t *testing.T, n int, externalID func(int) string) (results []inbox.Received, created int) {
	t.Helper()
	results = make([]inbox.Received, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			var err error
			results[i], err = a.inbox.ReceiveInbound(context.Background(), message(externalID(i), "c@example.com"), time.Now())
			if err != nil {
				t.Errorf("receive %d: %v", i, err)
			}
		})
	}
	close(start)
	wg.Wait()
	for _, r := range results {
		if !r.Duplicate {
			created++
		}
	}
	return results, created
}

func TestConcurrentInboundSameCustomer(t *testing.T) {
	a := newApp(t, options{})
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
	a := newApp(t, options{})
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
	// Five tickets with exactly the same lastMessageAt, told apart only by id.
	fixed := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	a := newApp(t, options{})
	a.login(t)
	want := map[int64]bool{}
	// Insert straight into the test's schema to get both rows with identical times and
	// rows 1 microsecond apart.
	for i, offset := range []time.Duration{0, 0, 0, 0, 0, time.Microsecond, 2 * time.Microsecond} {
		var id int64
		err := a.pool.QueryRow(context.Background(), `
			INSERT INTO tickets (channel, customer_email, customer_ref, customer_name, subject, last_message_at)
			VALUES ('web', $1, $1, 'P', 'P', $2) RETURNING id`,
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

// insertTicket inserts a ticket directly so the test can control every column.
func (a *app) insertTicket(t *testing.T, email, name, subject, preview, status string, at time.Time) int64 {
	t.Helper()
	var id int64
	err := a.pool.QueryRow(context.Background(), `
		INSERT INTO tickets (channel, customer_email, customer_ref, customer_name, subject, last_message_preview, status, last_message_at)
		VALUES ('web', $1, $1, $2, $3, $4, $5, $6) RETURNING id`,
		email, name, subject, preview, status, at).Scan(&id)
	must(t, err)
	return id
}

// listIDs walks every page of the list and returns the ids in the order received.
func (a *app) listIDs(t *testing.T, params url.Values) []int64 {
	t.Helper()
	ids := []int64{}
	for range 20 {
		var page ticketPage
		a.do(t, "GET", "/api/tickets?"+params.Encode(), nil, 200, &page)
		for _, tk := range page.Tickets {
			ids = append(ids, tk.ID)
		}
		if page.NextCursor == nil {
			return ids
		}
		params.Set("cursor", *page.NextCursor)
	}
	t.Fatal("pagination does not end")
	return nil
}

func TestSearchAndFilter(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	base := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	at := func(minute int) time.Time { return base.Add(time.Duration(minute) * time.Minute) }

	byName := a.insertTicket(t, "n@example.com", "Đặng Thị Zulu", "s1", "p1", "open", at(1))
	byEmail := a.insertTicket(t, "kilo@example.com", "B", "s2", "p2", "open", at(2))
	bySubject := a.insertTicket(t, "s@example.com", "C", "Không ĐĂNG nhập được", "p3", "pending", at(3))
	byPreview := a.insertTicket(t, "p@example.com", "D", "s4", "tôi muốn đăng ký", "open", at(4))
	percent := a.insertTicket(t, "x@example.com", "E", "Giảm 50% phí", "p5", "closed", at(5))
	underscore := a.insertTicket(t, "y@example.com", "F", "mã a_b", "p6", "open", at(6))
	backslash := a.insertTicket(t, "z@example.com", "G", `C:\temp`, "p7", "open", at(7))
	// Decoy: it would wrongly match if % or _ were treated as wildcards.
	a.insertTicket(t, "w@example.com", "H", "Giảm 500 phí, mã axb", "p8", "closed", at(8))
	// Same customer as byEmail, but closed.
	oldByEmail := a.insertTicket(t, "kilo@example.com", "B", "s9", "p9", "closed", at(0))

	// want is ordered newest first.
	tests := []struct {
		params url.Values
		want   []int64
	}{
		{url.Values{"q": {"ZULU"}}, []int64{byName}},
		{url.Values{"q": {"đặng thị"}}, []int64{byName}},
		{url.Values{"q": {"KILO@"}}, []int64{byEmail, oldByEmail}},
		{url.Values{"q": {"không đăng"}}, []int64{bySubject}},
		{url.Values{"q": {"MUỐN ĐĂNG"}}, []int64{byPreview}},
		{url.Values{"q": {" ĐĂNG "}}, []int64{byPreview, bySubject}},
		{url.Values{"q": {"%"}}, []int64{percent}},
		{url.Values{"q": {"50%"}}, []int64{percent}},
		{url.Values{"q": {"_"}}, []int64{underscore}},
		{url.Values{"q": {"a_b"}}, []int64{underscore}},
		{url.Values{"q": {`\`}}, []int64{backslash}},
		{url.Values{"q": {"không có gì"}}, []int64{}},
		{url.Values{"q": {"đăng"}, "status": {"open"}}, []int64{byPreview}},
		{url.Values{"q": {"đăng"}, "limit": {"1"}}, []int64{byPreview, bySubject}},
		{url.Values{"q": {"example.com"}, "status": {"open"}, "limit": {"2"}},
			[]int64{backslash, underscore, byPreview, byEmail, byName}},
		{url.Values{"customerEmail": {" KILO@Example.com "}}, []int64{byEmail, oldByEmail}},
		{url.Values{"customerEmail": {"kilo@example.com"}, "limit": {"1"}}, []int64{byEmail, oldByEmail}},
		{url.Values{"customerEmail": {"kilo@example.com"}, "status": {"closed"}}, []int64{oldByEmail}},
		{url.Values{"customerEmail": {"kilo@example.com"}, "q": {"s9"}}, []int64{oldByEmail}},
		{url.Values{"customerEmail": {"ilo@example.com"}}, []int64{}},
	}
	for _, tt := range tests {
		query := tt.params.Encode()
		if got := a.listIDs(t, tt.params); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", query, got, tt.want)
		}
	}

	var apiErr errorBody
	for _, query := range []string{"q=%00", "q=%ff", "customerEmail=%00", "customerEmail=%ff"} {
		a.do(t, "GET", "/api/tickets?"+query, nil, 400, &apiErr)
		if apiErr.Error.Code != "invalid_request" {
			t.Errorf("%s: code %q", query, apiErr.Error.Code)
		}
	}
}

func TestTicketCounts(t *testing.T) {
	a := newApp(t, options{})
	a.do(t, "GET", "/api/tickets/counts", nil, 401, nil)
	a.login(t)

	check := func(open, pending, closed int) {
		t.Helper()
		var out struct {
			Counts map[string]int `json:"counts"`
		}
		a.do(t, "GET", "/api/tickets/counts", nil, 200, &out)
		want := map[string]int{"open": open, "pending": pending, "closed": closed}
		if !maps.Equal(out.Counts, want) {
			t.Fatalf("counts: got %v, want %v", out.Counts, want)
		}
	}
	check(0, 0, 0)
	a.insertTicket(t, "a@example.com", "A", "s", "p", "open", time.Now())
	a.insertTicket(t, "b@example.com", "B", "s", "p", "open", time.Now())
	a.insertTicket(t, "c@example.com", "C", "s", "p", "closed", time.Now())
	check(2, 0, 1)
}
