package ratelimit

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeCounter struct {
	counts map[string]int64
	err    error
}

func (f *fakeCounter) hit(_ context.Context, key string) (int64, time.Duration, error) {
	if f.err != nil {
		return 0, 0, f.err
	}
	f.counts[key]++
	return f.counts[key], time.Minute, nil
}

func (f *fakeCounter) del(_ context.Context, key string) error {
	delete(f.counts, key)
	return f.err
}

func newLimiter(c counter, trustProxy bool) *Limiter {
	return &Limiter{counter: c, prefix: "p:", trustProxy: trustProxy, logger: slog.New(slog.DiscardHandler)}
}

func request(remoteAddr, realIP string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr = remoteAddr
	r.Header.Set("X-Real-IP", realIP)
	return r
}

func TestAllow(t *testing.T) {
	c := &fakeCounter{counts: map[string]int64{}}
	l := newLimiter(c, false)
	r := request("10.0.0.1:1000", "")
	for i := range maxFailures {
		if _, ok := l.Allow(r, "a@example.com"); !ok {
			t.Fatalf("attempt %d blocked", i+1)
		}
	}
	// A different port is still the same IP.
	if retryAfter, ok := l.Allow(request("10.0.0.1:2000", ""), "a@example.com"); ok || retryAfter != time.Minute {
		t.Fatalf("6th attempt: ok=%v retryAfter=%v", ok, retryAfter)
	}
	if _, ok := l.Allow(r, "b@example.com"); !ok {
		t.Fatal("other email blocked")
	}
	if _, ok := l.Allow(request("10.0.0.2:1000", ""), "a@example.com"); !ok {
		t.Fatal("other IP blocked")
	}
	l.Reset(r, "a@example.com")
	if _, ok := l.Allow(r, "a@example.com"); !ok {
		t.Fatal("blocked after reset")
	}
	for key := range c.counts {
		if strings.Contains(key, "example.com") {
			t.Fatalf("raw email in key %q", key)
		}
	}
}

func TestClientIP(t *testing.T) {
	r := request("10.0.0.1:1000", "203.0.113.7")
	if ip := newLimiter(nil, false).clientIP(r); ip != "10.0.0.1" {
		t.Errorf("untrusted proxy: %q", ip)
	}
	if ip := newLimiter(nil, true).clientIP(r); ip != "203.0.113.7" {
		t.Errorf("trusted proxy: %q", ip)
	}
	if ip := newLimiter(nil, true).clientIP(request("[::1]:9", "")); ip != "::1" {
		t.Errorf("no header: %q", ip)
	}
}

func TestFailOpen(t *testing.T) {
	l := newLimiter(&fakeCounter{err: errors.New("redis down")}, false)
	if _, ok := l.Allow(request("10.0.0.1:1", ""), "a@example.com"); !ok {
		t.Fatal("must allow when the store is down")
	}
}
