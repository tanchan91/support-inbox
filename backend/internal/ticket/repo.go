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
	last_message_preview, last_message_at, created_at`

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// UpsertActive thêm tin của khách vào ticket chưa đóng, hoặc tạo ticket mới.
// Một câu lệnh duy nhất nên hai tin đến cùng lúc không tạo ra hai ticket.
// Subject và tên khách của ticket cũ được giữ nguyên.
func (r *Repo) UpsertActive(ctx context.Context, in Inbound) (Ticket, error) {
	// GREATEST và CASE: request đến trước nhưng ghi sau không được kéo ticket lùi về tin cũ.
	return scanOne(r.pool.QueryRow(ctx, `
		INSERT INTO tickets (channel, customer_email, customer_name, subject, last_message_preview, last_message_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)
		ON CONFLICT (channel, customer_email) WHERE status <> 'closed'
		DO UPDATE SET
			status = 'open',
			last_message_preview = CASE WHEN EXCLUDED.last_message_at >= tickets.last_message_at
				THEN EXCLUDED.last_message_preview ELSE tickets.last_message_preview END,
			last_message_at = GREATEST(tickets.last_message_at, EXCLUDED.last_message_at)
		RETURNING `+columns,
		in.Channel, in.CustomerEmail, in.CustomerName, in.Subject, in.Preview, in.At))
}

// MarkReplied chuyển ticket sang pending. Điều kiện WHERE làm cho việc gọi lại
// an toàn: lần gửi lại đến muộn không đè lên tin mới hơn của khách.
func (r *Repo) MarkReplied(ctx context.Context, id int64, preview string, at time.Time) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE tickets SET status = 'pending', last_message_preview = $2, last_message_at = $3
		WHERE id = $1 AND status <> 'closed' AND last_message_at <= $3`,
		id, preview, at)
	return err
}

func (r *Repo) Get(ctx context.Context, id int64) (Ticket, error) {
	return scanOne(r.pool.QueryRow(ctx, `SELECT `+columns+` FROM tickets WHERE id = $1`, id))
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

// escapeLike để %, _ và \ do người dùng gõ được hiểu là ký tự thường trong LIKE.
var escapeLike = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace

// List trả tối đa limit ticket, mới nhất trước. Filter rỗng và cursor nil nghĩa là không lọc.
func (r *Repo) List(ctx context.Context, filter Filter, cursor *Cursor, limit int) ([]Ticket, error) {
	// Chỉ ghép tên cột cố định vào SQL; mọi giá trị đều đi qua tham số $n.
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
	if filter.Query != "" {
		// ILIKE '%...%' phải quét tuần tự; với lượng ticket hiện tại là đủ nhanh nên chưa thêm index.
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

// Counts đếm ticket theo trạng thái; trạng thái không có ticket nào vẫn có mặt với số 0.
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
		&t.LastMessagePreview, &t.LastMessageAt, &t.CreatedAt)
	// pgx trả giờ theo múi giờ của máy; API quy ước UTC.
	t.LastMessageAt = t.LastMessageAt.UTC()
	t.CreatedAt = t.CreatedAt.UTC()
	return t, err
}
