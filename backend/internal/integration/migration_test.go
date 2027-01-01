//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/ticket"
	"support-inbox/backend/migrations"
)

// Migration 00002 must work on a database that already has tickets, both ways.
func TestMigrationCustomerRef(t *testing.T) {
	t.Parallel()
	databaseURL := env(t, "TEST_DATABASE_URL")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := "it_" + strings.ToLower(rand.Text()[:12])

	cfg, err := pgxpool.ParseConfig(databaseURL)
	must(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	cfg.MaxConns = 2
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

	exec := func(sql string) {
		t.Helper()
		_, err := pool.Exec(ctx, sql)
		must(t, err)
	}
	_, err = provider.UpTo(ctx, 1)
	must(t, err)
	exec(`INSERT INTO tickets (channel, customer_email, customer_name, subject, status) VALUES
		('web', 'a@example.com', 'A', 's', 'closed'),
		('web', 'a@example.com', 'A', 's', 'open'),
		('email', 'a@example.com', 'A', 's', 'pending')`)

	must(t, database.Migrate(ctx, pool))
	var wrong int
	must(t, pool.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE customer_ref <> customer_email`).Scan(&wrong))
	if wrong != 0 {
		t.Fatalf("%d rows not backfilled", wrong)
	}
	// The new rule: one active ticket per ref, whatever the email.
	repo := ticket.NewRepo(pool)
	in := ticket.Inbound{Channel: "web", CustomerRef: "chat:1", CustomerEmail: "a@example.com", CustomerName: "A", Subject: "s", At: time.Now()}
	chat, err := repo.UpsertActive(ctx, in)
	must(t, err)
	again, err := repo.UpsertActive(ctx, in)
	must(t, err)
	if chat.ID != again.ID {
		t.Fatalf("two tickets for one ref: %d %d", chat.ID, again.ID)
	}

	// Going down with two active tickets for one email: the older one is closed.
	_, err = provider.DownTo(ctx, 1)
	must(t, err)
	var open, closed int
	must(t, pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status <> 'closed'), count(*) FILTER (WHERE status = 'closed')
		FROM tickets WHERE channel = 'web'`).Scan(&open, &closed))
	if open != 1 || closed != 2 {
		t.Fatalf("after down: %d active, %d closed", open, closed)
	}
	must(t, database.Migrate(ctx, pool))
}
