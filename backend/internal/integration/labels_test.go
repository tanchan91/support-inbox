//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"support-inbox/backend/internal/assistant"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/ticket"
)

// labelled is a proposal that also classifies the ticket.
func labelled(prompt string, topic ticket.Topic, urgent bool) (assistant.Reply, error) {
	reply, err := proposes("Dạ", prompt)
	if err != nil {
		return reply, err
	}
	reply.Calls[0].Args["topic"], reply.Calls[0].Args["urgent"] = string(topic), urgent
	return reply, nil
}

func labelling(topic ticket.Topic, urgent bool) *scriptedModel {
	return &scriptedModel{generate: func(prompt string) (assistant.Reply, error) { return labelled(prompt, topic, urgent) }}
}

// holdingLabels blocks each call until the test releases it, then labels the ticket.
func holdingLabels() (model *scriptedModel, started, release chan struct{}) {
	started, release = make(chan struct{}, 10), make(chan struct{})
	model = &scriptedModel{generate: func(prompt string) (assistant.Reply, error) {
		started <- struct{}{}
		select {
		case <-release:
			return labelled(prompt, ticket.TopicReturns, true)
		// Keeps a failed test from hanging.
		case <-time.After(20 * time.Second):
			return assistant.Reply{}, errors.New("never released")
		}
	}}
	return model, started, release
}

// labels shows a ticket's labels as "topic/by urgent/by", with "-" for null.
func labels(t ticket.Ticket) string {
	topic, topicBy, urgentBy := "-", "-", "-"
	if t.Topic != nil {
		topic = string(*t.Topic)
	}
	if t.TopicBy != nil {
		topicBy = string(*t.TopicBy)
	}
	if t.UrgentBy != nil {
		urgentBy = string(*t.UrgentBy)
	}
	return fmt.Sprintf("%s/%s %t/%s", topic, topicBy, t.Urgent, urgentBy)
}

func (a *app) wantLabels(t *testing.T, id int64, want string) {
	t.Helper()
	if got := labels(a.ticket(t, id)); got != want {
		t.Fatalf("labels %q, want %q", got, want)
	}
}

// draftLabels returns what the AI chose in each of the ticket's drafts.
func (a *app) draftLabels(t *testing.T, ticketID int64) []string {
	t.Helper()
	var out []string
	must(t, a.pool.QueryRow(context.Background(), `SELECT array_agg(
		COALESCE(topic, '-') || ' ' || COALESCE(urgent::text, '-') ORDER BY id) FROM ai_drafts WHERE ticket_id = $1`,
		ticketID).Scan(&out))
	return out
}

func labelsPath(ticketID int64) string { return fmt.Sprintf("/api/tickets/%d/labels", ticketID) }

func TestLabelsComeWithTheDraft(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	id := a.ask(t, "m1", "a@example.com", shipping, time.Now()).TicketID
	a.wantLabels(t, id, "-/- false/-")

	model := labelling(ticket.TopicShipping, true)
	a.startAssistant(t, model)
	a.due(t)
	a.waitDraft(t, id, draft.StatusReady)
	a.wantLabels(t, id, "shipping/ai true/ai")
	if got := a.draftLabels(t, id); model.calls.Load() != 1 || !slices.Equal(got, []string{"shipping true"}) {
		t.Fatalf("%d calls, drafts %v", model.calls.Load(), got)
	}
}

func TestLabelsAgentWins(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	a.startAssistant(t, &scriptedModel{generate: func(prompt string) (assistant.Reply, error) {
		if strings.Contains(prompt, "MARK-PAY") {
			return labelled(prompt, ticket.TopicPayment, true)
		}
		return labelled(prompt, ticket.TopicShipping, false)
	}})
	at := time.Now().Add(-time.Hour)
	id := a.ask(t, "m1", "a@example.com", shipping, at).TicketID
	a.due(t)
	a.waitDraft(t, id, draft.StatusReady)
	a.wantLabels(t, id, "shipping/ai false/ai")

	a.do(t, "PATCH", labelsPath(id), map[string]any{"topic": "returns"}, 200, nil)
	a.ask(t, "m2", "a@example.com", "Shop trừ tiền hai lần MARK-PAY", at.Add(time.Minute))
	a.due(t)
	eventually(t, func() bool { return a.ticket(t, id).Urgent })
	a.wantLabels(t, id, "returns/agent true/ai")
	// The AI's own choice is still recorded, to measure it against the agent's.
	if got := a.draftLabels(t, id); !slices.Equal(got, []string{"shipping false", "payment true"}) {
		t.Fatalf("drafts %v", got)
	}
}

func TestLabelsStaleResult(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	model, started, release := holdingLabels()
	a.startAssistant(t, model)
	at := time.Now().Add(-time.Hour)
	id := a.ask(t, "m1", "a@example.com", shipping, at).TicketID
	a.due(t)
	<-started
	// The customer writes again: neither the draft nor its labels are kept.
	a.ask(t, "m2", "a@example.com", "Còn đổi trả thì sao?", at.Add(time.Minute))
	release <- struct{}{}
	eventually(t, func() bool { return a.rows(t, id)[0].Calls == 1 })
	a.wantLabels(t, id, "-/- false/-")
}

func TestLabelsWhenAgentRepliesFirst(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	model, started, release := holdingLabels()
	a.startAssistant(t, model)
	id := a.ask(t, "m1", "a@example.com", shipping, time.Now()).TicketID
	a.due(t)
	<-started
	a.reply(t, id, "Để shop kiểm tra")
	release <- struct{}{}
	eventually(t, func() bool { return a.rows(t, id)[0].Status == "canceled" })
	a.wantLabels(t, id, "returns/ai true/ai")
	if got := a.draftLabels(t, id); !slices.Equal(got, []string{"returns true"}) {
		t.Fatalf("drafts %v", got)
	}
}

func TestLabelsSurviveFailedRun(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	a.startAssistant(t, &scriptedModel{generate: func(prompt string) (assistant.Reply, error) {
		if strings.Contains(prompt, "MARK-FAIL") {
			return assistant.Reply{}, &assistant.ModelError{Err: errors.New("400"), Permanent: true}
		}
		return labelled(prompt, ticket.TopicWarranty, true)
	}})
	at := time.Now().Add(-time.Hour)
	id := a.ask(t, "m1", "a@example.com", shipping, at).TicketID
	a.due(t)
	a.waitDraft(t, id, draft.StatusReady)
	a.ask(t, "m2", "a@example.com", "Đèn bị hỏng MARK-FAIL", at.Add(time.Minute))
	a.due(t)
	a.waitDraft(t, id, draft.StatusFailed)
	a.wantLabels(t, id, "warranty/ai true/ai")
}

func TestLabelFilters(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	base := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	insert := func(minute int, status string, topic any, urgent bool) int64 {
		t.Helper()
		email := fmt.Sprintf("l%d@example.com", minute)
		id := a.insertTicket(t, email, "L", "s", "p", status, base.Add(time.Duration(minute)*time.Minute))
		_, err := a.pool.Exec(context.Background(), `UPDATE tickets SET topic = $2::text,
			topic_by = CASE WHEN $2::text IS NULL THEN NULL ELSE 'ai' END, urgent = $3 WHERE id = $1`, id, topic, urgent)
		must(t, err)
		return id
	}
	first := insert(1, "open", "shipping", true)
	second := insert(2, "open", "shipping", false)
	third := insert(3, "closed", "shipping", true)
	fourth := insert(4, "open", nil, true)
	fifth := insert(5, "open", "returns", false)
	sixth := insert(6, "open", "shipping", true)

	// want is ordered newest first.
	for _, tt := range []struct {
		params url.Values
		want   []int64
	}{
		{url.Values{"topic": {"shipping"}}, []int64{sixth, third, second, first}},
		{url.Values{"topic": {"none"}}, []int64{fourth}},
		{url.Values{"topic": {"account"}}, []int64{}},
		{url.Values{"urgent": {"true"}}, []int64{sixth, fourth, third, first}},
		{url.Values{"urgent": {"false"}}, []int64{fifth, second}},
		{url.Values{"topic": {"shipping"}, "urgent": {"true"}, "status": {"open"}, "limit": {"1"}}, []int64{sixth, first}},
		{url.Values{"topic": {"none"}, "urgent": {"false"}}, []int64{}},
	} {
		query := tt.params.Encode()
		if got := a.listIDs(t, tt.params); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", query, got, tt.want)
		}
	}
	for _, query := range []string{"topic=refunds", "topic=%00", "urgent=1", "urgent=yes"} {
		var body errorBody
		a.do(t, "GET", "/api/tickets?"+query, nil, 400, &body)
		if body.Error.Code != "invalid_request" {
			t.Errorf("%s: %+v", query, body)
		}
	}
}

func TestLabelsAPI(t *testing.T) {
	a := newApp(t, options{})
	at := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	id := a.insertTicket(t, "a@example.com", "A", "s", "p", "closed", at)
	path := labelsPath(id)
	a.do(t, "PATCH", path, map[string]any{"urgent": true}, 401, nil)
	a.login(t)
	a.do(t, "PATCH", labelsPath(999999), map[string]any{"urgent": true}, 404, nil)
	for _, body := range []map[string]any{
		{}, {"topic": "refunds"}, {"topic": "none"}, {"topic": nil}, {"urgent": nil},
		{"topic": nil, "urgent": true}, {"urgent": "true"}, {"status": "open"},
	} {
		var apiErr errorBody
		a.do(t, "PATCH", path, body, 400, &apiErr)
		if apiErr.Error.Code != "invalid_request" {
			t.Errorf("%v: %+v", body, apiErr)
		}
	}
	a.wantLabels(t, id, "-/- false/-")

	conn := a.connect(t)
	var out struct {
		Ticket ticket.Ticket `json:"ticket"`
	}
	// Sending the current value confirms it, and leaves the other label alone.
	a.do(t, "PATCH", path, map[string]any{"urgent": false}, 200, &out)
	if got := labels(out.Ticket); got != "-/- false/agent" {
		t.Fatalf("labels %q", got)
	}
	if e := readType(t, conn, "ticket.changed"); e.TicketID != id {
		t.Fatalf("event %+v", e)
	}
	a.do(t, "PATCH", path, map[string]any{"topic": "account"}, 200, &out)
	if got := labels(out.Ticket); got != "account/agent false/agent" {
		t.Fatalf("labels %q", got)
	}
	if out.Ticket.Status != ticket.StatusClosed || !out.Ticket.LastMessageAt.Equal(at) {
		t.Fatalf("%+v", out.Ticket)
	}
	a.wantLabels(t, id, "account/agent false/agent")
}
