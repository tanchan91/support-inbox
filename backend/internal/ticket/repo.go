package ticket

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const columns = `id, channel, customer_email, customer_name, subject, status,
	last_message_preview, last_message_at, created_at, customer_ref, topic, topic_by, urgent, urgent_by`

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// UpsertActive adds a customer message to the ticket that is not closed, or creates a
// new ticket. It is a single statement, so two messages arriving at once cannot create
// two tickets. An existing ticket keeps its subject and customer name.
func (r *Repo) UpsertActive(ctx context.Context, in Inbound) (Ticket, error) {
	// GREATEST and CASE: a request that arrived earlier but is written later must not
	// move the ticket back to an older message.
	return scanOne(r.pool.QueryRow(ctx, `
		INSERT INTO tickets (channel, customer_email, customer_name, subject, last_message_preview, last_message_at, created_at, customer_ref)
		VALUES ($1, $2, $3, $4, $5, $6, $6, $7)
		ON CONFLICT (channel, customer_ref) WHERE status <> 'closed'
		DO UPDATE SET
			status = 'open',
			last_message_preview = CASE WHEN EXCLUDED.last_message_at >= tickets.last_message_at
				THEN EXCLUDED.last_message_preview ELSE tickets.last_message_preview END,
			last_message_at = GREATEST(tickets.last_message_at, EXCLUDED.last_message_at)
		RETURNING `+columns,
		in.Channel, in.CustomerEmail, in.CustomerName, in.Subject, in.Preview, in.At, in.CustomerRef))
}

// MarkReplied moves the ticket to pending. The WHERE condition makes repeat calls safe:
// a late resend does not overwrite a newer message from the customer.
func (r *Repo) MarkReplied(ctx context.Context, id int64, preview string, at time.Time) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE tickets SET status = 'pending', last_message_preview = $2, last_message_at = $3
		WHERE id = $1 AND status <> 'closed' AND last_message_at <= $3`,
		id, preview, at)
	return err
}

// Reopen moves a replied ticket back to open, when the reply could not be delivered.
// A closed ticket stays closed.
func (r *Repo) Reopen(ctx context.Context, id int64) error {
	_, err := r.pool.Exec(ctx, `UPDATE tickets SET status = 'open' WHERE id = $1 AND status = 'pending'`, id)
	return err
}

// ListByCustomerRef returns the customer's tickets on one channel, newest first.
func (r *Repo) ListByCustomerRef(ctx context.Context, channel, ref string, limit int) ([]Ticket, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+columns+` FROM tickets
		WHERE channel = $1 AND customer_ref = $2 ORDER BY id DESC LIMIT $3`, channel, ref, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Ticket, error) {
		return scan(row)
	})
}

func (r *Repo) Get(ctx context.Context, id int64) (Ticket, error) {
	return scanOne(r.pool.QueryRow(ctx, `SELECT `+columns+` FROM tickets WHERE id = $1`, id))
}

// CreatedAt returns the creation time of each of these tickets; unknown ids are left out.
func (r *Repo) CreatedAt(ctx context.Context, ids []int64) (map[int64]time.Time, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, created_at FROM tickets WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	times := make(map[int64]time.Time, len(ids))
	var id int64
	var at time.Time
	_, err = pgx.ForEachRow(rows, []any{&id, &at}, func() error {
		times[id] = at
		return nil
	})
	return times, err
}

func (r *Repo) SetStatus(ctx context.Context, id int64, status Status) (Ticket, error) {
	t, err := scanOne(r.pool.QueryRow(ctx,
		`UPDATE tickets SET status = $2 WHERE id = $1 RETURNING `+columns, id, status))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "tickets_one_active_per_customer" {
		return Ticket{}, ErrOpenTicketExists
	}
	return t, err
}

// SetLabels stores the labels an agent chose; a nil one is left as it was. A given label
// becomes the agent's even when its value does not change.
func (r *Repo) SetLabels(ctx context.Context, id int64, topic *Topic, urgent *bool) (Ticket, error) {
	return scanOne(r.pool.QueryRow(ctx, `UPDATE tickets SET
			topic = COALESCE($2::text, topic),
			topic_by = CASE WHEN $2::text IS NULL THEN topic_by ELSE 'agent' END,
			urgent = COALESCE($3::boolean, urgent),
			urgent_by = CASE WHEN $3::boolean IS NULL THEN urgent_by ELSE 'agent' END
		WHERE id = $1 RETURNING `+columns, id, topic, urgent))
}

// escapeLike makes LIKE treat %, _ and \ typed by the user as ordinary characters.
var escapeLike = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace

// List returns at most limit tickets, newest first. An empty filter and a nil cursor
// mean no filtering.
func (r *Repo) List(ctx context.Context, filter Filter, cursor *Cursor, limit int) ([]Ticket, error) {
	// Only fixed column names are concatenated into the SQL; every value goes through a
	// $n parameter.
	var where []string
	var args []any
	if filter.Status != "" {
		args = append(args, filter.Status)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if filter.CustomerEmail != "" {
		args = append(args, filter.CustomerEmail)
		where = append(where, fmt.Sprintf("customer_email = $%d", len(args)))
	}
	switch filter.Topic {
	case "":
	case TopicNone:
		where = append(where, "topic IS NULL")
	default:
		args = append(args, filter.Topic)
		where = append(where, fmt.Sprintf("topic = $%d", len(args)))
	}
	if filter.Urgent != nil {
		args = append(args, *filter.Urgent)
		where = append(where, fmt.Sprintf("urgent = $%d", len(args)))
	}
	if filter.Query != "" {
		// ILIKE '%...%' needs a sequential scan; it is fast enough for the current number
		// of tickets, so there is no index yet.
		args = append(args, "%"+escapeLike(filter.Query)+"%")
		where = append(where, fmt.Sprintf(`(customer_name ILIKE $%[1]d OR customer_email ILIKE $%[1]d
			OR subject ILIKE $%[1]d OR last_message_preview ILIKE $%[1]d)`, len(args)))
	}
	if cursor != nil {
		args = append(args, cursor.LastMessageAt, cursor.ID)
		where = append(where, fmt.Sprintf("(last_message_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	query := `SELECT ` + columns + ` FROM tickets`
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, " AND ")
	}
	args = append(args, limit)
	query += fmt.Sprintf(` ORDER BY last_message_at DESC, id DESC LIMIT $%d`, len(args))

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Ticket, error) {
		return scan(row)
	})
}

// Counts counts tickets by status; a status with no tickets is still present with 0.
func (r *Repo) Counts(ctx context.Context) (map[Status]int, error) {
	rows, err := r.pool.Query(ctx, `SELECT status, count(*) FROM tickets GROUP BY status`)
	if err != nil {
		return nil, err
	}
	counts := map[Status]int{StatusOpen: 0, StatusPending: 0, StatusClosed: 0}
	var status Status
	var n int
	_, err = pgx.ForEachRow(rows, []any{&status, &n}, func() error {
		counts[status] = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return counts, nil
}

func scanOne(row pgx.Row) (Ticket, error) {
	t, err := scan(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Ticket{}, ErrNotFound
	}
	return t, err
}

func scan(row pgx.Row) (Ticket, error) {
	var t Ticket
	err := row.Scan(&t.ID, &t.Channel, &t.CustomerEmail, &t.CustomerName, &t.Subject, &t.Status,
		&t.LastMessagePreview, &t.LastMessageAt, &t.CreatedAt, &t.CustomerRef,
		&t.Topic, &t.TopicBy, &t.Urgent, &t.UrgentBy)
	// pgx returns times in the machine's time zone; the API uses UTC by convention.
	t.LastMessageAt = t.LastMessageAt.UTC()
	t.CreatedAt = t.CreatedAt.UTC()
	return t, err
}
