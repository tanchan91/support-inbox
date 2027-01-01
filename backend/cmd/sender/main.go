// Command sender delivers agents' replies to customers by email.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/mailer"
	"support-inbox/backend/internal/metrics"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/sender"
	"support-inbox/backend/internal/ticket"
)

func main() {
	app.Main(map[string]app.Command{"": run})
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadSender(os.Getenv)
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
	messages := conversation.NewRepo(mongoDB)
	metrics.PendingDeliveries(messages, logger)

	smtp := mailer.New(mailer.Config{
		Addr:     cfg.SMTPAddr,
		Username: cfg.SMTPUsername,
		Password: cfg.SMTPPassword,
		StartTLS: cfg.SMTPStartTLS,
		From:     cfg.MailFrom,
	})
	loop := sender.New(messages, ticket.NewRepo(pool), smtp,
		realtime.NewPublisher(rdb, realtime.Channel, logger), sender.DefaultTiming, logger)

	// SMTP is not part of readyz: when the mail server is down, messages just wait.
	mux := http.NewServeMux()
	app.Health(mux, logger, pool.Ping,
		func(ctx context.Context) error { return mongoDB.Client().Ping(ctx, nil) })
	mux.HandleFunc("/", app.NotFound)

	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		loop.Run(ctx)
	}()
	// Wait for the message being sent before the deferred calls close the databases.
	defer func() {
		cancel()
		<-done
	}()

	return app.Serve(ctx, cfg.HTTPAddr, httpx.Wrap(httpx.Measure(mux), logger), logger)
}
