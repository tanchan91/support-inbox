//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/ticket"
)

type reportStats struct {
	Date, Channel             string
	Tickets, Answered         int
	MedianSeconds, P90Seconds *int
}

type firstResponseReport struct {
	Report struct {
		Total          reportStats
		Days, Channels []reportStats
	}
}

func (s reportStats) String() string {
	show := func(v *int) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprint(*v)
	}
	return fmt.Sprintf("%s%s %d/%d %s %s", s.Date, s.Channel, s.Answered, s.Tickets, show(s.MedianSeconds), show(s.P90Seconds))
}

func TestFirstResponseReport(t *testing.T) {
	// 10:00 on January 10 in Vietnam.
	now := time.Date(2027, 1, 10, 3, 0, 0, 0, time.UTC)
	clock := now
	a := newApp(t, options{now: func() time.Time { return clock }})
	path := "/api/reports/first-response"
	a.do(t, "GET", path, nil, 401, nil)
	// The session has to be valid at the fake time, so log in before moving the clock.
	a.login(t)
	ctx := context.Background()

	n := 0
	receive := func(channel, customer string, at time.Time) int64 {
		t.Helper()
		n++
		m := message(fmt.Sprint("r", n), customer+"@example.com")
		m.Channel = channel
		r, err := a.inbox.ReceiveInbound(ctx, m, at)
		must(t, err)
		return r.TicketID
	}
	reply := func(id int64, at time.Time) string {
		t.Helper()
		n++
		clock = at
		defer func() { clock = now }()
		m, _, err := a.inbox.Reply(ctx, id, inbox.Author{ID: 1, Name: "Agent"}, inbox.ReplyInput{
			ClientMessageID: fmt.Sprintf("00000000-0000-4000-8000-%012d", n), Body: "Chào bạn",
		})
		must(t, err)
		return m.ID
	}

	// January 9, 23:30 in Vietnam, answered after midnight: it counts for the day the
	// customer wrote. Later messages and replies change nothing.
	late := time.Date(2027, 1, 9, 16, 30, 0, 0, time.UTC)
	id := receive("web", "a", late)
	receive("web", "a", late.Add(time.Minute))
	reply(id, late.Add(40*time.Minute))
	receive("web", "a", late.Add(50*time.Minute))
	reply(id, late.Add(3*time.Hour))

	// 00:30 the next day, which is still January 9 in UTC.
	early := late.Add(time.Hour)
	reply(receive("web", "b", early), early.Add(10*time.Minute))

	// The first reply was refused by the mail server, so only the second one counts.
	id = receive("email", "c", early)
	failed := reply(id, early.Add(time.Minute))
	oid, err := bson.ObjectIDFromHex(failed)
	must(t, err)
	_, err = a.mongo.Collection("messages").UpdateByID(ctx, oid,
		bson.D{{Key: "$set", Value: bson.D{{Key: "delivery.status", Value: conversation.DeliveryFailed}}}})
	must(t, err)
	reply(id, early.Add(20*time.Minute))

	// Never answered.
	receive("zalo", "d", early)

	// Started before the period, but active inside it.
	old := late.AddDate(0, 0, -5)
	id = receive("web", "e", old)
	receive("web", "e", early)
	reply(id, early.Add(time.Minute))

	check := func(query string, want ...string) {
		t.Helper()
		var out firstResponseReport
		a.do(t, "GET", path+query, nil, 200, &out)
		got := []string{out.Report.Total.String()}
		for _, s := range append(out.Report.Days, out.Report.Channels...) {
			got = append(got, s.String())
		}
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		if string(g) != string(w) {
			t.Errorf("%s:\n got %s\nwant %s", query, g, w)
		}
	}
	check("?days=3",
		" 3/4 1200 2400",
		"2027-01-08 0/0 - -", "2027-01-09 1/1 2400 2400", "2027-01-10 2/3 600 1200",
		"web 2/2 600 2400", "email 1/1 1200 1200", "zalo 0/1 - -")
	check("?days=2&channel=web",
		" 2/2 600 2400",
		"2027-01-09 1/1 2400 2400", "2027-01-10 1/1 600 600",
		"web 2/2 600 2400", "email 1/1 1200 1200", "zalo 0/1 - -")

	// Messages stored before the field existed get it back from PostgreSQL.
	messages := a.mongo.Collection("messages")
	_, err = messages.UpdateMany(ctx, bson.D{{Key: "channel", Value: "web"}},
		bson.D{{Key: "$unset", Value: bson.D{{Key: "ticketCreatedAt", Value: ""}}}})
	must(t, err)
	// A message whose ticket is gone must not stop the others.
	_, err = messages.InsertOne(ctx, bson.D{{Key: "ticketId", Value: int64(999999)}, {Key: "direction", Value: "inbound"}})
	must(t, err)
	backfill := func() int64 {
		t.Helper()
		changed, err := inbox.BackfillTicketCreatedAt(ctx, ticket.NewRepo(a.pool), conversation.NewRepo(a.mongo))
		must(t, err)
		return changed
	}
	if got := backfill(); got != 10 {
		t.Errorf("backfilled %d messages, want 10", got)
	}
	if got := backfill(); got != 0 {
		t.Errorf("second backfill changed %d messages", got)
	}
	check("?days=2&channel=web",
		" 2/2 600 2400",
		"2027-01-09 1/1 2400 2400", "2027-01-10 1/1 600 600",
		"web 2/2 600 2400", "email 1/1 1200 1200", "zalo 0/1 - -")

	// The report must stay answerable from the index alone.
	var plan bson.M
	must(t, a.mongo.RunCommand(ctx, bson.D{
		{Key: "explain", Value: bson.D{
			{Key: "aggregate", Value: "messages"}, {Key: "cursor", Value: bson.D{}},
			{Key: "pipeline", Value: conversation.FirstResponsePipeline(conversation.FirstResponseQuery{
				From: old, To: now, Timezone: "+07:00",
			})},
		}},
		{Key: "verbosity", Value: "executionStats"},
	}).Decode(&plan))
	raw, err := bson.MarshalExtJSON(plan, false, false)
	must(t, err)
	assertCovered(t, raw)
}

// assertCovered looks for the counters anywhere in the plan, whose shape depends on the
// engine MongoDB picks.
func assertCovered(t *testing.T, plan []byte) {
	t.Helper()
	var root any
	must(t, json.Unmarshal(plan, &root))
	var keys, docs float64
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if n, ok := v["totalKeysExamined"].(float64); ok {
				keys = max(keys, n)
			}
			if n, ok := v["totalDocsExamined"].(float64); ok {
				docs = max(docs, n)
			}
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(root)
	if keys == 0 || docs != 0 {
		t.Errorf("examined %v keys and %v documents, want only keys", keys, docs)
	}
}
