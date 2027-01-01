// Package server lắp các thành phần lại và khai báo bảng route.
package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/ticket"
)

// requestTimeout phải ngắn hơn WriteTimeout (15 giây) trong cmd/api.
const requestTimeout = 5 * time.Second

type Deps struct {
	Postgres     *pgxpool.Pool
	Mongo        *mongo.Database
	JWTSecret    string
	InboundToken string
	CookieSecure bool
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
	authHandler := auth.NewHandler(authService, auth.NewTokens(d.JWTSecret, d.Now), users, d.CookieSecure)

	tickets := ticket.NewRepo(d.Postgres)
	ticketHandler := ticket.NewHandler(ticket.NewService(tickets))
	inboxHandler := inbox.NewHandler(inbox.NewService(tickets, conversation.NewRepo(d.Mongo), d.Now))

	user := authHandler.RequireUser
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /readyz", readyz(d))

	mux.HandleFunc("POST /api/auth/login", authHandler.Login)
	mux.HandleFunc("POST /api/auth/logout", authHandler.Logout)
	mux.HandleFunc("GET /api/auth/me", user(authHandler.Me))

	mux.HandleFunc("POST /api/inbound/messages", inbox.RequireToken(d.InboundToken, inboxHandler.Receive))

	mux.HandleFunc("GET /api/tickets", user(ticketHandler.List))
	mux.HandleFunc("GET /api/tickets/counts", user(ticketHandler.Counts))
	mux.HandleFunc("GET /api/tickets/{id}", user(ticketHandler.Get))
	mux.HandleFunc("PATCH /api/tickets/{id}", user(ticketHandler.Update))
	mux.HandleFunc("GET /api/tickets/{id}/messages", user(inboxHandler.ListMessages))
	mux.HandleFunc("POST /api/tickets/{id}/messages", user(inboxHandler.Reply))

	// Đường dẫn lạ cũng trả lỗi đúng khuôn JSON thay vì text mặc định.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, httpx.NotFound("Không tìm thấy đường dẫn"))
	})

	return httpx.Wrap(httpx.Timeout(mux, requestTimeout), d.Logger), nil
}

// healthz không đụng database: database chết thì khởi động lại tiến trình cũng vô ích.
func healthz(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func readyz(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		err := d.Postgres.Ping(ctx)
		if err == nil {
			err = d.Mongo.Client().Ping(ctx, nil)
		}
		if err != nil {
			d.Logger.Warn("not ready", "error", err)
			httpx.WriteError(w, r, &httpx.Error{Status: http.StatusServiceUnavailable, Code: "internal", Message: "Chưa sẵn sàng"})
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
}
