// Package auth lo tài khoản nhân viên, đăng nhập và phiên JWT.
package auth

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type User struct {
	ID           int64  `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	PasswordHash string `json:"-"`
}

var ErrUserNotFound = errors.New("user not found")

type Repo struct {
	pool *pgxpool.Pool
}

func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

func (r *Repo) FindByEmail(ctx context.Context, email string) (User, error) {
	return r.findOne(ctx, `SELECT id, email, name, password_hash FROM users WHERE email = $1`, email)
}

func (r *Repo) FindByID(ctx context.Context, id int64) (User, error) {
	return r.findOne(ctx, `SELECT id, email, name, password_hash FROM users WHERE id = $1`, id)
}

func (r *Repo) findOne(ctx context.Context, query string, arg any) (User, error) {
	var u User
	err := r.pool.QueryRow(ctx, query, arg).Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	return u, err
}

// CreateIfAbsent không bao giờ ghi đè tài khoản đã có.
func (r *Repo) CreateIfAbsent(ctx context.Context, email, name, passwordHash string) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO users (email, name, password_hash) VALUES ($1, $2, $3) ON CONFLICT (email) DO NOTHING`,
		email, name, passwordHash)
	return err
}
