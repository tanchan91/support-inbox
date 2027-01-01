// Command intake receives messages from external channels and puts them into RabbitMQ.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/broker"
	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/intake"
)

func main() {
	app.Main(map[string]app.Command{"": run})
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadIntake(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	topology := broker.Topology{RetryDelays: broker.DefaultRetryDelays}
	client, err := broker.New(cfg.RabbitMQURL, topology, logger)
	if err != nil {
		return err
	}
	defer client.Close()

	handler := intake.Routes(intake.Options{
		InboundToken: cfg.InboundToken,
		ChatSecret:   cfg.ChatSecret,
		CookieSecure: cfg.CookieSecure,
		MailFrom:     cfg.MailFrom.Address,
	}, client, topology, logger)
	return app.Serve(ctx, cfg.HTTPAddr, handler, logger)
}
