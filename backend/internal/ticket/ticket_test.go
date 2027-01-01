package ticket

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCursorRoundTrip(t *testing.T) {
	want := Cursor{LastMessageAt: time.Date(2027, 1, 1, 10, 20, 30, 123456000, time.UTC), ID: 42}
	got, err := DecodeCursor(want.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if !got.LastMessageAt.Equal(want.LastMessageAt) || got.ID != want.ID {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestDecodeCursorInvalid(t *testing.T) {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, s := range []string{"!!!", enc("abc"), enc("yesterday|1"), enc("2027-01-01T00:00:00Z|x"), enc("2027-01-01T00:00:00Z|0")} {
		if _, err := DecodeCursor(s); err == nil {
			t.Errorf("DecodeCursor(%q): want error", s)
		}
	}
}

// fakeStore returns n tickets, no more than the requested limit.
type fakeStore struct {
	Store
	n int
}

func (f fakeStore) List(_ context.Context, _ Filter, _ *Cursor, limit int) ([]Ticket, error) {
	var out []Ticket
	for i := range min(f.n, limit) {
		out = append(out, Ticket{ID: int64(i + 1)})
	}
	return out, nil
}

func TestListPaging(t *testing.T) {
	tests := []struct {
		rows, wantLen int
		wantNext      bool
	}{{0, 0, false}, {2, 2, false}, {3, 2, true}}
	for _, tt := range tests {
		page, next, err := NewService(fakeStore{n: tt.rows}, noopNotifier{}).List(context.Background(), Filter{}, nil, 2)
		if err != nil {
			t.Fatal(err)
		}
		if page == nil || len(page) != tt.wantLen || (next != nil) != tt.wantNext {
			t.Errorf("rows=%d: page=%v next=%v", tt.rows, page, next)
		}
	}
}

func TestEscapeLike(t *testing.T) {
	tests := map[string]string{
		"đăng":   "đăng",
		"100%":   `100\%`,
		"a_b":    `a\_b`,
		`C:\tmp`: `C:\\tmp`,
		`\%_`:    `\\\%\_`,
	}
	for in, want := range tests {
		if got := escapeLike(in); got != want {
			t.Errorf("escapeLike(%q) = %q, want %q", in, got, want)
		}
	}
}

// filterStore records the filter that the handler passes down.
type filterStore struct {
	Store
	got *Filter
}

func (f filterStore) List(_ context.Context, filter Filter, _ *Cursor, _ int) ([]Ticket, error) {
	*f.got = filter
	return nil, nil
}

func TestListFilterParams(t *testing.T) {
	long := strings.Repeat("ă", maxQueryRunes)
	tests := []struct {
		query    string
		want     Filter
		badField string
	}{
		{query: "", want: Filter{}},
		{query: "q=+++&customerEmail=+", want: Filter{}},
		{query: "status=open&q=+Đăng+&customerEmail=+A@Example.COM+",
			want: Filter{Status: StatusOpen, Query: "Đăng", CustomerEmail: "a@example.com"}},
		{query: "q=+" + long + "+", want: Filter{Query: long}},
		{query: "q=" + long + "a", badField: "q"},
		{query: "topic=&urgent=", want: Filter{}},
		{query: "topic=custom_order&urgent=true", want: Filter{Topic: TopicCustomOrder, Urgent: new(true)}},
		{query: "topic=none&urgent=false", want: Filter{Topic: TopicNone, Urgent: new(false)}},
		{query: "topic=refunds", badField: "topic"},
		{query: "urgent=1", badField: "urgent"},
		{query: "q=a%00b", badField: "q"},
		{query: "q=%ff", badField: "q"},
		{query: "customerEmail=%00", badField: "customerEmail"},
		{query: "customerEmail=a%ff@example.com", badField: "customerEmail"},
	}
	for _, tt := range tests {
		var got Filter
		w := httptest.NewRecorder()
		NewHandler(NewService(filterStore{got: &got}, noopNotifier{})).List(w, httptest.NewRequest("GET", "/api/tickets?"+tt.query, nil))
		if tt.badField != "" {
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"fields":{"`+tt.badField+`":`) {
				t.Errorf("%q: got %d %s", tt.query, w.Code, w.Body)
			}
		} else if w.Code != http.StatusOK || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: got %d %+v, want %+v", tt.query, w.Code, got, tt.want)
		}
	}
}

func TestHandlerValidation(t *testing.T) {
	h := NewHandler(NewService(fakeStore{}, noopNotifier{}))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/tickets", h.List)
	mux.HandleFunc("PATCH /api/tickets/{id}", h.Update)

	tests := []struct {
		method, target, body string
		status               int
	}{
		{"GET", "/api/tickets", "", 200},
		{"GET", "/api/tickets?status=done", "", 400},
		{"GET", "/api/tickets?limit=0", "", 400},
		{"GET", "/api/tickets?limit=101", "", 400},
		{"GET", "/api/tickets?cursor=xxx", "", 400},
		{"PATCH", "/api/tickets/abc", `{"status":"open"}`, 404},
		{"PATCH", "/api/tickets/1", `{"status":"pending"}`, 400},
	}
	for _, tt := range tests {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body)))
		if w.Code != tt.status {
			t.Errorf("%s %s: got %d %s, want %d", tt.method, tt.target, w.Code, w.Body, tt.status)
		}
	}
}

type noopNotifier struct{}

func (noopNotifier) TicketChanged(context.Context, int64) {}

// labelStore records what an update passes down.
type labelStore struct {
	Store
	calls  int
	topic  *Topic
	urgent *bool
}

func (s *labelStore) SetLabels(_ context.Context, id int64, topic *Topic, urgent *bool) (Ticket, error) {
	s.calls, s.topic, s.urgent = s.calls+1, topic, urgent
	return Ticket{ID: id}, nil
}

func TestUpdateLabels(t *testing.T) {
	tests := []struct {
		body   string
		status int
		topic  *Topic
		urgent *bool
	}{
		{body: `{"topic":"returns"}`, status: 200, topic: new(TopicReturns)},
		{body: `{"urgent":false}`, status: 200, urgent: new(false)},
		{body: `{"topic":"other","urgent":true}`, status: 200, topic: new(TopicOther), urgent: new(true)},
		{body: `{}`, status: 400},
		{body: `{"topic":null}`, status: 400},
		{body: `{"urgent":null}`, status: 400},
		{body: `{"topic":null,"urgent":true}`, status: 400},
		{body: `{"topic":"none"}`, status: 400},
		{body: `{"topic":""}`, status: 400},
		{body: `{"urgent":"true"}`, status: 400},
		{body: `{"status":"closed"}`, status: 400},
	}
	for _, tt := range tests {
		store := &labelStore{}
		mux := http.NewServeMux()
		mux.HandleFunc("PATCH /api/tickets/{id}/labels", NewHandler(NewService(store, noopNotifier{})).UpdateLabels)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("PATCH", "/api/tickets/1/labels", strings.NewReader(tt.body)))
		wantCalls := 0
		if tt.status == 200 {
			wantCalls = 1
		}
		if w.Code != tt.status || store.calls != wantCalls ||
			!reflect.DeepEqual(store.topic, tt.topic) || !reflect.DeepEqual(store.urgent, tt.urgent) {
			t.Errorf("%s: got %d %s, %d calls %v %v", tt.body, w.Code, w.Body, store.calls, store.topic, store.urgent)
		}
	}
}
