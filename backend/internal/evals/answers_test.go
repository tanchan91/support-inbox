package evals

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"support-inbox/backend/internal/assistant"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/ticket"
)

type outcome struct {
	res draft.Result
	err error
}

// scripted answers by the question's text, one outcome per call.
type scripted struct {
	outcomes map[string][]outcome
	asked    []string
}

func (s *scripted) Run(_ context.Context, c assistant.Conversation) (draft.Result, draft.Usage, error) {
	id := c.Messages[0].Body
	s.asked = append(s.asked, id)
	o := s.outcomes[id][0]
	s.outcomes[id] = s.outcomes[id][1:]
	return o.res, draft.Usage{ModelCalls: 1, InputTokens: 10, OutputTokens: 2, Duration: time.Second}, o.err
}

func question(id, expect string) Question {
	q := Question{ID: id, Kind: "direct", Expect: expect, Messages: []Message{{From: "customer", Body: id}}}
	if expect == "reply" {
		q.Sources, q.MustInclude, q.MustNotInclude = []string{"a#1"}, [][]string{{"35.000", "35k"}}, []string{"miễn phí"}
	}
	return q
}

func ready(body, source string) outcome {
	return outcome{res: draft.Result{Status: draft.StatusReady, Body: body, Sources: []draft.Source{{ID: source}}}}
}

var handedOff = outcome{res: draft.Result{Status: draft.StatusHandoff, Reason: draft.ReasonNoSource}}

func failure(e assistant.ModelError) outcome {
	e.Err = errors.New("model failed")
	return outcome{err: &e}
}

func TestAnswersGradesAndResumes(t *testing.T) {
	questions := []Question{question("good", "reply"), question("wrong", "reply"), question("pass", "hand_off"), question("later", "reply")}
	file := filepath.Join(t.TempDir(), "answers.jsonl")
	agent := &scripted{outcomes: map[string][]outcome{
		"good":  {failure(assistant.ModelError{}), ready("Phí 35K ạ", "a#1")},
		"wrong": {ready("Miễn phí ạ", "b#1")},
		"pass":  {handedOff},
		"later": {failure(assistant.ModelError{Quota: true, Daily: true})},
	}}
	var out strings.Builder
	if err := Answers(context.Background(), agent, questions, AnswerOptions{Out: file}, &out); err != nil {
		t.Fatal(err)
	}
	// The question the quota stopped is not run, which is not the same as wrong.
	for _, want := range []string{
		"stopped early", "questions run: 3 of 4", "right choice of reply or hand off: 3/3", "replies citing a right source: 1/2",
		"replies with all required content: 1/2", "answers without forbidden content: 2/3", "p50 1000ms", "wrong (direct): cites [b#1]",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "later (") {
		t.Errorf("unrun question reported as wrong:\n%s", out.String())
	}

	// A line cut short by a crash does not spoil what is appended after it.
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"id":"lat`)
	_ = f.Close()

	for range 2 {
		agent = &scripted{outcomes: map[string][]outcome{"later": {handedOff}}}
		out.Reset()
		if err := Answers(context.Background(), agent, questions, AnswerOptions{Out: file}, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "questions run: 4 of 4") {
			t.Fatalf("report:\n%s", out.String())
		}
	}
	if len(agent.asked) != 0 {
		t.Fatalf("asked again: %v", agent.asked)
	}
}

func TestAnswersFailures(t *testing.T) {
	questions := []Question{question("flaky", "reply"), question("next", "hand_off"), question("beyond", "reply")}
	flaky := failure(assistant.ModelError{})
	agent := &scripted{outcomes: map[string][]outcome{"flaky": {flaky, flaky, flaky}, "next": {handedOff}}}
	var out strings.Builder
	if err := Answers(context.Background(), agent, questions, AnswerOptions{Limit: 2}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "flaky not run") || !strings.Contains(out.String(), "questions run: 1 of 2") {
		t.Fatalf("report:\n%s", out.String())
	}

	agent = &scripted{outcomes: map[string][]outcome{"flaky": {failure(assistant.ModelError{Permanent: true})}}}
	if err := Answers(context.Background(), agent, questions, AnswerOptions{}, &out); err == nil || len(agent.asked) != 1 {
		t.Fatalf("%v, asked %v", err, agent.asked)
	}
}

func TestAnswersGradesLabels(t *testing.T) {
	labelled := func(id string, topics []string, urgent *bool) Question {
		q := question(id, "hand_off")
		q.Topics, q.Urgent = topics, urgent
		return q
	}
	gives := func(topic ticket.Topic, urgent bool) outcome {
		o := handedOff
		o.res.Labels = draft.Labels{Topic: &topic, Urgent: &urgent}
		return o
	}
	questions := []Question{
		labelled("right", []string{"returns", "shipping"}, new(true)),
		labelled("missed", []string{"payment"}, new(true)),
		labelled("alarm", []string{"product"}, new(false)),
		labelled("arguable", []string{"other"}, nil),
		labelled("calm", nil, new(false)),
		labelled("old", []string{"account"}, new(true)),
	}
	agent := &scripted{outcomes: map[string][]outcome{
		"right":    {gives(ticket.TopicShipping, true)},
		"missed":   {gives(ticket.TopicProduct, false)},
		"alarm":    {gives(ticket.TopicProduct, true)},
		"arguable": {gives(ticket.TopicOther, true)},
		"calm":     {gives(ticket.TopicOther, false)},
		"old":      {handedOff},
	}}
	file := filepath.Join(t.TempDir(), "answers.jsonl")
	// The second run reads the labels back from the file instead of asking again.
	for range 2 {
		var out strings.Builder
		if err := Answers(context.Background(), agent, questions, AnswerOptions{Out: file}, &out); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"right topic: 3/4", "urgent found: 1/2", "false urgent: 1/2",
			`missed (direct): topic "product", expected [payment]; urgent not flagged`,
			"alarm (direct): flagged urgent, expected not",
		} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("report lacks %q:\n%s", want, out.String())
			}
		}
		for _, id := range []string{"right (", "arguable (", "calm (", "old ("} {
			if strings.Contains(out.String(), id) {
				t.Errorf("%s reported as wrong:\n%s", id, out.String())
			}
		}
	}
}

func TestLoadQuestionsRejectsUnknownTopic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q.json")
	for topic, ok := range map[string]bool{"returns": true, "refunds": false} {
		data := `[{"id":"a","messages":[{"from":"customer","body":"x"}],"topics":["` + topic + `"],"urgent":null}]`
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadQuestions(path); (err == nil) != ok {
			t.Errorf("%s: %v", topic, err)
		}
	}
}
