// Package evals measures the quality of search and drafts against a fixed set of
// questions, see docs/ai.md.
package evals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"text/tabwriter"

	"support-inbox/backend/internal/knowledge"
	"support-inbox/backend/internal/ticket"
)

type Message struct {
	From string `json:"from"` // customer or agent
	Body string `json:"body"`
}

// Question is one entry of evals/questions.json.
type Question struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Messages       []Message  `json:"messages"`
	Expect         string     `json:"expect"`  // reply or hand_off
	Sources        []string   `json:"sources"` // chunks that hold the answer
	MustInclude    [][]string `json:"mustInclude"`
	MustNotInclude []string   `json:"mustNotInclude"`
	Topics         []string   `json:"topics"` // the acceptable ones
	Urgent         *bool      `json:"urgent"` // null: arguable, not graded
}

func LoadQuestions(path string) ([]Question, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var questions []Question
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields() // a misspelled field would silently weaken a check
	if err := dec.Decode(&questions); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for i, q := range questions {
		if q.ID == "" || seen[q.ID] || len(q.Messages) == 0 {
			return nil, fmt.Errorf("%s: question %d needs a unique id and messages", path, i+1)
		}
		seen[q.ID] = true
		for _, topic := range q.Topics {
			if !slices.Contains(ticket.Topics, ticket.Topic(topic)) {
				return nil, fmt.Errorf("%s: question %s has unknown topic %q", path, q.ID, topic)
			}
		}
	}
	return questions, nil
}

// Searcher is the part of knowledge.Store that the evaluation uses.
type Searcher interface {
	SearchMode(ctx context.Context, mode knowledge.Mode, query string, limit int) ([]knowledge.Chunk, error)
}

// depth is the deepest rank that is measured.
const depth = 5

// scores are sums over questions.
type scores struct {
	questions                      int
	recall1, recall3, recall5, mrr float64
}

func (s *scores) add(sources []string, found []knowledge.Chunk) {
	recall := func(k int) float64 {
		n := 0
		for _, source := range sources {
			if slices.ContainsFunc(found[:min(k, len(found))], func(c knowledge.Chunk) bool { return c.ID == source }) {
				n++
			}
		}
		return float64(n) / float64(len(sources))
	}
	s.questions++
	s.recall1 += recall(1)
	s.recall3 += recall(3)
	s.recall5 += recall(depth)
	if first := slices.IndexFunc(found, func(c knowledge.Chunk) bool { return slices.Contains(sources, c.ID) }); first >= 0 {
		s.mrr += 1 / float64(first+1)
	}
}

// Retrieval prints recall@1, @3, @5 and MRR of every search mode, in total and by kind of
// question. queryOf builds the search text the same way the agent does.
func Retrieval(ctx context.Context, store Searcher, questions []Question, queryOf func(Question) string, out io.Writer) error {
	questions = slices.DeleteFunc(slices.Clone(questions), func(q Question) bool { return len(q.Sources) == 0 })
	if len(questions) == 0 {
		return errors.New("no question has sources")
	}
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "mode\tkind\tquestions\trecall@1\trecall@3\trecall@5\tMRR")
	for _, mode := range []knowledge.Mode{knowledge.ModeKeyword, knowledge.ModeVector, knowledge.ModeHybrid} {
		var total scores
		kinds := map[string]*scores{}
		for _, q := range questions {
			found, err := store.SearchMode(ctx, mode, queryOf(q), depth)
			if err != nil {
				return fmt.Errorf("%s search for question %s: %w", mode, q.ID, err)
			}
			// A vector search returns chunks for any query, unless none is embedded yet.
			if mode == knowledge.ModeVector && len(found) == 0 {
				return errors.New("no chunk has an embedding, so vector search cannot be measured")
			}
			if kinds[q.Kind] == nil {
				kinds[q.Kind] = &scores{}
			}
			total.add(q.Sources, found)
			kinds[q.Kind].add(q.Sources, found)
		}
		row := func(kind string, s scores) {
			n := float64(s.questions)
			fmt.Fprintf(table, "%s\t%s\t%d\t%.2f\t%.2f\t%.2f\t%.2f\n",
				mode, kind, s.questions, s.recall1/n, s.recall3/n, s.recall5/n, s.mrr/n)
		}
		row("all", total)
		for _, kind := range slices.Sorted(maps.Keys(kinds)) {
			row(kind, *kinds[kind])
		}
	}
	return table.Flush()
}
