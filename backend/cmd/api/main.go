// Command api là HTTP server của support inbox.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"support-inbox/backend/internal/auth"
	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/server"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// run tách khỏi main để các defer chạy xong trước khi os.Exit.
func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	pool, err := database.ConnectPostgres(startCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	mongoClient, err := database.ConnectMongo(startCtx, cfg.MongoURI)
	if err != nil {
		return err
	}
	defer func() {
		disconnectCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := mongoClient.Disconnect(disconnectCtx); err != nil {
			logger.Warn("disconnect mongo", "error", err)
		}
	}()
	mongoDB := mongoClient.Database(cfg.MongoDatabase)

	if err := database.Migrate(ctx, pool); err != nil {
		return err
	}
	if err := conversation.NewRepo(mongoDB).EnsureIndexes(ctx); err != nil {
		return fmt.Errorf("mongo indexes: %w", err)
	}
	if cfg.SeedAgentEmail != "" && cfg.SeedAgentPassword != "" {
		if err := auth.Seed(ctx, auth.NewRepo(pool), cfg.SeedAgentEmail, cfg.SeedAgentPassword, cfg.SeedAgentName); err != nil {
			return fmt.Errorf("seed agent: %w", err)
		}
	}

	handler, err := server.New(server.Deps{
		Postgres:     pool,
		Mongo:        mongoDB,
		JWTSecret:    cfg.JWTSecret,
		InboundToken: cfg.InboundToken,
		CookieSecure: cfg.CookieSecure,
		Logger:       logger,
		Now:          time.Now,
	})
	if err != nil {
		return err
	}

	// Timeout để client chậm không giữ kết nối mãi.
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	logger.Info("listening", "addr", cfg.HTTPAddr)

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	// ctx đã bị huỷ nên cần context mới để chờ request đang chạy.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

func healthcheck() error {
	host, port, err := net.SplitHostPort(config.HTTPAddr(os.Getenv))
	if err != nil {
		return err
	}
	// Địa chỉ lắng nghe "mọi interface" không dùng để gọi tới được.
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz returned %d", resp.StatusCode)
	}
	return nil
}
