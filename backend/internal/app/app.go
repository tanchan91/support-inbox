// Package app holds the scaffolding that the processes share: subcommands, shutdown
// signals, the HTTP server and health checks.
package app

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

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/httpx"
)

// Command is one job the binary can do. ctx is canceled on SIGINT or SIGTERM.
type Command func(ctx context.Context, logger *slog.Logger) error

// Main picks a command from the first argument; the key "" is the default command.
// The healthcheck command is built in, because the distroless image has no curl for
// Docker to call.
func Main(commands map[string]Command) {
	name := ""
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	if name == "healthcheck" {
		if err := healthcheck(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	command, ok := commands[name]
	if !ok {
		logger.Error("unknown command", "command", name)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := command(ctx, logger)
	stop()
	if err != nil {
		logger.Error("stopped", "error", err)
		os.Exit(1)
	}
}

// Serve runs the HTTP server until ctx is canceled, then waits for in-flight requests.
func Serve(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	// Timeouts so that a slow client cannot hold a connection forever.
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	logger.Info("listening", "addr", addr)

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	// ctx is already canceled, so we need a new context to wait for in-flight requests.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// Check returns an error when a dependency is not ready.
type Check func(context.Context) error

// Health registers /healthz, /readyz and /metrics.
func Health(mux *http.ServeMux, logger *slog.Logger, checks ...Check) {
	mux.Handle("GET /metrics", promhttp.Handler())
	// healthz does not touch dependencies: if the database is down, restarting the
	// process does not help.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		for _, check := range checks {
			if err := check(ctx); err != nil {
				logger.Warn("not ready", "error", err)
				httpx.WriteError(w, r, httpx.Unavailable("Chưa sẵn sàng"))
				return
			}
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
}

// NotFound makes unknown paths return an error in the JSON format too, instead of the
// default text.
func NotFound(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, httpx.NotFound("Không tìm thấy đường dẫn"))
}

func healthcheck() error {
	host, port, err := net.SplitHostPort(config.HTTPAddr(os.Getenv))
	if err != nil {
		return err
	}
	// An "all interfaces" listen address cannot be used to connect.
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
