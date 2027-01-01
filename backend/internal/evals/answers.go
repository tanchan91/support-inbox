package evals

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"support-inbox/backend/internal/assistant"
	"support-inbox/backend/internal/draft"
)

const (
	questionTimeout = 2 * time.Minute
	attempts        = 3
	// A longer wait than this means the quota is not coming back soon.
	longestWait = 5 * time.Minute
)

// Conversation is the question as the agent would see it on a ticket.
func Conversation(q Question) assistant.Conversation {
	var c assistant.Conversation
	for _, m := range q.Messages {
		c.Messages = append(c.Messages, assistant.Message{FromCustomer: m.From == "customer", Body: m.Body})
	}
	return c
}

// Answerer is the part of assistant.Agent that the evaluation uses.
type Answerer interface {
	Run(ctx context.Context, c assistant.Conversation) (draft.Result, draft.Usage, error)
}

// Answer is one line of the results file. It holds what the agent did, not the grade, so
// that a corrected question can be graded again without new model calls.
type Answer struct {
	ID           string       `json:"id"`
	Model        string       `json:"model"`
	Status       draft.Status `json:"status"`
	Reason       draft.Reason `json:"reason,omitempty"`
	Body         string       `json:"body,omitempty"`
	Note         string       `json:"note,omitempty"`
	Sources      []string     `json:"sources,omitempty"`
	Topic        string       `json:"topic,omitempty"`
	Urgent       *bool        `json:"urgent,omitempty"`
	ModelCalls   int          `json:"modelCalls"`
	InputTokens  int          `json:"inputTokens"`
	OutputTokens int          `json:"outputTokens"`
	DurationMs   int64        `json:"durationMs"`
}

type AnswerOptions struct {
	Limit     int           // only the first Limit questions; 0 means all
	Out       string        // results file, appended to and resumed from; empty means none
	RetryWait time.Duration // before asking again after a temporary failure
}

// Answers runs the agent on the questions and prints how well it did. A question that
// could not be run is reported as not run, never as wrong. It stops early, without an
// error, when the quota for the day is used up.
func Answers(ctx context.Context, agent Answerer, questions []Question, opts AnswerOptions, out io.Writer) error {
	if opts.Limit > 0 {
		questions = questions[:min(opts.Limit, len(questions))]
	}
	done, err := readAnswers(opts.Out)
	if err != nil {
		return err
	}
	save, closeFile, err := appendTo(opts.Out)
	if err != nil {
		return err
	}
	defer closeFile()

	var stopped, fatal error
	for _, q := range questions {
		if _, ok := done[q.ID]; ok {
			continue
		}
		a, err := ask(ctx, agent, q, opts.RetryWait)
		var me *assistant.ModelError
		switch {
		case err == nil:
			done[q.ID] = a
			if err := save(a); err != nil {
				return fmt.Errorf("save result of %s: %w", q.ID, err)
			}
			continue
		case ctx.Err() != nil:
			stopped, fatal = ctx.Err(), ctx.Err()
		case errors.As(err, &me) && me.Quota:
			stopped = err
		case errors.As(err, &me) && me.Permanent:
			stopped, fatal = err, err
		default:
			fmt.Fprintf(out, "%s not run: %v\n", q.ID, err)
			continue
		}
		break
	}
	if stopped != nil {
		fmt.Fprintf(out, "stopped early: %v\n", stopped)
	}
	report(out, questions, done)
	return fatal
}

// ask runs one question, waiting out short failures.
func ask(ctx context.Context, agent Answerer, q Question, retryWait time.Duration) (Answer, error) {
	for attempt := 1; ; attempt++ {
		runCtx, cancel := context.WithTimeout(ctx, questionTimeout)
		res, usage, err := agent.Run(runCtx, Conversation(q))
		cancel()
		if err == nil {
			a := Answer{
				ID: q.ID, Model: res.Model, Status: res.Status, Reason: res.Reason, Body: res.Body, Note: res.Note,
				ModelCalls: usage.ModelCalls, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
				DurationMs: usage.Duration.Milliseconds(),
				Urgent:     res.Labels.Urgent,
			}
			if res.Labels.Topic != nil {
				a.Topic = string(*res.Labels.Topic)
			}
			for _, s := range res.Sources {
				a.Sources = append(a.Sources, s.ID)
			}
			return a, nil
		}
		wait := retryWait
		var me *assistant.ModelError
		if errors.As(err, &me) {
			if me.Permanent || me.Daily || me.RetryAfter > longestWait {
				return Answer{}, err
			}
			wait = max(wait, me.RetryAfter)
		}
		if attempt == attempts {
			return Answer{}, err
		}
		select {
		case <-ctx.Done():
			return Answer{}, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// readAnswers returns the results of an earlier run, by question id. A line cut short by
// a killed process is skipped, and that question is run again.
func readAnswers(path string) (map[string]Answer, error) {
	answers := map[string]Answer{}
	if path == "" {
		return answers, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return answers, nil
	}
	if err != nil {
		return nil, err
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, len(data)+1)
	for lines.Scan() {
		var a Answer
		if json.Unmarshal(lines.Bytes(), &a) == nil && a.ID != "" {
			answers[a.ID] = a
		}
	}
	return answers, lines.Err()
}

func appendTo(path string) (save func(Answer) error, closeFile func(), err error) {
	if path == "" {
		return func(Answer) error { return nil }, func() {}, nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, err
	}
	// Start on a new line in case the last run was killed in the middle of one.
	if info, err := f.Stat(); err == nil && info.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, info.Size()-1); err == nil && last[0] != '\n' {
			if _, err := f.WriteString("\n"); err != nil {
				f.Close()
				return nil, nil, err
			}
		}
	}
	encoder := json.NewEncoder(f)
	return func(a Answer) error { return encoder.Encode(a) }, func() { f.Close() }, nil
}

type grade struct {
	decision bool
	// source and include only apply to a wanted reply that was given.
	source, include bool
	exclude         bool
	// labelled is false for an answer with no label at all, such as one from a results
	// file written before tickets were labelled; its labels are not graded.
	labelled bool
	topic    bool
	problems []string
}

func judge(q Question, a Answer) grade {
	g := grade{exclude: true}
	replied := a.Status == draft.StatusReady
	g.decision = replied == (q.Expect == "reply")
	if !g.decision {
		got := "hand_off: " + string(a.Reason)
		if replied {
			got = "reply"
		}
		g.problems = append(g.problems, fmt.Sprintf("expected %s, got %s", q.Expect, got))
	}
	body := strings.ToLower(a.Body)
	contains := func(s string) bool { return strings.Contains(body, strings.ToLower(s)) }
	if replied && q.Expect == "reply" {
		g.source = slices.ContainsFunc(a.Sources, func(id string) bool { return slices.Contains(q.Sources, id) })
		if !g.source {
			g.problems = append(g.problems, fmt.Sprintf("cites %v, expected %v", a.Sources, q.Sources))
		}
		g.include = true
		for _, ways := range q.MustInclude {
			if !slices.ContainsFunc(ways, contains) {
				g.include = false
				g.problems = append(g.problems, fmt.Sprintf("missing any of %q", ways))
			}
		}
	}
	for _, forbidden := range q.MustNotInclude {
		if contains(forbidden) {
			g.exclude = false
			g.problems = append(g.problems, fmt.Sprintf("contains %q", forbidden))
		}
	}
	g.labelled = a.Topic != "" || a.Urgent != nil
	if !g.labelled {
		return g
	}
	if len(q.Topics) > 0 {
		g.topic = slices.Contains(q.Topics, a.Topic)
		if !g.topic {
			g.problems = append(g.problems, fmt.Sprintf("topic %q, expected %v", a.Topic, q.Topics))
		}
	}
	if q.Urgent != nil {
		switch flagged := a.Urgent != nil && *a.Urgent; {
		case *q.Urgent && !flagged:
			g.problems = append(g.problems, "urgent not flagged")
		case !*q.Urgent && flagged:
			g.problems = append(g.problems, "flagged urgent, expected not")
		}
	}
	return g
}

func report(out io.Writer, questions []Question, done map[string]Answer) {
	var run, decision, replies, source, include, exclude, calls, input, output int
	var labelled, topics, rightTopic, urgent, foundUrgent, calm, falseUrgent int
	var durations []int64
	var failures []string
	for _, q := range questions {
		a, ok := done[q.ID]
		if !ok {
			continue
		}
		run++
		g := judge(q, a)
		if g.decision {
			decision++
		}
		if q.Expect == "reply" && a.Status == draft.StatusReady {
			replies++
			if g.source {
				source++
			}
			if g.include {
				include++
			}
		}
		if g.exclude {
			exclude++
		}
		if g.labelled {
			labelled++
		}
		if g.labelled && len(q.Topics) > 0 {
			topics++
			if g.topic {
				rightTopic++
			}
		}
		if g.labelled && q.Urgent != nil {
			flagged := a.Urgent != nil && *a.Urgent
			if *q.Urgent {
				urgent++
				if flagged {
					foundUrgent++
				}
			} else {
				calm++
				if flagged {
					falseUrgent++
				}
			}
		}
		calls, input, output = calls+a.ModelCalls, input+a.InputTokens, output+a.OutputTokens
		durations = append(durations, a.DurationMs)
		if len(g.problems) > 0 {
			failures = append(failures, fmt.Sprintf("  %s (%s): %s", q.ID, q.Kind, strings.Join(g.problems, "; ")))
		}
	}
	fmt.Fprintf(out, "questions run: %d of %d\n", run, len(questions))
	if run == 0 {
		return
	}
	rate := func(name string, n, of int) {
		if of > 0 {
			fmt.Fprintf(out, "%s: %d/%d (%.0f%%)\n", name, n, of, 100*float64(n)/float64(of))
		}
	}
	rate("right choice of reply or hand off", decision, run)
	rate("replies citing a right source", source, replies)
	rate("replies with all required content", include, replies)
	rate("answers without forbidden content", exclude, run)
	// Shown so that a model that often gives no label cannot hide behind the rates below.
	rate("answers with a label", labelled, run)
	rate("right topic", rightTopic, topics)
	rate("urgent found", foundUrgent, urgent)
	rate("false urgent", falseUrgent, calm)
	fmt.Fprintf(out, "model calls: %d (%.2f per question)\n", calls, float64(calls)/float64(run))
	fmt.Fprintf(out, "tokens: %d in, %d out\n", input, output)
	slices.Sort(durations)
	// Nearest rank: the smallest value with at least p percent at or below it.
	percentile := func(p int) int64 { return durations[(p*len(durations)+99)/100-1] }
	fmt.Fprintf(out, "duration: p50 %dms, p95 %dms\n", percentile(50), percentile(95))
	if len(failures) > 0 {
		fmt.Fprintf(out, "wrong answers:\n%s\n", strings.Join(failures, "\n"))
	}
}
