package httpx

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// observed returns how many requests were recorded with these labels.
func observed(t *testing.T, method, route, status string) uint64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"method": method, "route": route, "status": status}
	for _, f := range families {
		if f.GetName() != "http_request_duration_seconds" {
			continue
		}
	series:
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if want[l.GetName()] != l.GetValue() {
					continue series
				}
			}
			return m.GetHistogram().GetSampleCount()
		}
	}
	return 0
}

func TestMeasure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /things/{id}", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	// The same layering as the api: both outer layers pass a copy of the request on.
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := Wrap(Timeout(Measure(mux), time.Second), logger)

	for _, tc := range []struct{ method, path, route, label, status string }{
		{"GET", "/things/42", "/things/{id}", "GET", "200"},
		{"GET", "/nothing/here", "other", "GET", "404"},
		{"BREW", "/things/42", "other", "other", "404"},
		{"GET", "/boom", "/boom", "GET", "500"},
	} {
		before := observed(t, tc.label, tc.route, tc.status)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(tc.method, tc.path, nil))
		if got := observed(t, tc.label, tc.route, tc.status) - before; got != 1 {
			t.Errorf("%s %s: recorded %d times as %s %s", tc.method, tc.path, got, tc.route, tc.status)
		}
	}

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	if observed(t, "GET", "/healthz", "200") != 0 {
		t.Error("healthz must not be measured")
	}
}
