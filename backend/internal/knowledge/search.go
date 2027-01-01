package knowledge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Mode selects how SearchMode ranks chunks.
type Mode string

const (
	ModeKeyword Mode = "keyword"
	ModeVector  Mode = "vector"
	ModeHybrid  Mode = "hybrid"
)

// queryEmbedTimeout keeps a hung Ollama from using up the caller's whole deadline before
// the keyword fallback can run.
const queryEmbedTimeout = 10 * time.Second

// errEmbed marks the failures that Search can work around.
var errEmbed = errors.New("embed query")

// Search uses both meaning and keywords as ModeHybrid does, or keywords alone when the
// query cannot be embedded.
func (s *Store) Search(ctx context.Context, query string, limit int) ([]Chunk, error) {
	chunks, err := s.SearchMode(ctx, ModeHybrid, query, limit)
	if errors.Is(err, errEmbed) && ctx.Err() == nil {
		s.logger.Warn("search by keyword only", "error", err)
		return s.SearchMode(ctx, ModeKeyword, query, limit)
	}
	return chunks, err
}

// SearchMode never falls back on failure, so that the evaluation measures the mode it
// asked for.
func (s *Store) SearchMode(ctx context.Context, mode Mode, query string, limit int) ([]Chunk, error) {
	switch mode {
	case ModeKeyword:
		return s.byKeyword(ctx, query, limit)
	case ModeVector:
		return s.byVector(ctx, query, limit)
	case ModeHybrid:
		return s.hybrid(ctx, query, limit)
	}
	return nil, fmt.Errorf("unknown search mode %q", mode)
}

// hybrid picks the ranking by how the query is written instead of merging scores. On
// accented text keyword matches only pushed good vector hits down. Without accents the
// model reads Vietnamese poorly, so keywords lead; vector results still alternate with
// them, because English has no accents either and shares no words with the documents.
func (s *Store) hybrid(ctx context.Context, query string, limit int) ([]Chunk, error) {
	vector, err := s.byVector(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	// An empty result means nothing is embedded yet.
	if hasAccents(query) && len(vector) > 0 {
		return vector, nil
	}
	keyword, err := s.byKeyword(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	return interleave(limit, keyword, vector), nil
}

// hasAccents reports whether any letter is beyond plain ASCII, whether the accent is part
// of the letter or a combining mark after it.
func hasAccents(text string) bool {
	for _, r := range text {
		if r > unicode.MaxASCII && unicode.IsLetter(r) || r >= 0x0300 && r <= 0x036f {
			return true
		}
	}
	return false
}

// interleave takes from the two rankings in turn, starting with first, without repeats.
func interleave(limit int, first, second []Chunk) []Chunk {
	var merged []Chunk
	for i := range max(len(first), len(second)) {
		for _, ranking := range [][]Chunk{first, second} {
			if i < len(ranking) && len(merged) < limit && !slices.Contains(merged, ranking[i]) {
				merged = append(merged, ranking[i])
			}
		}
	}
	return merged
}

// byKeyword scores a chunk by the words and adjacent word pairs of the query that it
// contains, ignoring accents. Each weighs more the fewer chunks have it, so words found
// almost everywhere count for little without a stop word list. Pairs matter because most
// Vietnamese words are two syllables.
func (s *Store) byKeyword(ctx context.Context, query string, limit int) ([]Chunk, error) {
	return s.query(ctx, `
		WITH words AS (
			SELECT lexeme, position
			FROM unnest(to_tsvector('simple', kb_fold($1))) AS v, unnest(v.positions) AS position
		), terms AS (
			SELECT plainto_tsquery('simple', lexeme) AS term FROM words
			UNION
			SELECT phraseto_tsquery('simple', a.lexeme || ' ' || b.lexeme)
			FROM words a JOIN words b ON b.position = a.position + 1
		), weighted AS (
			SELECT term, ln(1 + (SELECT count(*) FROM kb_chunks)::float8 / found) AS weight
			FROM terms, LATERAL (SELECT count(*) AS found FROM kb_chunks WHERE search @@ term) AS f
			WHERE found > 0
		)
		SELECT id, title, heading, body
		FROM kb_chunks JOIN weighted ON search @@ term
		GROUP BY id
		ORDER BY sum(weight) DESC, id
		LIMIT $2`, query, limit)
}

// byVector ranks by cosine distance. It scans the whole table, which is exact and fast
// enough for a few hundred chunks.
func (s *Store) byVector(ctx context.Context, query string, limit int) ([]Chunk, error) {
	embedCtx, cancel := context.WithTimeout(ctx, queryEmbedTimeout)
	defer cancel()
	vectors, err := s.embed(embedCtx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errEmbed, err)
	}
	return s.query(ctx, `
		SELECT id, title, heading, body FROM kb_chunks
		WHERE embedding IS NOT NULL AND embedding_model = $3
		ORDER BY embedding OPERATOR(public.<=>) $1::public.vector, id
		LIMIT $2`, vectors[0], limit, s.embedder.Model())
}

func (s *Store) query(ctx context.Context, sql string, args ...any) ([]Chunk, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	chunks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Chunk])
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return chunks, nil
}
