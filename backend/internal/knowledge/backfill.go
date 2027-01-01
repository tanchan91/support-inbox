package knowledge

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	batchSize  = 16
	retryDelay = 10 * time.Second
	idleDelay  = 30 * time.Second
)

// Backfill keeps computing missing embeddings and blocks until ctx is done. A failure is
// retried: Ollama may still be downloading the model, or not be running at all.
func (s *Store) Backfill(ctx context.Context) {
	failing := false
	for ctx.Err() == nil {
		delay := idleDelay
		if err := s.EmbedPending(ctx); err != nil && ctx.Err() == nil {
			// Warn once per outage; without the ai profile this fails forever.
			level := slog.LevelWarn
			if failing {
				level = slog.LevelDebug
			}
			s.logger.Log(ctx, level, "compute embeddings, will retry", "error", err)
			failing, delay = true, retryDelay
		} else {
			failing = false
		}
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}
}

type pendingChunk struct {
	Chunk
	hash string
}

// EmbedPending computes every embedding that is missing or from another model, then
// returns. The evaluation uses it to start from a complete index.
func (s *Store) EmbedPending(ctx context.Context) error {
	for {
		rows, err := s.pool.Query(ctx, `
			SELECT id, title, heading, body, content_hash FROM kb_chunks
			WHERE embedding IS NULL OR embedding_model IS DISTINCT FROM $1
			ORDER BY id LIMIT $2`, s.embedder.Model(), batchSize)
		if err != nil {
			return fmt.Errorf("find chunks: %w", err)
		}
		chunks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c pendingChunk, err error) {
			err = row.Scan(&c.ID, &c.Title, &c.Heading, &c.Body, &c.hash)
			return c, err
		})
		if err != nil {
			return fmt.Errorf("find chunks: %w", err)
		}
		if len(chunks) == 0 {
			return nil
		}
		texts := make([]string, len(chunks))
		for i, c := range chunks {
			texts[i] = c.Title + "\n" + c.Heading + "\n\n" + c.Body
		}
		vectors, err := s.embed(ctx, texts)
		if err != nil {
			return err
		}
		for i, c := range chunks {
			// The hash condition keeps a vector of the old text off a chunk that changed meanwhile.
			if _, err := s.pool.Exec(ctx, `
				UPDATE kb_chunks SET embedding = $3::public.vector, embedding_model = $4
				WHERE id = $1 AND content_hash = $2`,
				c.ID, c.hash, vectors[i], s.embedder.Model()); err != nil {
				return fmt.Errorf("save embedding of %s: %w", c.ID, err)
			}
		}
		s.logger.Info("embeddings computed", "chunks", len(chunks))
	}
}

// embed returns the vectors in pgvector's text form, such as [0.1,0.2].
func (s *Store) embed(ctx context.Context, texts []string) ([]string, error) {
	vectors, err := s.embedder.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("embed: %w", err)
	}
	if len(vectors) != len(texts) {
		return nil, fmt.Errorf("embed: got %d vectors for %d texts", len(vectors), len(texts))
	}
	literals := make([]string, len(vectors))
	for i, v := range vectors {
		parts := make([]string, len(v))
		for j, x := range v {
			parts[j] = strconv.FormatFloat(float64(x), 'g', -1, 32)
		}
		literals[i] = "[" + strings.Join(parts, ",") + "]"
	}
	return literals, nil
}
