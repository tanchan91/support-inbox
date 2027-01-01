package metrics

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"support-inbox/backend/internal/conversation"
)

type deliveries struct {
	n   int64
	err error
}

func (d deliveries) CountPending(context.Context) (int64, error) { return d.n, d.err }

func (d deliveries) OldestPending(context.Context) (time.Time, error) {
	return time.Time{}, conversation.ErrNotFound
}

type counts struct{ err error }

func (c counts) OutcomeCounts(context.Context) (map[string]int64, error) {
	return map[string]int64{"sent": 3}, c.err
}

func scrape(t *testing.T, collectors ...prometheus.Collector) string {
	t.Helper()
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors...)
	rec := httptest.NewRecorder()
	promhttp.HandlerFor(registry, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func TestCollectors(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	down := errors.New("database is down")

	body := scrape(t, newPending(deliveries{}, logger), newOutcomes(counts{}, logger))
	for _, want := range []string{"deliveries_pending 0\n", "deliveries_oldest_pending_seconds 0\n", `draft_outcomes{outcome="sent"} 3`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in:\n%s", want, body)
		}
	}

	// A failed read leaves only its own metrics out, and the scrape still succeeds.
	body = scrape(t, newPending(deliveries{err: down}, logger), newOutcomes(counts{}, logger))
	if strings.Contains(body, "deliveries_") || !strings.Contains(body, "draft_outcomes") {
		t.Errorf("unexpected:\n%s", body)
	}
	body = scrape(t, newPending(deliveries{n: 2}, logger), newOutcomes(counts{err: down}, logger))
	if strings.Contains(body, "draft_outcomes") || !strings.Contains(body, "deliveries_pending 2\n") {
		t.Errorf("unexpected:\n%s", body)
	}
}
