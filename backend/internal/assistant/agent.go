package assistant

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/knowledge"
	"support-inbox/backend/internal/ticket"
)

const (
	// maxCalls bounds the model calls of one run, failed and useless ones included.
	maxCalls     = 4
	searchLimit  = 5
	maxBodyRunes = 10000 // the limit of a reply, see docs/api.md
)

var (
	modelCalls = promauto.NewCounter(prometheus.CounterOpts{
		Name: "model_calls_total",
		Help: "Calls made to the language model, failed ones included.",
	})
	modelTokens = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "model_tokens_total",
		Help: "Tokens the language model reported.",
	}, []string{"direction"})
	draftDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "draft_duration_seconds",
		Help:    "Time one drafting run took, without waiting for the rate limit.",
		Buckets: []float64{.25, .5, 1, 2, 3, 5, 8, 13, 20, 30, 60, 120},
	})
)

func init() {
	modelTokens.WithLabelValues("input")
	modelTokens.WithLabelValues("output")
	for _, s := range []draft.Status{draft.StatusReady, draft.StatusHandoff, draft.StatusFailed, draft.StatusOff, draft.StatusCanceled} {
		draft.Finished.WithLabelValues(string(s))
	}
}

// Searcher is the part of knowledge.Store that the agent uses.
type Searcher interface {
	Search(ctx context.Context, query string, limit int) ([]knowledge.Chunk, error)
}

type Agent struct {
	model   Model
	search  Searcher
	limiter *Limiter
}

func NewAgent(model Model, search Searcher, limiter *Limiter) *Agent {
	return &Agent{model: model, search: search, limiter: limiter}
}

// run is the state of one drafting.
type run struct {
	search Searcher
	found  map[string]knowledge.Chunk // what the model has been shown, by id
	labels draft.Labels               // the latest valid value of each
}

// Run drafts an answer to the conversation. The result is ready or handoff, with whatever
// labels the model gave. The usage is valid also when it returns an error; its duration
// leaves out waiting for the limiter.
func (a *Agent) Run(ctx context.Context, c Conversation) (res draft.Result, usage draft.Usage, err error) {
	started := time.Now()
	var waited time.Duration
	r := &run{search: a.search, found: map[string]knowledge.Chunk{}}
	defer func() {
		if err == nil {
			res.Labels = r.labels
		}
		res.Model = a.model.Name()
		usage.Duration = time.Since(started) - waited
		draftDuration.Observe(usage.Duration.Seconds())
	}()

	// Searching before the first call lets most questions take a single call.
	chunks, err := r.lookUp(ctx, Query(c.Messages))
	if err != nil {
		return res, usage, err
	}
	first, err := firstTurn(c, chunks)
	if err != nil {
		return res, usage, err
	}
	history := []Turn{{User: first}}

	for call := 1; call <= maxCalls; call++ {
		allowed := []string{toolSearch, toolPropose, toolHandOff}
		if call == maxCalls {
			allowed = []string{toolPropose, toolHandOff}
		}
		waiting := time.Now()
		err := a.limiter.Wait(ctx)
		waited += time.Since(waiting)
		if err != nil {
			return res, usage, fmt.Errorf("wait for a model call: %w", err)
		}
		usage.ModelCalls++
		reply, err := a.model.Generate(ctx, Request{System: system, History: history, Tools: tools, Allowed: allowed})
		usage.InputTokens += reply.InputTokens
		usage.OutputTokens += reply.OutputTokens
		modelCalls.Inc()
		modelTokens.WithLabelValues("input").Add(float64(reply.InputTokens))
		modelTokens.WithLabelValues("output").Add(float64(reply.OutputTokens))
		if errors.Is(err, ErrBlocked) {
			return handOff(draft.ReasonOther, "AI từ chối soạn câu trả lời cho hội thoại này."), usage, nil
		}
		if err != nil {
			return res, usage, fmt.Errorf("model: %w", err)
		}
		if len(reply.Calls) == 0 {
			continue
		}

		// Endings are judged first: the model has not yet seen what a search made in the
		// same turn returns, so it cannot cite that.
		problems := make([]string, len(reply.Calls))
		for i, tc := range reply.Calls {
			if tc.Name != toolPropose && tc.Name != toolHandOff {
				continue
			}
			// Taken even from a rejected draft, and never a reason to reject one: a label is
			// not worth another model call.
			r.label(tc)
			result, problem := r.end(tc)
			if problem == "" {
				return result, usage, nil
			}
			problems[i] = problem
		}
		results := make([]ToolResult, len(reply.Calls))
		for i, tc := range reply.Calls {
			response := map[string]any{"error": problems[i]}
			switch {
			case tc.Name == toolPropose || tc.Name == toolHandOff:
			case tc.Name == toolSearch && slices.Contains(allowed, toolSearch):
				query, _ := tc.Args["query"].(string)
				if strings.TrimSpace(query) == "" {
					response = map[string]any{"error": "query phải là chuỗi không rỗng"}
					break
				}
				chunks, err := r.lookUp(ctx, query)
				if err != nil {
					return res, usage, err
				}
				response = map[string]any{"documents": documents(chunks)}
			default:
				response = map[string]any{"error": "không có công cụ này ở lượt này"}
			}
			results[i] = ToolResult{ID: tc.ID, Name: tc.Name, Response: response}
		}
		history = append(history, Turn{Model: reply.Raw}, Turn{Results: results})
	}
	return handOff(draft.ReasonOther, "AI không soạn được câu trả lời hợp lệ."), usage, nil
}

func (r *run) lookUp(ctx context.Context, query string) ([]knowledge.Chunk, error) {
	chunks, err := r.search.Search(ctx, query, searchLimit)
	if err != nil {
		return nil, fmt.Errorf("search documents: %w", err)
	}
	for _, c := range chunks {
		r.found[c.ID] = c
	}
	return chunks, nil
}

// label keeps the valid labels of an ending call.
func (r *run) label(c Call) {
	if s, _ := c.Args["topic"].(string); slices.Contains(ticket.Topics, ticket.Topic(s)) {
		r.labels.Topic = new(ticket.Topic(s))
	}
	if urgent, ok := c.Args["urgent"].(bool); ok {
		r.labels.Urgent = &urgent
	}
}

// end checks a call that ends the run. problem is what the model has to fix, or empty
// when the result is accepted.
func (r *run) end(c Call) (res draft.Result, problem string) {
	if c.Name == toolHandOff {
		reason, _ := c.Args["reason"].(string)
		note, ok := c.Args["note"].(string)
		if !slices.Contains(reasons, draft.Reason(reason)) {
			return res, fmt.Sprintf("reason phải là một trong %v", reasons)
		}
		if !ok {
			return res, "note phải là chuỗi"
		}
		return handOff(draft.Reason(reason), note), ""
	}

	body, _ := c.Args["body"].(string)
	body = strings.TrimSpace(clean(body))
	if body == "" || utf8.RuneCountInString(body) > maxBodyRunes {
		return res, "body phải là chuỗi không rỗng, tối đa 10000 ký tự"
	}
	// A claim is only trusted when it points at a document the model was shown.
	ids, _ := c.Args["source_ids"].([]any)
	if len(ids) == 0 {
		return res, "source_ids không được rỗng; nếu tài liệu không trả lời được thì gọi hand_off"
	}
	res = draft.Result{Status: draft.StatusReady, Body: body}
	for _, v := range ids {
		id, _ := v.(string)
		chunk, ok := r.found[id]
		if !ok {
			return draft.Result{}, fmt.Sprintf("source_ids có đoạn không nằm trong tài liệu đã tra: %q", id)
		}
		if !slices.ContainsFunc(res.Sources, func(s draft.Source) bool { return s.ID == id }) {
			res.Sources = append(res.Sources, draft.Source(chunk))
		}
	}
	return res, ""
}

func handOff(reason draft.Reason, note string) draft.Result {
	return draft.Result{Status: draft.StatusHandoff, Reason: reason, Note: clean(note)}
}

// clean drops NUL, which PostgreSQL cannot store.
func clean(s string) string {
	return strings.ReplaceAll(s, "\x00", "")
}
