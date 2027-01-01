package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
)

// Sync makes kb_chunks match the documents. A changed chunk loses its embedding, which
// Backfill then computes again.
func (s *Store) Sync(ctx context.Context, files fs.FS) error {
	chunks, err := load(files)
	if err != nil {
		return fmt.Errorf("read documents: %w", err)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Several processes may start at once, possibly with different documents during a
		// rollout; each must see the table either before or after another one's sync.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('kb_chunks:' || current_schema()))`); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		ids := make([]string, len(chunks))
		for i, c := range chunks {
			ids[i] = c.ID
			if _, err := tx.Exec(ctx, `
				INSERT INTO kb_chunks (id, title, heading, body, content_hash)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (id) DO UPDATE SET
					title = EXCLUDED.title, heading = EXCLUDED.heading, body = EXCLUDED.body,
					content_hash = EXCLUDED.content_hash, embedding = NULL, embedding_model = NULL
				WHERE kb_chunks.content_hash <> EXCLUDED.content_hash`,
				c.ID, c.Title, c.Heading, c.Body, hash(c)); err != nil {
				return fmt.Errorf("save chunk %s: %w", c.ID, err)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM kb_chunks WHERE id <> ALL($1)`, ids); err != nil {
			return fmt.Errorf("delete old chunks: %w", err)
		}
		return nil
	})
}

func hash(c Chunk) string {
	sum := sha256.Sum256([]byte(c.Title + "\x00" + c.Heading + "\x00" + c.Body))
	return hex.EncodeToString(sum[:])
}
