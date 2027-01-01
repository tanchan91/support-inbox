//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"support-inbox/backend/internal/knowledge"
	"support-inbox/backend/migrations"
)

// topicEmbedder stands in for the model: texts about the same topic get the same vector.
type topicEmbedder struct{ down atomic.Bool }

func (e *topicEmbedder) Model() string { return "topics" }

func (e *topicEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if e.down.Load() {
		return nil, errors.New("connection refused")
	}
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, 1024)
		v[0] = 0.01
		for j, words := range [][]string{{"ship", "giao"}, {"đổi", "hoàn lại"}, {"thanh toán", "chuyển khoản"}} {
			for _, word := range words {
				if strings.Contains(strings.ToLower(text), word) {
					v[j+1] = 1
				}
			}
		}
		vectors[i] = v
	}
	return vectors, nil
}

func document(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

func documents() fstest.MapFS {
	return fstest.MapFS{
		"giao-hang.md": document("# Giao hàng\n## Thời gian\nShip nội thành bao lâu: 1 ngày.\n## Phí\nPhí giao là 30.000đ."),
		"doi-tra.md":   document("# Đổi trả\n## Điều kiện\nĐược đổi trong 7 ngày."),
	}
}

// newKnowledge migrates an own schema. public is not on its search_path, which also checks
// that nothing relies on finding the extensions there.
func newKnowledge(t *testing.T) (*pgxpool.Pool, *knowledge.Store, *topicEmbedder) {
	t.Helper()
	t.Parallel()
	ctx := context.Background()
	name := "it_" + strings.ToLower(rand.Text()[:12])
	cfg, err := pgxpool.ParseConfig(env(t, "TEST_DATABASE_URL"))
	must(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	cfg.MaxConns = 3
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	schema := pgx.Identifier{name}.Sanitize()
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(t, err)
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
		pool.Close()
	})
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() }) // runs before the schema is dropped
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	must(t, err)
	// Up, down and up again: the down step must leave nothing that blocks the next one.
	_, err = provider.UpTo(ctx, 3)
	must(t, err)
	_, err = provider.DownTo(ctx, 2)
	must(t, err)
	_, err = provider.Up(ctx)
	must(t, err)
	embedder := &topicEmbedder{}
	return pool, knowledge.New(pool, embedder, logger), embedder
}

func ids(chunks []knowledge.Chunk) []string {
	out := make([]string, len(chunks))
	for i, c := range chunks {
		out[i] = c.ID
	}
	return out
}

// rows maps chunk id to the row version and whether it has an embedding.
func rows(t *testing.T, pool *pgxpool.Pool) (versions map[string]string, embedded []string) {
	t.Helper()
	r, err := pool.Query(context.Background(), `SELECT id, xmin::text, embedding IS NOT NULL FROM kb_chunks ORDER BY id`)
	must(t, err)
	versions = map[string]string{}
	var id, version string
	var has bool
	_, err = pgx.ForEachRow(r, []any{&id, &version, &has}, func() error {
		versions[id] = version
		if has {
			embedded = append(embedded, id)
		}
		return nil
	})
	must(t, err)
	return versions, embedded
}

func TestKnowledgeSync(t *testing.T) {
	pool, store, _ := newKnowledge(t)
	ctx := context.Background()
	must(t, store.Sync(ctx, documents()))
	must(t, store.EmbedPending(ctx))
	before, embedded := rows(t, pool)
	all := []string{"doi-tra#1", "giao-hang#1", "giao-hang#2"}
	if !slices.Equal(embedded, all) {
		t.Fatalf("embedded %v", embedded)
	}

	must(t, store.Sync(ctx, documents()))
	again, embedded := rows(t, pool)
	for _, id := range all {
		if again[id] != before[id] {
			t.Errorf("%s was rewritten by a sync without changes", id)
		}
	}
	if !slices.Equal(embedded, all) {
		t.Fatalf("embedded %v", embedded)
	}

	changed := documents()
	changed["giao-hang.md"] = document("# Giao hàng\n## Thời gian\nShip nội thành bao lâu: 2 ngày.")
	must(t, store.Sync(ctx, changed))
	after, embedded := rows(t, pool)
	if len(after) != 2 || after["doi-tra#1"] != before["doi-tra#1"] || after["giao-hang#2"] != "" {
		t.Fatalf("rows %v, before %v", after, before)
	}
	if !slices.Equal(embedded, []string{"doi-tra#1"}) {
		t.Fatalf("a changed chunk must lose its embedding, got %v", embedded)
	}
	found, err := store.SearchMode(ctx, knowledge.ModeKeyword, "2 ngay", 1)
	must(t, err)
	if len(found) != 1 || !strings.Contains(found[0].Body, "2 ngày") {
		t.Fatalf("got %v", found)
	}

	if err := store.Sync(ctx, fstest.MapFS{}); err == nil {
		t.Fatal("an empty directory deleted the documents")
	}
}

func TestKnowledgeSearch(t *testing.T) {
	_, store, embedder := newKnowledge(t)
	ctx := context.Background()
	must(t, store.Sync(ctx, documents()))

	search := func(mode knowledge.Mode, query string) []string {
		t.Helper()
		found, err := store.SearchMode(ctx, mode, query, 5)
		must(t, err)
		return ids(found)
	}
	// Not embedded yet: hybrid still answers from keywords, accented or not.
	for _, query := range []string{"phí", "phi"} {
		if got := search(knowledge.ModeHybrid, query); !slices.Equal(got, []string{"giao-hang#2"}) {
			t.Fatalf("before embedding, %q: %v", query, got)
		}
	}

	backfill, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		store.Backfill(backfill)
	}()
	eventually(t, func() bool { return len(search(knowledge.ModeVector, "ship")) == 3 })
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Backfill did not stop")
	}

	// Without accents, and with only some of the words present.
	if got := search(knowledge.ModeKeyword, "SHIP bao lau vay shop?"); len(got) == 0 || got[0] != "giao-hang#1" {
		t.Fatalf("no accents: %v", got)
	}
	// Decomposed accents, as some keyboards send them.
	if got := search(knowledge.ModeKeyword, "phi\u0301"); !slices.Equal(got, []string{"giao-hang#2"}) {
		t.Fatalf("decomposed: %v", got)
	}
	for _, query := range []string{"", "?!", `' & | ! ( ) : * \`} {
		if got := search(knowledge.ModeKeyword, query); len(got) != 0 {
			t.Fatalf("%q: %v", query, got)
		}
	}
	// No word in common, only the meaning.
	if got := search(knowledge.ModeVector, "hoàn lại"); got[0] != "doi-tra#1" {
		t.Fatalf("vector: %v", got)
	}
	// A word that few chunks have outweighs words that most have: "giao" is in two chunks
	// and "đổi" in one.
	if got := search(knowledge.ModeKeyword, "giao giao doi"); got[0] != "doi-tra#1" {
		t.Fatalf("rare word: %v", got)
	}
	// Each word is in one chunk, but only one chunk has two of them next to each other.
	if got := search(knowledge.ModeKeyword, "7 phi giao"); got[0] != "giao-hang#2" {
		t.Fatalf("word pair: %v", got)
	}
	// With accents only the meaning counts: this text is about payment, whatever words it shares.
	if got, want := search(knowledge.ModeHybrid, "chuyển khoản phí"), search(knowledge.ModeVector, "chuyển khoản phí"); !slices.Equal(got, want) {
		t.Fatalf("accented: %v, vector %v", got, want)
	}
	// Without accents keywords lead and vector results alternate with them.
	keyword, vector := search(knowledge.ModeKeyword, "phi"), search(knowledge.ModeVector, "phi")
	if got := search(knowledge.ModeHybrid, "phi"); len(got) != 3 || got[0] != keyword[0] || got[1] != vector[0] {
		t.Fatalf("unaccented: %v, keyword %v, vector %v", got, keyword, vector)
	}

	found, err := store.Search(ctx, "hoàn lại", 1)
	must(t, err)
	if !slices.Equal(ids(found), []string{"doi-tra#1"}) || found[0].Title != "Đổi trả" || found[0].Heading != "Điều kiện" {
		t.Fatalf("hybrid: %+v", found)
	}

	embedder.down.Store(true)
	found, err = store.Search(ctx, "phi giao", 5)
	must(t, err)
	if len(found) == 0 || found[0].ID != "giao-hang#2" {
		t.Fatalf("fallback: %v", found)
	}
	for _, mode := range []knowledge.Mode{knowledge.ModeVector, knowledge.ModeHybrid} {
		if _, err := store.SearchMode(ctx, mode, "phi", 5); err == nil {
			t.Errorf("%s hid that the query was not embedded", mode)
		}
	}
}
