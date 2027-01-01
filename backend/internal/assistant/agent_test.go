package assistant

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/knowledge"
	"support-inbox/backend/internal/ticket"
)

var chunks = map[string]knowledge.Chunk{
	"giao-hang#1": {ID: "giao-hang#1", Title: "Giao hàng", Heading: "Thời gian", Body: "1 ngày"},
	"doi-tra#1":   {ID: "doi-tra#1", Title: "Đổi trả", Heading: "Điều kiện", Body: "7 ngày"},
}

// fakeSearch returns the delivery chunk for every query but "đổi trả".
type fakeSearch struct {
	queries []string
	fail    error
}

func (f *fakeSearch) Search(_ context.Context, query string, _ int) ([]knowledge.Chunk, error) {
	f.queries = append(f.queries, query)
	if f.fail != nil {
		return nil, f.fail
	}
	if query == "đổi trả" {
		return []knowledge.Chunk{chunks["doi-tra#1"]}, nil
	}
	return []knowledge.Chunk{chunks["giao-hang#1"]}, nil
}

type step struct {
	calls []Call
	err   error
}

// fakeModel replays a script and keeps what it was asked.
type fakeModel struct {
	steps    []step
	requests []Request
}

func (f *fakeModel) Name() string { return "fake" }

func (f *fakeModel) Generate(_ context.Context, req Request) (Reply, error) {
	s := f.steps[len(f.requests)]
	f.requests = append(f.requests, req)
	return Reply{Calls: s.calls, Raw: len(f.requests), InputTokens: 100, OutputTokens: 10}, s.err
}

func call(name string, args map[string]any) Call {
	return Call{ID: "id-" + name, Name: name, Args: args}
}

func propose(body string, ids ...any) Call {
	return call(toolPropose, map[string]any{"body": body, "source_ids": ids})
}

func runAgent(t *testing.T, search *fakeSearch, steps ...step) (draft.Result, draft.Usage, *fakeModel, error) {
	t.Helper()
	model := &fakeModel{steps: steps}
	c := Conversation{Subject: "Hỏi giao hàng", Messages: []Message{{FromCustomer: true, Body: "ship bao lâu"}}}
	res, usage, err := NewAgent(model, search, NewLimiter(1_000_000)).Run(context.Background(), c)
	return res, usage, model, err
}

func TestAnswersInOneCall(t *testing.T) {
	search := &fakeSearch{}
	res, usage, model, err := runAgent(t, search,
		step{calls: []Call{propose(" Một ngày ạ. ", "giao-hang#1", "giao-hang#1")}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != draft.StatusReady || res.Body != "Một ngày ạ." || res.Model != "fake" {
		t.Fatalf("%+v", res)
	}
	if len(res.Sources) != 1 || res.Sources[0] != draft.Source(chunks["giao-hang#1"]) {
		t.Fatalf("sources %+v", res.Sources)
	}
	if usage.ModelCalls != 1 || usage.InputTokens != 100 || usage.OutputTokens != 10 {
		t.Fatalf("usage %+v", usage)
	}
	if !slices.Equal(search.queries, []string{"ship bao lâu"}) {
		t.Fatalf("queries %q", search.queries)
	}
	req := model.requests[0]
	if !slices.Equal(req.Allowed, []string{toolSearch, toolPropose, toolHandOff}) || !strings.Contains(req.History[0].User, "giao-hang#1") {
		t.Fatalf("request %+v", req)
	}
}

func TestSearchesAgainThenCitesWhatItFound(t *testing.T) {
	res, usage, model, err := runAgent(t, &fakeSearch{},
		// Citing a document that the search of the same turn is only about to return.
		step{calls: []Call{call(toolSearch, map[string]any{"query": "đổi trả"}), propose("7 ngày", "doi-tra#1")}},
		step{calls: []Call{propose("7 ngày", "doi-tra#1")}})
	if err != nil || res.Status != draft.StatusReady || res.Sources[0].ID != "doi-tra#1" || usage.ModelCalls != 2 {
		t.Fatalf("%+v %+v %v", res, usage, err)
	}
	history := model.requests[1].History
	if len(history) != 3 || history[1].Model != 1 {
		t.Fatalf("history %+v", history)
	}
	// Every call of the turn gets a result, in order.
	results := history[2].Results
	if len(results) != 2 || results[0].ID != "id-search_knowledge" || results[0].Response["documents"] == nil || results[1].Response["error"] == "" {
		t.Fatalf("results %+v", results)
	}
}

func TestRejectsWhatItCannotTrust(t *testing.T) {
	tests := map[string]Call{
		"no source":        propose("theo tài liệu thì được"),
		"unknown source":   propose("được", "giao-hang#9"),
		"source not text":  propose("được", 1),
		"empty body":       propose("  ", "giao-hang#1"),
		"body too long":    propose(strings.Repeat("ă", maxBodyRunes+1), "giao-hang#1"),
		"unknown reason":   call(toolHandOff, map[string]any{"reason": "lazy", "note": "x"}),
		"missing note":     call(toolHandOff, map[string]any{"reason": "other"}),
		"unknown tool":     call("send_email", nil),
		"empty query":      call(toolSearch, map[string]any{"query": " "}),
		"arguments absent": call(toolPropose, nil),
	}
	for name, bad := range tests {
		t.Run(name, func(t *testing.T) {
			res, usage, model, err := runAgent(t, &fakeSearch{},
				step{calls: []Call{bad}},
				step{calls: []Call{propose("ok", "giao-hang#1")}})
			if err != nil || res.Body != "ok" || usage.ModelCalls != 2 {
				t.Fatalf("%+v %+v %v", res, usage, err)
			}
			results := model.requests[1].History[2].Results
			if len(results) != 1 || results[0].Response["error"] == nil || results[0].Response["error"] == "" {
				t.Fatalf("results %+v", results)
			}
		})
	}
}

func TestFourCallBudget(t *testing.T) {
	again := step{calls: []Call{call(toolSearch, map[string]any{"query": "nữa"})}}
	// An empty reply, such as a malformed function call, counts like any other.
	search := &fakeSearch{}
	res, usage, model, err := runAgent(t, search, again, step{}, again, again)
	if err != nil || res.Status != draft.StatusHandoff || res.Reason != draft.ReasonOther || usage.ModelCalls != 4 {
		t.Fatalf("%+v %+v %v", res, usage, err)
	}
	last := model.requests[3]
	if !slices.Equal(last.Allowed, []string{toolPropose, toolHandOff}) {
		t.Fatalf("allowed %v", last.Allowed)
	}
	// The pre-search and two real searches; the one asked for on the last turn is refused.
	if len(search.queries) != 3 {
		t.Fatalf("queries %q", search.queries)
	}
}

func TestHandOffAndRefusal(t *testing.T) {
	res, _, _, err := runAgent(t, &fakeSearch{},
		step{calls: []Call{call(toolHandOff, map[string]any{"reason": "needs_account", "note": "cần xem đơn\x00"})}})
	if err != nil || res.Status != draft.StatusHandoff || res.Reason != draft.ReasonNeedsAccount || res.Note != "cần xem đơn" {
		t.Fatalf("%+v %v", res, err)
	}
	// A blocked request is not asked again.
	res, usage, _, err := runAgent(t, &fakeSearch{}, step{err: ErrBlocked})
	if err != nil || res.Status != draft.StatusHandoff || usage.ModelCalls != 1 {
		t.Fatalf("%+v %+v %v", res, usage, err)
	}
}

func TestFailuresKeepUsage(t *testing.T) {
	_, usage, _, err := runAgent(t, &fakeSearch{}, step{err: &ModelError{Err: errors.New("503")}})
	var me *ModelError
	if !errors.As(err, &me) || usage.ModelCalls != 1 || usage.InputTokens != 100 {
		t.Fatalf("%+v %v", usage, err)
	}
	_, usage, _, err = runAgent(t, &fakeSearch{fail: errors.New("database down")})
	if err == nil || usage.ModelCalls != 0 {
		t.Fatalf("%+v %v", usage, err)
	}
}

func TestLabels(t *testing.T) {
	with := func(c Call, topic, urgent any) Call {
		c.Args["topic"], c.Args["urgent"] = topic, urgent
		return c
	}
	ok := func() Call { return propose("ok", "giao-hang#1") }
	rejected := func(topic, urgent any) step {
		return step{calls: []Call{with(propose("không nguồn"), topic, urgent)}}
	}
	again := step{calls: []Call{call(toolSearch, map[string]any{"query": "nữa"})}}
	tests := map[string]struct {
		steps  []step
		topic  ticket.Topic // empty: none
		urgent *bool
		calls  int
	}{
		"with a reply": {[]step{{calls: []Call{with(ok(), "shipping", false)}}}, ticket.TopicShipping, new(false), 1},
		"with a hand off": {[]step{{calls: []Call{with(call(toolHandOff, map[string]any{"reason": "complaint", "note": ""}), "payment", true)}}},
			ticket.TopicPayment, new(true), 1},
		// An invalid label costs neither the draft nor another call.
		"invalid":   {[]step{{calls: []Call{with(ok(), "shipping fee", "true")}}}, "", nil, 1},
		"one valid": {[]step{{calls: []Call{with(ok(), 3, true)}}}, "", new(true), 1},
		"kept from a rejected draft": {[]step{rejected("returns", true), {calls: []Call{ok()}}},
			ticket.TopicReturns, new(true), 2},
		"latest valid value of each": {[]step{rejected("returns", true), {calls: []Call{with(ok(), "warranty", nil)}}},
			ticket.TopicWarranty, new(true), 2},
		"kept when out of calls": {[]step{rejected("account", false), again, again, again}, ticket.TopicAccount, new(false), 4},
		"kept when blocked":      {[]step{rejected("other", false), {err: ErrBlocked}}, ticket.TopicOther, new(false), 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			res, usage, _, err := runAgent(t, &fakeSearch{}, tt.steps...)
			if err != nil || usage.ModelCalls != tt.calls {
				t.Fatalf("%+v %+v %v", res, usage, err)
			}
			var topic ticket.Topic
			if res.Labels.Topic != nil {
				topic = *res.Labels.Topic
			}
			if topic != tt.topic || !reflect.DeepEqual(res.Labels.Urgent, tt.urgent) {
				t.Fatalf("topic %q, urgent %v", topic, res.Labels.Urgent)
			}
		})
	}
}
