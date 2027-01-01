//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"support-inbox/backend/internal/assistant"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/inbound"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/knowledge"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/ticket"
	documentsfs "support-inbox/backend/knowledge"
)

// scriptedModel answers with whatever the test's function says.
type scriptedModel struct {
	calls    atomic.Int32
	generate func(prompt string) (assistant.Reply, error)
}

func (m *scriptedModel) Name() string { return "scripted" }

func (m *scriptedModel) Generate(_ context.Context, req assistant.Request) (assistant.Reply, error) {
	m.calls.Add(1)
	return m.generate(req.History[0].User)
}

var documentID = regexp.MustCompile(`"id":"([^"]+#\d+)"`)

// proposes replies with body, citing the first document in the prompt.
func proposes(body, prompt string) (assistant.Reply, error) {
	found := documentID.FindStringSubmatch(prompt)
	if found == nil {
		return assistant.Reply{}, errors.New("no document in the prompt")
	}
	return assistant.Reply{
		Calls:       []assistant.Call{{Name: "propose_reply", Args: map[string]any{"body": body, "source_ids": []any{found[1]}}}},
		InputTokens: 100, OutputTokens: 10,
	}, nil
}

func answering(body string) *scriptedModel {
	return &scriptedModel{generate: func(prompt string) (assistant.Reply, error) { return proposes(body, prompt) }}
}

// held blocks every call until the test sends what it should answer.
type held struct {
	*scriptedModel
	started chan string // the prompt of each call
	answers chan string
}

func holding() held {
	h := held{started: make(chan string, 10), answers: make(chan string)}
	h.scriptedModel = &scriptedModel{generate: func(prompt string) (assistant.Reply, error) {
		h.started <- prompt
		select {
		case body := <-h.answers:
			return proposes(body, prompt)
		// Keeps a failed test from hanging.
		case <-time.After(20 * time.Second):
			return assistant.Reply{}, errors.New("never answered")
		}
	}}
	return h
}

var quickTiming = assistant.Timing{
	Poll:        20 * time.Millisecond,
	Lease:       30 * time.Second,
	RetryDelays: []time.Duration{50 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond},
}

// startAssistant runs a real job loop over the shop's real documents until the test
// ends. A nil model means AI is off.
func (a *app) startAssistant(t *testing.T, model assistant.Model) {
	t.Helper()
	var agent *assistant.Agent
	if model != nil {
		store := knowledge.New(a.pool, &topicEmbedder{}, logger)
		must(t, store.Sync(context.Background(), documentsfs.FS))
		agent = assistant.NewAgent(model, store, assistant.NewLimiter(1_000_000))
	}
	loop := assistant.NewLoop(draft.NewRepo(a.pool), ticket.NewRepo(a.pool), conversation.NewRepo(a.mongo),
		realtime.NewPublisher(a.rdb, a.channel, logger), agent, quickTiming, logger)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		loop.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// ask stores a customer question the way the worker does.
func (a *app) ask(t *testing.T, externalID, email, body string, at time.Time) inbox.Received {
	t.Helper()
	r, err := a.inbox.ReceiveInbound(context.Background(), question(externalID, email, body), at)
	must(t, err)
	return r
}

func question(externalID, email, body string) inbound.Message {
	m := message(externalID, email)
	m.Body = body
	return m
}

const shipping = "Phí giao hàng đi tỉnh bao nhiêu? Gọi tôi 0912345678"

// due skips the debounce and retry delays of every waiting request.
func (a *app) due(t *testing.T) {
	t.Helper()
	_, err := a.pool.Exec(context.Background(), `UPDATE ai_drafts SET run_after = now() WHERE status = 'pending'`)
	must(t, err)
}

type draftRow struct {
	Status, Outcome                        string
	Calls, InputTokens, Attempts, Revision int
}

func (a *app) rows(t *testing.T, ticketID int64) []draftRow {
	t.Helper()
	rows, err := a.pool.Query(context.Background(), `SELECT status, COALESCE(outcome, ''),
		model_calls, input_tokens, attempts, revision FROM ai_drafts WHERE ticket_id = $1 ORDER BY id`, ticketID)
	must(t, err)
	defer rows.Close()
	var out []draftRow
	for rows.Next() {
		var r draftRow
		must(t, rows.Scan(&r.Status, &r.Outcome, &r.Calls, &r.InputTokens, &r.Attempts, &r.Revision))
		out = append(out, r)
	}
	must(t, rows.Err())
	return out
}

func draftPath(ticketID int64) string { return fmt.Sprintf("/api/tickets/%d/draft", ticketID) }

func (a *app) draft(t *testing.T, ticketID int64) *draft.Draft {
	t.Helper()
	var out struct {
		Draft *draft.Draft `json:"draft"`
	}
	a.do(t, "GET", draftPath(ticketID), nil, 200, &out)
	return out.Draft
}

func (a *app) waitDraft(t *testing.T, ticketID int64, status draft.Status) draft.Draft {
	t.Helper()
	var d *draft.Draft
	eventually(t, func() bool {
		d = a.draft(t, ticketID)
		return d != nil && d.Status == status
	})
	return *d
}

func (a *app) replyWithDraft(t *testing.T, ticketID, draftID int64, body string) {
	t.Helper()
	a.do(t, "POST", fmt.Sprintf("/api/tickets/%d/messages", ticketID),
		map[string]any{"clientMessageId": newUUID(), "body": body, "draftId": draftID}, 201, nil)
}

// From the customer's message through the queue to a draft the agent sends.
func TestDraftFromQueueToReply(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	q := newQueues(t, a, "")
	q.startWorker(t)
	conn := a.connect(t)

	if status := q.send(t, question("m1", "lan@example.com", shipping)); status != 202 {
		t.Fatalf("status %d", status)
	}
	id := readType(t, conn, "ticket.changed").TicketID
	// The request is there when the event arrives, and waits for more messages.
	var wait float64
	must(t, a.pool.QueryRow(context.Background(),
		`SELECT extract(epoch FROM run_after - created_at)::float8 FROM ai_drafts`).Scan(&wait))
	if wait < 2.9 || wait > 3.1 {
		t.Fatalf("debounce %vs", wait)
	}

	var prompt atomic.Value
	a.startAssistant(t, &scriptedModel{generate: func(p string) (assistant.Reply, error) {
		prompt.Store(p)
		return proposes("  Phí đi tỉnh là 35.000đ ạ.  ", p)
	}})
	if e := readType(t, conn, "ticket.changed"); e.TicketID != id {
		t.Fatalf("event %+v", e)
	}
	d := a.waitDraft(t, id, draft.StatusReady)
	if *d.Body != "Phí đi tỉnh là 35.000đ ạ." || d.Reason != nil || d.Error != nil || len(d.Sources) != 1 || d.Sources[0].Body == "" {
		t.Fatalf("%+v", d)
	}
	sent := prompt.Load().(string)
	if strings.Contains(sent, "0912345678") || strings.Contains(sent, "lan@example.com") || !strings.Contains(sent, "[số điện thoại]") {
		t.Fatalf("prompt: %s", sent)
	}

	a.replyWithDraft(t, id, d.ID, "Phí đi tỉnh là 35.000đ ạ.\n")
	if got := a.draft(t, id); got != nil {
		t.Fatalf("draft after reply: %+v", got)
	}
	if rows := a.rows(t, id); len(rows) != 1 || rows[0].Outcome != "sent" || rows[0].Calls != 1 || rows[0].InputTokens != 100 {
		t.Fatalf("rows %+v", rows)
	}
}

func TestDraftOutcomes(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	a.startAssistant(t, answering("Dạ 35.000đ"))
	for i, tt := range []struct {
		body    string
		draftID func(current int64) int64
		want    string
	}{
		{"Dạ 35.000đ ạ", func(id int64) int64 { return id }, "edited"},
		{"Dạ 35.000đ", func(int64) int64 { return 0 }, "ignored"},
		{"Dạ 35.000đ", func(int64) int64 { return 999999 }, "ignored"},
	} {
		id := a.ask(t, fmt.Sprintf("o%d", i), fmt.Sprintf("o%d@example.com", i), shipping, time.Now()).TicketID
		a.due(t)
		d := a.waitDraft(t, id, draft.StatusReady)
		a.replyWithDraft(t, id, tt.draftID(d.ID), tt.body)
		if rows := a.rows(t, id); rows[0].Outcome != tt.want {
			t.Errorf("case %d: %+v", i, rows)
		}
	}
}

func TestDraftNewMessages(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	model := holding()
	a.startAssistant(t, model)
	at := time.Now().Add(-time.Hour)

	id := a.ask(t, "m1", "a@example.com", shipping, at).TicketID
	a.due(t)
	<-model.started
	// The customer writes again while the draft is being written: the result is stale.
	a.ask(t, "m2", "a@example.com", "Còn đổi trả thì sao?", at.Add(time.Minute))
	model.answers <- "cũ"
	eventually(t, func() bool { return a.rows(t, id)[0].Calls == 1 })
	if rows := a.rows(t, id); len(rows) != 1 || rows[0].Status != "pending" || rows[0].Attempts != 0 {
		t.Fatalf("after stale result: %+v", rows)
	}
	a.due(t)
	if prompt := <-model.started; !strings.Contains(prompt, "Còn đổi trả") {
		t.Fatalf("prompt: %s", prompt)
	}
	model.answers <- "mới"
	if d := a.waitDraft(t, id, draft.StatusReady); *d.Body != "mới" {
		t.Fatalf("%+v", d)
	}

	// Redelivery of either message, and an older one arriving late, change nothing.
	a.ask(t, "m1", "a@example.com", shipping, time.Now())
	a.ask(t, "m2", "a@example.com", "Còn đổi trả thì sao?", time.Now())
	a.ask(t, "m0", "a@example.com", "tin cũ đến muộn", at.Add(-time.Minute))
	if rows := a.rows(t, id); len(rows) != 1 || rows[0].Status != "ready" || rows[0].Calls != 2 {
		t.Fatalf("after redeliveries: %+v", rows)
	}

	// A newer message supersedes the draft nobody acted on.
	a.ask(t, "m3", "a@example.com", "Alo shop", at.Add(2*time.Minute))
	if rows := a.rows(t, id); len(rows) != 2 || rows[0].Outcome != "superseded" || rows[1].Status != "pending" {
		t.Fatalf("after new message: %+v", rows)
	}
}

func TestDraftConcurrentRequests(t *testing.T) {
	a := newApp(t, options{})
	id := a.receive(t, "m1", "a@example.com").TicketID
	repo := draft.NewRepo(a.pool)
	base := time.Now().Add(time.Hour).Truncate(time.Millisecond)

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if err := repo.Request(context.Background(), id, base.Add(time.Duration(i)*time.Second)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var latest time.Time
	must(t, a.pool.QueryRow(context.Background(), `SELECT message_at FROM ai_drafts WHERE status = 'pending'`).Scan(&latest))
	if rows := a.rows(t, id); len(rows) != 1 || !latest.Equal(base.Add(19*time.Second)) {
		t.Fatalf("rows %+v, latest %v", rows, latest)
	}
}

func TestDraftTwoAssistants(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	model := answering("ok")
	const tickets = 12
	var ids []int64
	for i := range tickets {
		ids = append(ids, a.ask(t, fmt.Sprintf("m%d", i), fmt.Sprintf("c%d@example.com", i), shipping, time.Now()).TicketID)
	}
	a.startAssistant(t, model)
	a.startAssistant(t, model)
	a.due(t)
	for _, id := range ids {
		a.waitDraft(t, id, draft.StatusReady)
	}
	if n := model.calls.Load(); n != tickets {
		t.Fatalf("%d calls for %d tickets", n, tickets)
	}
}

func TestDraftAgentRepliesWhileGenerating(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	model := holding()
	a.startAssistant(t, model)
	id := a.ask(t, "m1", "a@example.com", shipping, time.Now()).TicketID
	a.due(t)
	<-model.started
	a.reply(t, id, "Để shop kiểm tra")
	model.answers <- "muộn rồi"
	eventually(t, func() bool { return a.rows(t, id)[0].Status == "canceled" })
	if rows := a.rows(t, id); rows[0].Calls != 1 || rows[0].Outcome != "" {
		t.Fatalf("%+v", rows)
	}
	if d := a.draft(t, id); d != nil {
		t.Fatalf("%+v", d)
	}
}

// A process killed after the model call leaves the row claimed; another takes it over
// when the lease ends, and a late result of the first is refused.
func TestDraftLeaseTakeover(t *testing.T) {
	a := newApp(t, options{})
	id := a.receive(t, "m1", "a@example.com").TicketID
	repo := draft.NewRepo(a.pool)
	ctx := context.Background()

	a.due(t)
	dead, err := repo.Claim(ctx, 500*time.Millisecond)
	must(t, err)
	if _, err := repo.Claim(ctx, time.Minute); !errors.Is(err, draft.ErrNoJob) {
		t.Fatalf("claimed twice: %v", err)
	}
	var taken draft.Job
	eventually(t, func() bool {
		taken, err = repo.Claim(ctx, time.Minute)
		return err == nil
	})
	if taken.ID != dead.ID || taken.Attempts != 2 || taken.Revision == dead.Revision {
		t.Fatalf("%+v after %+v", taken, dead)
	}
	usage := draft.Usage{ModelCalls: 1}
	stored, err := repo.Finish(ctx, dead, draft.Result{Status: draft.StatusReady, Body: "cũ"}, usage)
	must(t, err)
	must(t, repo.Retry(ctx, dead, 0, draft.Usage{}))
	if _, err := repo.Claim(ctx, time.Minute); stored || !errors.Is(err, draft.ErrNoJob) {
		t.Fatalf("the dead worker still owns the row: stored=%v claim=%v", stored, err)
	}
	stored, err = repo.Finish(ctx, taken, draft.Result{Status: draft.StatusReady, Body: "mới"}, usage)
	must(t, err)
	if rows := a.rows(t, id); !stored || rows[0].Status != "ready" || rows[0].Calls != 2 {
		t.Fatalf("stored=%v %+v", stored, rows)
	}
}

func TestDraftRetriesAndFailures(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	a.startAssistant(t, &scriptedModel{generate: func(prompt string) (assistant.Reply, error) {
		switch {
		case strings.Contains(prompt, "per-day"):
			return assistant.Reply{}, &assistant.ModelError{Err: errors.New("429"), Quota: true, Daily: true}
		case strings.Contains(prompt, "per-minute"):
			return assistant.Reply{}, &assistant.ModelError{Err: errors.New("429"), Quota: true}
		default:
			return assistant.Reply{}, &assistant.ModelError{Err: errors.New("400"), Permanent: true}
		}
	}})
	for name, tt := range map[string]struct {
		failure draft.Failure
		calls   int
	}{
		"per-day":    {draft.FailureQuota, 1},
		"per-minute": {draft.FailureQuota, 4},
		"bad-key":    {draft.FailureUnavailable, 1},
	} {
		id := a.ask(t, name, name+"@example.com", "giao hàng "+name, time.Now()).TicketID
		a.due(t)
		d := a.waitDraft(t, id, draft.StatusFailed)
		if d.Error == nil || *d.Error != tt.failure || d.Body != nil {
			t.Errorf("%s: %+v", name, d)
		}
		if rows := a.rows(t, id); rows[0].Calls != tt.calls {
			t.Errorf("%s: %+v", name, rows)
		}
	}
}

func TestDraftOff(t *testing.T) {
	a := newApp(t, options{})
	a.login(t)
	conn := a.connect(t)
	id := a.receive(t, "m1", "a@example.com").TicketID
	readType(t, conn, "ticket.changed") // the message itself
	a.startAssistant(t, nil)
	a.due(t)
	readType(t, conn, "ticket.changed")
	if rows := a.rows(t, id); rows[0].Status != "off" || a.draft(t, id) != nil {
		t.Fatalf("%+v", rows)
	}
}

func TestDraftAPI(t *testing.T) {
	a := newApp(t, options{})
	id := a.ask(t, "m1", "a@example.com", shipping, time.Now()).TicketID
	path := draftPath(id)
	dismiss := func(draftID int64) string { return fmt.Sprintf("%s?draftId=%d", path, draftID) }
	for _, method := range []string{"GET", "POST", "DELETE"} {
		a.do(t, method, path, nil, 401, nil)
	}
	a.login(t)
	for _, method := range []string{"GET", "POST"} {
		a.do(t, method, draftPath(999999), nil, 404, nil)
	}
	a.do(t, "DELETE", draftPath(999999)+"?draftId=1", nil, 404, nil)
	for _, query := range []string{"", "?draftId=", "?draftId=abc", "?draftId=0", "?draftId=-1"} {
		var body errorBody
		a.do(t, "DELETE", path+query, nil, 400, &body)
		if body.Error.Code != "invalid_request" {
			t.Errorf("%q: %+v", query, body)
		}
	}

	d := a.draft(t, id)
	if d == nil || d.Status != draft.StatusPending || d.Sources == nil {
		t.Fatalf("%+v", d)
	}
	var out struct {
		Draft *draft.Draft `json:"draft"`
	}
	// A request already waiting is returned as it is.
	a.do(t, "POST", path, nil, 202, &out)
	if out.Draft == nil || out.Draft.ID != d.ID {
		t.Fatalf("%+v", out.Draft)
	}

	// Dismissing one being written cancels it, and its result is thrown away.
	model := holding()
	a.startAssistant(t, model)
	a.due(t)
	<-model.started
	a.do(t, "DELETE", dismiss(d.ID), nil, 204, nil)
	a.do(t, "DELETE", dismiss(d.ID), nil, 204, nil) // nothing left to dismiss
	model.answers <- "bỏ đi"
	eventually(t, func() bool { return a.rows(t, id)[0].Calls == 1 })
	if rows := a.rows(t, id); rows[0].Status != "canceled" || rows[0].Outcome != "dismissed" || a.draft(t, id) != nil {
		t.Fatalf("%+v", rows)
	}

	// Regenerating writes a new one at once, without the debounce.
	a.do(t, "POST", path, nil, 202, &out)
	if out.Draft == nil || out.Draft.ID == d.ID || out.Draft.Status != draft.StatusPending {
		t.Fatalf("%+v", out.Draft)
	}
	<-model.started
	model.answers <- "nháp"
	newer := a.waitDraft(t, id, draft.StatusReady)
	// An agent still looking at the old draft does not throw away the new one.
	a.do(t, "DELETE", dismiss(d.ID), nil, 204, nil)
	if got := a.draft(t, id); got == nil || got.ID != newer.ID {
		t.Fatalf("after dismissing an old draft: %+v", got)
	}
	a.do(t, "DELETE", dismiss(newer.ID), nil, 204, nil)
	if rows := a.rows(t, id); len(rows) != 2 || rows[1].Status != "ready" || rows[1].Outcome != "dismissed" || a.draft(t, id) != nil {
		t.Fatalf("%+v", rows)
	}

	// Waiting for the customer, then closed.
	a.reply(t, id, "Dạ")
	var body errorBody
	a.do(t, "POST", path, nil, 409, &body)
	if body.Error.Code != "ticket_not_open" || a.draft(t, id) != nil {
		t.Fatalf("%+v", body)
	}
	a.do(t, "PATCH", fmt.Sprintf("/api/tickets/%d", id), map[string]string{"status": "closed"}, 200, nil)
	a.do(t, "POST", path, nil, 409, nil)
}
