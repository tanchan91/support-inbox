package draft

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"support-inbox/backend/internal/ticket"
)

// Debounce delays a new request, so several messages sent in a row get one draft.
const Debounce = 3 * time.Second

const columns = `id, status, body, reason, note, error, sources, created_at, outcome IS NOT NULL`

// Finished counts the requests this process brought to an end. It is counted here because
// only the repository knows the status that was really stored.
var Finished = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "drafts_total",
	Help: "Draft requests finished.",
}, []string{"status"})

// Repo takes locks in one order everywhere, the ticket row before draft rows, so that
// the operations cannot deadlock each other.
type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// Request asks for a draft answering the customer message sent at messageAt. It does
// nothing when a request for that message or a newer one already exists, so a
// redelivered message changes nothing.
func (r *Repo) Request(ctx context.Context, ticketID int64, messageAt time.Time) error {
	return r.withTicket(ctx, ticketID, "FOR NO KEY UPDATE", func(tx pgx.Tx, _ ticket.Status) error {
		var known bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ai_drafts WHERE ticket_id = $1 AND message_at >= $2)`,
			ticketID, messageAt).Scan(&known)
		if err != nil || known {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE ai_drafts
			SET message_at = $2, run_after = now() + $3::interval, attempts = 0, revision = revision + 1
			WHERE ticket_id = $1 AND status = 'pending'`, ticketID, messageAt, Debounce)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		_, err = insert(ctx, tx, ticketID, messageAt, Debounce)
		return err
	})
}

// Regenerate requests a new draft to be written at once. A request already waiting is
// returned unchanged.
func (r *Repo) Regenerate(ctx context.Context, ticketID int64, messageAt time.Time) (d Draft, err error) {
	err = r.withTicket(ctx, ticketID, "FOR NO KEY UPDATE", func(tx pgx.Tx, status ticket.Status) error {
		if status != ticket.StatusOpen {
			return ErrTicketNotOpen
		}
		d, _, err = scan(tx.QueryRow(ctx,
			`SELECT `+columns+` FROM ai_drafts WHERE ticket_id = $1 AND status = 'pending'`, ticketID))
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		d, err = insert(ctx, tx, ticketID, messageAt, 0)
		return err
	})
	return d, err
}

// insert adds a pending row, which supersedes any draft nobody has acted on.
func insert(ctx context.Context, tx pgx.Tx, ticketID int64, messageAt time.Time, delay time.Duration) (Draft, error) {
	_, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome = 'superseded'
		WHERE ticket_id = $1 AND outcome IS NULL AND status IN ('ready', 'handoff', 'failed')`, ticketID)
	if err != nil {
		return Draft{}, err
	}
	d, _, err := scan(tx.QueryRow(ctx, `INSERT INTO ai_drafts (ticket_id, message_at, run_after)
		VALUES ($1, $2, now() + $3::interval) RETURNING `+columns, ticketID, messageAt, delay))
	return d, err
}

// Current returns the ticket's newest draft, or nil when there is nothing to show.
func (r *Repo) Current(ctx context.Context, ticketID int64) (*Draft, error) {
	d, handled, err := scan(r.pool.QueryRow(ctx,
		`SELECT `+columns+` FROM ai_drafts WHERE ticket_id = $1 ORDER BY id DESC LIMIT 1`, ticketID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if handled || d.Status == StatusOff || d.Status == StatusCanceled {
		return nil, nil
	}
	return &d, nil
}

// Dismiss throws away the draft, but only while it is the current one, so that a newer
// draft the agent has not seen survives. One still being written is canceled so its
// result is not stored. dismissed is false when there was nothing to throw away.
func (r *Repo) Dismiss(ctx context.Context, ticketID, draftID int64) (dismissed bool, err error) {
	err = r.withTicket(ctx, ticketID, "FOR NO KEY UPDATE", func(tx pgx.Tx, _ ticket.Status) error {
		tag, err := tx.Exec(ctx, `UPDATE ai_drafts SET outcome = 'dismissed',
				status = CASE WHEN status = 'pending' THEN 'canceled' ELSE status END,
				finished_at = COALESCE(finished_at, now())
			WHERE id = $2 AND id = (SELECT max(id) FROM ai_drafts WHERE ticket_id = $1)
				AND outcome IS NULL AND status IN ('pending', 'ready', 'handoff', 'failed')`, ticketID, draftID)
		dismissed = tag.RowsAffected() > 0
		return err
	})
	return dismissed, err
}

// RecordReply notes what the agent did with the current draft when replying. draftID is
// the draft the agent started from, or 0. A draft still being written is left alone: the
// agent has not seen it.
func (r *Repo) RecordReply(ctx context.Context, ticketID, draftID int64, body string) error {
	// Stored bodies are trimmed, so comparing with the trimmed reply is enough.
	_, err := r.pool.Exec(ctx, `UPDATE ai_drafts SET outcome = CASE
			WHEN id <> $2 OR body IS NULL THEN 'ignored'
			WHEN body = $3 THEN 'sent'
			ELSE 'edited' END
		WHERE id = (SELECT max(id) FROM ai_drafts WHERE ticket_id = $1)
			AND outcome IS NULL AND status IN ('ready', 'handoff', 'failed')`,
		ticketID, draftID, strings.TrimSpace(body))
	return err
}

// OutcomeCounts says how many drafts ended up with each outcome.
func (r *Repo) OutcomeCounts(ctx context.Context) (map[string]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT outcome, count(*) FROM ai_drafts WHERE outcome IS NOT NULL GROUP BY outcome`)
	if err != nil {
		return nil, err
	}
	// Outcomes nobody has reached yet are real zeros.
	counts := map[string]int64{"sent": 0, "edited": 0, "dismissed": 0, "ignored": 0, "superseded": 0}
	var outcome string
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&outcome, &n}, func() error {
		counts[outcome] = n
		return nil
	})
	return counts, err
}

// Claim takes the request that has been due the longest and hides it from other workers
// for lease. If the worker dies, it becomes due again by itself. It returns ErrNoJob
// when nothing is due.
func (r *Repo) Claim(ctx context.Context, lease time.Duration) (Job, error) {
	var j Job
	err := r.pool.QueryRow(ctx, `
		WITH due AS (
			SELECT id, ticket_id FROM ai_drafts WHERE status = 'pending' AND run_after <= now()
			ORDER BY run_after, id LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		UPDATE ai_drafts d SET
			run_after = now() + $1::interval,
			attempts = d.attempts + 1,
			revision = d.revision + 1,
			status = CASE WHEN t.status = 'open' THEN 'pending' ELSE 'canceled' END,
			finished_at = CASE WHEN t.status = 'open' THEN NULL ELSE now() END
		FROM due JOIN tickets t ON t.id = due.ticket_id
		WHERE d.id = due.id
		RETURNING d.id, d.ticket_id, d.revision, d.attempts, d.status = 'canceled'`, lease).
		Scan(&j.ID, &j.TicketID, &j.Revision, &j.Attempts, &j.Canceled)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNoJob
	}
	if err == nil && j.Canceled {
		Finished.WithLabelValues(string(StatusCanceled)).Inc()
	}
	return j, err
}

// Finish stores the result and puts its labels on the ticket. stored is false when the job
// no longer owns the row: the customer wrote again, another worker took over or the agent
// dismissed it. The usage is recorded either way, the calls were made.
func (r *Repo) Finish(ctx context.Context, job Job, res Result, usage Usage) (stored bool, err error) {
	// The lock makes a reply being sent now wait, so that it either is seen here or finds
	// the finished draft when it records the outcome. It must be the write lock from the
	// start: upgrading a share lock to write the labels could deadlock with that reply.
	err = r.withTicket(ctx, job.TicketID, "FOR NO KEY UPDATE", func(tx pgx.Tx, status ticket.Status) error {
		if status != ticket.StatusOpen {
			// The labels still describe what the customer asked for.
			res = Result{Status: StatusCanceled, Model: res.Model, Labels: res.Labels}
		}
		sources := res.Sources
		if sources == nil {
			sources = []Source{}
		}
		tag, err := tx.Exec(ctx, `UPDATE ai_drafts SET status = $3, body = NULLIF($4, ''), reason = NULLIF($5, ''),
				note = NULLIF($6, ''), sources = $7, error = NULLIF($8, ''), model = NULLIF($9, ''),
				topic = $10, urgent = $11, finished_at = now()
			WHERE id = $1 AND revision = $2 AND status = 'pending'`,
			job.ID, job.Revision, res.Status, strings.TrimSpace(res.Body), res.Reason, res.Note, sources, res.Error, res.Model,
			res.Labels.Topic, res.Labels.Urgent)
		if err != nil {
			return err
		}
		stored = tag.RowsAffected() > 0
		if stored {
			if err := label(ctx, tx, job.TicketID, res.Labels); err != nil {
				return err
			}
		}
		return addUsage(ctx, tx, job.ID, usage)
	})
	if err == nil && stored {
		Finished.WithLabelValues(string(res.Status)).Inc()
	}
	return stored, err
}

// label puts the AI's labels on the ticket, except over one an agent has set.
func label(ctx context.Context, tx pgx.Tx, ticketID int64, l Labels) error {
	_, err := tx.Exec(ctx, `UPDATE tickets SET
			topic = CASE WHEN $2::text IS NOT NULL AND topic_by IS DISTINCT FROM 'agent' THEN $2::text ELSE topic END,
			topic_by = CASE WHEN $2::text IS NOT NULL AND topic_by IS DISTINCT FROM 'agent' THEN 'ai' ELSE topic_by END,
			urgent = CASE WHEN $3::boolean IS NOT NULL AND urgent_by IS DISTINCT FROM 'agent' THEN $3::boolean ELSE urgent END,
			urgent_by = CASE WHEN $3::boolean IS NOT NULL AND urgent_by IS DISTINCT FROM 'agent' THEN 'ai' ELSE urgent_by END
		WHERE id = $1`, ticketID, l.Topic, l.Urgent)
	return err
}

// Retry puts the job back to be claimed again after delay, unless it no longer owns the
// row.
func (r *Repo) Retry(ctx context.Context, job Job, delay time.Duration, usage Usage) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE ai_drafts SET run_after = now() + $3::interval
			WHERE id = $1 AND revision = $2 AND status = 'pending'`, job.ID, job.Revision, delay)
		if err != nil {
			return err
		}
		return addUsage(ctx, tx, job.ID, usage)
	})
}

func addUsage(ctx context.Context, tx pgx.Tx, id int64, u Usage) error {
	_, err := tx.Exec(ctx, `UPDATE ai_drafts SET model_calls = model_calls + $2, input_tokens = input_tokens + $3,
			output_tokens = output_tokens + $4, duration_ms = duration_ms + $5
		WHERE id = $1`, id, u.ModelCalls, u.InputTokens, u.OutputTokens, u.Duration.Milliseconds())
	return err
}

// withTicket runs fn in a transaction that holds a lock on the ticket row.
func (r *Repo) withTicket(ctx context.Context, ticketID int64, lock string, fn func(pgx.Tx, ticket.Status) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		var status ticket.Status
		err := tx.QueryRow(ctx, `SELECT status FROM tickets WHERE id = $1 `+lock, ticketID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ticket.ErrNotFound
		}
		if err != nil {
			return err
		}
		return fn(tx, status)
	})
}

// scan reads columns; handled says whether the draft already has an outcome.
func scan(row pgx.Row) (d Draft, handled bool, err error) {
	err = row.Scan(&d.ID, &d.Status, &d.Body, &d.Reason, &d.Note, &d.Error, &d.Sources, &d.CreatedAt, &handled)
	d.CreatedAt = d.CreatedAt.UTC()
	return d, handled, err
}
