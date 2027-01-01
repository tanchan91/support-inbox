// Package server wires up the api components and declares the route table.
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
	"support-inbox/backend/internal/chat"
	"support-inbox/backend/internal/chattoken"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/ratelimit"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/report"
	"support-inbox/backend/internal/ticket"
)

// requestTimeout must be shorter than WriteTimeout (15 seconds) in package app.
const requestTimeout = 5 * time.Second

type Deps struct {
	Postgres *pgxpool.Pool
	Mongo    *mongo.Database
	Redis    *redis.Client
	// RedisPrefix goes before every key and channel so tests do not clash.
	RedisPrefix  string
	Hub          *realtime.Hub
	ChatHub      *realtime.Hub
	JWTSecret    string
	ChatSecret   string
	CookieSecure bool
	TrustProxy   bool
	Logger       *slog.Logger
	Now          func() time.Time
}

// New is used by both main and the integration tests, so the tests run the real wiring.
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
	messages := conversation.NewRepo(d.Mongo)
	drafts := draft.NewRepo(d.Postgres)
	inboxHandler := inbox.NewHandler(inbox.NewService(tickets, messages, drafts, notifier, d.Now))
	draftHandler := draft.NewHandler(draft.NewService(drafts, tickets, messages, notifier))
	chatHandler := chat.NewHandler(chattoken.New(d.ChatSecret, d.Now), tickets, messages, d.ChatHub)

	reportHandler := report.NewHandler(messages, d.Now)

	user := authHandler.RequireUser
	mux := http.NewServeMux()

	// Redis is not part of readyz: without it the system still works, just less
	// instantly.
	app.Health(mux, d.Logger, d.Postgres.Ping,
		func(ctx context.Context) error { return d.Mongo.Client().Ping(ctx, nil) })

	mux.HandleFunc("POST /api/auth/login", authHandler.Login)
	mux.HandleFunc("POST /api/auth/logout", authHandler.Logout)
	mux.HandleFunc("GET /api/auth/me", user(authHandler.Me))

	mux.HandleFunc("GET /api/tickets", user(ticketHandler.List))
	mux.HandleFunc("GET /api/tickets/counts", user(ticketHandler.Counts))
	mux.HandleFunc("GET /api/tickets/{id}", user(ticketHandler.Get))
	mux.HandleFunc("PATCH /api/tickets/{id}", user(ticketHandler.Update))
	mux.HandleFunc("PATCH /api/tickets/{id}/labels", user(ticketHandler.UpdateLabels))
	mux.HandleFunc("GET /api/tickets/{id}/messages", user(inboxHandler.ListMessages))
	mux.HandleFunc("POST /api/tickets/{id}/messages", user(inboxHandler.Reply))

	mux.HandleFunc("POST /api/tickets/{id}/messages/{messageId}/retry", user(inboxHandler.Retry))

	mux.HandleFunc("GET /api/tickets/{id}/draft", user(draftHandler.Get))
	mux.HandleFunc("POST /api/tickets/{id}/draft", user(draftHandler.Regenerate))
	mux.HandleFunc("DELETE /api/tickets/{id}/draft", user(draftHandler.Dismiss))

	mux.HandleFunc("GET /api/reports/first-response", user(reportHandler.FirstResponse))

	mux.HandleFunc("GET /api/ws", user(realtime.Handler(d.Hub)))

	// For customers: these check the chat cookie, never the agent session.
	mux.HandleFunc("GET /api/chat/messages", chatHandler.Messages)
	mux.HandleFunc("GET /api/chat/ws", chatHandler.Socket)

	mux.HandleFunc("/", app.NotFound)

	return httpx.Wrap(httpx.Timeout(httpx.Measure(mux), requestTimeout), d.Logger), nil
}
