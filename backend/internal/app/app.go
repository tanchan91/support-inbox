// Package app chứa phần khung giống nhau của các tiến trình: lệnh con, tín hiệu
// tắt, HTTP server và health check.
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

	"support-inbox/backend/internal/config"
	"support-inbox/backend/internal/httpx"
)

// Command là một việc mà binary làm được. ctx bị huỷ khi nhận SIGINT hoặc SIGTERM.
type Command func(ctx context.Context, logger *slog.Logger) error

// Main chọn lệnh theo tham số đầu tiên; khoá "" là lệnh mặc định.
// Lệnh healthcheck có sẵn, vì image distroless không có curl để Docker gọi.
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

// Serve chạy HTTP server tới khi ctx bị huỷ, rồi chờ các request đang chạy.
func Serve(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	// Timeout để client chậm không giữ kết nối mãi.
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
	// ctx đã bị huỷ nên cần context mới để chờ request đang chạy.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// Check trả lỗi khi một phụ thuộc chưa sẵn sàng.
type Check func(context.Context) error

// Health khai báo /healthz và /readyz.
func Health(mux *http.ServeMux, logger *slog.Logger, checks ...Check) {
	// healthz không đụng phụ thuộc: database chết thì khởi động lại tiến trình cũng vô ích.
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

// NotFound để đường dẫn lạ cũng trả lỗi đúng khuôn JSON thay vì text mặc định.
func NotFound(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, httpx.NotFound("Không tìm thấy đường dẫn"))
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
