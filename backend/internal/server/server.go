// Package server lắp các thành phần của api lại và khai báo bảng route.
package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/ratelimit"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/ticket"
)

// requestTimeout phải ngắn hơn WriteTimeout (15 giây) trong package app.
const requestTimeout = 5 * time.Second

type Deps struct {
	Postgres *pgxpool.Pool
	Mongo    *mongo.Database
	Redis    *redis.Client
	// RedisPrefix đứng trước mọi key và kênh, để các test không giẫm lên nhau.
	RedisPrefix  string
	Hub          *realtime.Hub
	JWTSecret    string
	CookieSecure bool
	TrustProxy   bool
	Logger       *slog.Logger
	Now          func() time.Time
}

// New được cả main và integration test dùng, nên test chạy đúng cách lắp ráp thật.
func New(d Deps) (http.Handler, error) {
	users := auth.NewRepo(d.Postgres)
	authService, err := auth.NewService(users)
	if err != nil {
		return nil, fmt.Errorf("auth service: %w", err)
	}
	limiter := ratelimit.New(d.Redis, d.RedisPrefix+"login:", d.TrustProxy, d.Logger)
	authHandler := auth.NewHandler(authService, auth.NewTokens(d.JWTSecret, d.Now), users, limiter, d.CookieSecure)

	notifier := realtime.NewPublisher(d.Redis, d.RedisPrefix+realtime.Channel, d.Logger)
	tickets := ticket.NewRepo(d.Postgres)
	ticketHandler := ticket.NewHandler(ticket.NewService(tickets, notifier))
	inboxHandler := inbox.NewHandler(inbox.NewService(tickets, conversation.NewRepo(d.Mongo), notifier, d.Now))

	user := authHandler.RequireUser
	mux := http.NewServeMux()

	// Redis không nằm trong readyz: thiếu nó hệ thống vẫn chạy, chỉ kém tức thời.
	app.Health(mux, d.Logger, d.Postgres.Ping,
		func(ctx context.Context) error { return d.Mongo.Client().Ping(ctx, nil) })

	mux.HandleFunc("POST /api/auth/login", authHandler.Login)
	mux.HandleFunc("POST /api/auth/logout", authHandler.Logout)
	mux.HandleFunc("GET /api/auth/me", user(authHandler.Me))

	mux.HandleFunc("GET /api/tickets", user(ticketHandler.List))
	mux.HandleFunc("GET /api/tickets/counts", user(ticketHandler.Counts))
	mux.HandleFunc("GET /api/tickets/{id}", user(ticketHandler.Get))
	mux.HandleFunc("PATCH /api/tickets/{id}", user(ticketHandler.Update))
	mux.HandleFunc("GET /api/tickets/{id}/messages", user(inboxHandler.ListMessages))
	mux.HandleFunc("POST /api/tickets/{id}/messages", user(inboxHandler.Reply))

	mux.HandleFunc("GET /api/ws", user(realtime.Handler(d.Hub)))

	mux.HandleFunc("/", app.NotFound)

	return httpx.Wrap(httpx.Timeout(mux, requestTimeout), d.Logger), nil
}
