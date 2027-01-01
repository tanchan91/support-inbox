package evals

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"support-inbox/backend/internal/knowledge"
)

type fakeSearcher map[string][]string

func (f fakeSearcher) SearchMode(_ context.Context, _ knowledge.Mode, query string, _ int) ([]knowledge.Chunk, error) {
	var chunks []knowledge.Chunk
	for _, id := range f[query] {
		chunks = append(chunks, knowledge.Chunk{ID: id})
	}
	return chunks, nil
}

func TestRetrieval(t *testing.T) {
	questions := []Question{
		{ID: "first", Kind: "direct", Sources: []string{"a#1"}},
		{ID: "second", Kind: "paraphrase", Sources: []string{"b#1", "b#2"}},
		{ID: "ignored", Kind: "unanswerable"},
	}
	store := fakeSearcher{"first": {"a#1"}, "second": {"x#1", "b#1"}}
	var out strings.Builder
	err := Retrieval(context.Background(), store, questions, func(q Question) string { return q.ID }, &out)
	if err != nil {
		t.Fatal(err)
	}
	// Columns: questions, recall@1, @3, @5, MRR.
	got := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{
		"keyword all 2 0.50 0.75 0.75 0.75",
		"keyword paraphrase 1 0.00 0.50 0.50 0.50",
		"vector direct 1 1.00 1.00 1.00 1.00",
		"hybrid all 2",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(got, "unanswerable") {
		t.Error("a question without sources was counted")
	}

	// Vector search returns nothing only when there are no embeddings.
	err = Retrieval(context.Background(), fakeSearcher{}, questions, func(q Question) string { return q.ID }, &out)
	if err == nil {
		t.Fatal("missing embeddings were not reported")
	}
}

func TestLoadQuestions(t *testing.T) {
	load := func(content string) ([]Question, error) {
		path := filepath.Join(t.TempDir(), "q.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadQuestions(path)
	}
	questions, err := load(`[{"id":"1","kind":"direct","messages":[{"from":"customer","body":"?"}],"mustInclude":[["a","b"]]}]`)
	if err != nil || len(questions) != 1 || questions[0].MustInclude[0][1] != "b" {
		t.Fatalf("got %v, %v", questions, err)
	}
	for name, content := range map[string]string{
		"unknown field": `[{"id":"1","messages":[{}],"mustContain":[]}]`,
		"no messages":   `[{"id":"1"}]`,
		"duplicate id":  `[{"id":"1","messages":[{}]},{"id":"1","messages":[{}]}]`,
	} {
		if _, err := load(content); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
