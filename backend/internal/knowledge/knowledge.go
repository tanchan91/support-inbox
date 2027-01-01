// Package knowledge keeps the shop's documents in PostgreSQL and searches them, see
// docs/ai.md.
package knowledge

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Chunk is one searchable piece of a document.
type Chunk struct {
	ID      string
	Title   string
	Heading string
	Body    string
}

// Embedder turns texts into vectors, one per text and in the same order.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Model() string
}

type Store struct {
	pool     *pgxpool.Pool
	embedder Embedder
	logger   *slog.Logger
}

func New(pool *pgxpool.Pool, embedder Embedder, logger *slog.Logger) *Store {
	return &Store{pool: pool, embedder: embedder, logger: logger}
}
