package httpx

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "http_request_duration_seconds",
	Help:    "Time taken to answer an HTTP request.",
	Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
}, []string{"method", "route", "status"})

// probePaths are called by Docker and Prometheus every few seconds.
var probePaths = map[string]bool{"/healthz": true, "/readyz": true, "/metrics": true}

// webSocketRoutes stay open for as long as the client does, which is not a response time.
var webSocketRoutes = map[string]bool{"/api/ws": true, "/api/chat/ws": true}

// Measure records the duration of every request. It must wrap the ServeMux directly: the
// mux writes the matched pattern into the request it receives, and other middleware
// passes copies.
func Measure(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		panicked := true
		defer func() {
			route := routeOf(r.Pattern)
			if probePaths[route] || webSocketRoutes[route] {
				return
			}
			status := sw.status
			switch {
			case panicked:
				status = http.StatusInternalServerError
			case status == 0:
				status = http.StatusOK
			}
			requestDuration.WithLabelValues(methodOf(r.Method), route, strconv.Itoa(status)).
				Observe(time.Since(start).Seconds())
		}()
		mux.ServeHTTP(sw, r)
		panicked = false
	})
}

// routeOf turns a pattern such as "GET /api/tickets/{id}" into the route label. "/" is
// the catch-all for unknown paths.
func routeOf(pattern string) string {
	if _, path, found := strings.Cut(pattern, " "); found {
		return path
	}
	if pattern == "" || pattern == "/" {
		return "other"
	}
	return pattern
}

// methodOf keeps the label to a fixed set: a client can send any word as the method.
func methodOf(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return method
	}
	return "other"
}
