// Command api is the HTTP server for agents and chat customers: REST and WebSocket.
// The migrate subcommand prepares the databases and exits.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/chat"
	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/metrics"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/server"
	"support-inbox/backend/internal/ticket"
)

func main() {
	app.Main(map[string]app.Command{"": run, "migrate": migrate})
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadAPI(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	pool, mongoDB, closeDB, err := database.Connect(ctx, cfg.DatabaseURL, cfg.MongoURI, cfg.MongoDatabase)
	if err != nil {
		return err
	}
	defer closeDB()
	rdb, err := database.NewRedis(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer rdb.Close()

	metrics.Pool(pool)

	hub, chatHub := realtime.NewHub(), realtime.NewHub()
	handler, err := server.New(server.Deps{
		Postgres:     pool,
		Mongo:        mongoDB,
		Redis:        rdb,
		Hub:          hub,
		ChatHub:      chatHub,
		JWTSecret:    cfg.JWTSecret,
		ChatSecret:   cfg.ChatSecret,
		CookieSecure: cfg.CookieSecure,
		TrustProxy:   cfg.TrustProxy,
		Logger:       logger,
		Now:          time.Now,
	})
	if err != nil {
		return err
	}

	subscribed := make(chan struct{})
	subscribeCtx, stopSubscribe := context.WithCancel(ctx)
	go func() {
		defer close(subscribed)
		fanout := realtime.Fanout{Agents: hub, Chat: chatHub, RefOf: chat.RefLookup(ticket.NewRepo(pool))}
		realtime.Subscribe(subscribeCtx, rdb, realtime.Channel, fanout, logger)
	}()
	defer func() {
		stopSubscribe()
		<-subscribed
	}()
	// Server.Shutdown does not touch WebSockets, so the hub has to close them itself.
	defer hub.Close()
	defer chatHub.Close()

	return app.Serve(ctx, cfg.HTTPAddr, handler, logger)
}

// migrate runs once before api and worker start, so that several instances running in
// parallel do not change the schema at the same time.
func migrate(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadMigrate(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	pool, mongoDB, closeDB, err := database.Connect(ctx, cfg.DatabaseURL, cfg.MongoURI, cfg.MongoDatabase)
	if err != nil {
		return err
	}
	defer closeDB()
	if err := database.Migrate(ctx, pool); err != nil {
		return err
	}
	if err := conversation.NewRepo(mongoDB).EnsureIndexes(ctx); err != nil {
		return fmt.Errorf("mongo indexes: %w", err)
	}
	filled, err := inbox.BackfillTicketCreatedAt(ctx, ticket.NewRepo(pool), conversation.NewRepo(mongoDB))
	if err != nil {
		return fmt.Errorf("backfill messages: %w", err)
	}
	if filled > 0 {
		logger.Info("backfilled ticketCreatedAt", "messages", filled)
	}
	if cfg.SeedAgentEmail != "" && cfg.SeedAgentPassword != "" {
		if err := auth.Seed(ctx, auth.NewRepo(pool), cfg.SeedAgentEmail, cfg.SeedAgentPassword, cfg.SeedAgentName); err != nil {
			return fmt.Errorf("seed agent: %w", err)
		}
	}
	logger.Info("migrated")
	return nil
}
