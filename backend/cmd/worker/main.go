// Command worker takes messages from RabbitMQ and writes tickets and messages.
// The replay-dead subcommand sends the messages in the dead queue back for processing.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/broker"
	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/conversation"
	"support-inbox/backend/internal/database"
	"support-inbox/backend/internal/draft"
	"support-inbox/backend/internal/httpx"
	"support-inbox/backend/internal/inbox"
	"support-inbox/backend/internal/metrics"
	"support-inbox/backend/internal/realtime"
	"support-inbox/backend/internal/ticket"
	"support-inbox/backend/internal/worker"
)

var topology = broker.Topology{RetryDelays: broker.DefaultRetryDelays}

func main() {
	app.Main(map[string]app.Command{"": run, "replay-dead": replayDead})
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadWorker(os.Getenv)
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
	client, err := broker.New(cfg.RabbitMQURL, topology, logger)
	if err != nil {
		return err
	}
	defer client.Close()

	metrics.Pool(pool)

	notifier := realtime.NewPublisher(rdb, realtime.Channel, logger)
	service := inbox.NewService(ticket.NewRepo(pool), conversation.NewRepo(mongoDB), draft.NewRepo(pool), notifier, time.Now)
	handler := worker.New(service, client, topology, logger)

	mux := http.NewServeMux()
	app.Health(mux, logger, client.Ready, pool.Ping,
		func(ctx context.Context) error { return mongoDB.Client().Ping(ctx, nil) })
	mux.HandleFunc("/", app.NotFound)

	ctx, cancel := context.WithCancel(ctx)
	consumed := make(chan struct{})
	go func() {
		defer close(consumed)
		client.Consume(ctx, topology.Main(), cfg.Concurrency, handler.Handle)
	}()
	// Whether we stop because of a signal or a server error, wait for in-flight messages
	// to finish before closing the connections (the defers above).
	defer func() {
		cancel()
		<-consumed
	}()

	return app.Serve(ctx, cfg.HTTPAddr, httpx.Wrap(httpx.Measure(mux), logger), logger)
}

func replayDead(ctx context.Context, logger *slog.Logger) error {
	url, err := config.LoadReplay(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	client, err := broker.New(url, topology, logger)
	if err != nil {
		return err
	}
	defer client.Close()

	n, err := worker.ReplayDead(ctx, client, topology)
	logger.Info("replayed dead messages", "count", n)
	return err
}
