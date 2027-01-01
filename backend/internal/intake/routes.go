package intake

import (
	"log/slog"
	"net/http"

	"support-inbox/backend/internal/app"
	"support-inbox/backend/internal/broker"
	"support-inbox/backend/internal/httpx"
)

// Routes is used by both cmd/intake and the integration tests.
func Routes(options Options, client *broker.Client, topology broker.Topology, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	app.Health(mux, logger, client.Ready)
	newHandlers(options, client, topology.Main(), logger).register(mux)
	mux.HandleFunc("/", app.NotFound)
	return httpx.Wrap(httpx.Measure(mux), logger)
}

func (h *handlers) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/inbound/messages", h.webhook)
	mux.HandleFunc("POST /api/inbound/email", h.email)
	mux.HandleFunc("POST /api/inbound/chat/session", h.startChat)
	mux.HandleFunc("DELETE /api/inbound/chat/session", h.endChat)
	mux.HandleFunc("POST /api/inbound/chat/messages", h.chatMessage)
}
