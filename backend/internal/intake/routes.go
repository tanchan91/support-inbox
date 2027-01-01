package intake

import (
	"log/slog"
	"net/http"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/broker"
	"support-inbox/backend/internal/httpx"
)

// Routes is used by both cmd/intake and the integration tests.
func Routes(token string, client *broker.Client, topology broker.Topology, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	app.Health(mux, logger, client.Ready)
	mux.HandleFunc("POST /api/inbound/messages", Handler(token, client, topology.Main(), logger))
	mux.HandleFunc("/", app.NotFound)
	return httpx.Wrap(mux, logger)
}
