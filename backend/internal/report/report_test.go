package report

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"support-inbox/backend/internal/conversation"
)

type fakeStore struct {
	query conversation.FirstResponseQuery
	found conversation.FirstResponse
}

func (f *fakeStore) FirstResponse(_ context.Context, q conversation.FirstResponseQuery) (conversation.FirstResponse, error) {
	f.query = q
	return f.found, nil
}

func get(t *testing.T, store *fakeStore, now time.Time, query string) (int, firstResponse) {
	t.Helper()
	w := httptest.NewRecorder()
	NewHandler(store, func() time.Time { return now }).
		FirstResponse(w, httptest.NewRequest("GET", "/api/reports/first-response"+query, nil))
	var out struct {
		Report firstResponse `json:"report"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return w.Code, out.Report
}

func TestPeriodFollowsVietnameseDays(t *testing.T) {
	store := &fakeStore{found: conversation.FirstResponse{
		Days: map[string]conversation.FirstResponseStats{"2027-01-01": {Tickets: 2}},
		Channels: map[string]conversation.FirstResponseStats{
			"zalo": {Tickets: 1}, "web": {Tickets: 5}, "email": {Tickets: 1},
		},
	}}
	// 18:30 UTC on December 31 is already January 1 in Vietnam.
	now := time.Date(2026, 12, 31, 18, 30, 0, 0, time.UTC)
	status, got := get(t, store, now, "?days=3&channel=web")
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	wantFrom, wantTo := time.Date(2026, 12, 29, 17, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 17, 0, 0, 0, time.UTC)
	if q := store.query; !q.From.Equal(wantFrom) || !q.To.Equal(wantTo) || q.Channel != "web" {
		t.Fatalf("query: %+v", q)
	}
	if len(got.Days) != 3 || got.Days[0].Date != "2026-12-30" || got.Days[0].Tickets != 0 ||
		got.Days[2].Date != "2027-01-01" || got.Days[2].Tickets != 2 {
		t.Fatalf("days: %+v", got.Days)
	}
	if c := got.Channels; len(c) != 3 || c[0].Channel != "web" || c[1].Channel != "email" || c[2].Channel != "zalo" {
		t.Fatalf("channels: %+v", c)
	}
}

func TestParameters(t *testing.T) {
	for query, want := range map[string]int{
		"": 200, "?days=90": 200, "?days=0": 400, "?days=91": 400, "?days=x": 400,
		"?channel=Web": 400, "?channel=$ne": 400, "?channel=%00": 400,
	} {
		store := &fakeStore{}
		status, got := get(t, store, time.Now(), query)
		if status != want {
			t.Errorf("%q: status %d, want %d", query, status, want)
		}
		if query == "" && (len(got.Days) != 30 || got.Channels == nil) {
			t.Errorf("default: %d days, channels %v", len(got.Days), got.Channels)
		}
	}
}
