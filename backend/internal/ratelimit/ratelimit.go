// Package ratelimit counts failed login attempts in Redis.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	maxFailures = 5
	window      = 15 * time.Minute
	timeout     = 200 * time.Millisecond
)

// counter is separate so the blocking decision can be tested without Redis.
type counter interface {
	// hit increments the counter and returns the new value and the time left in the window.
	hit(ctx context.Context, key string) (int64, time.Duration, error)
	del(ctx context.Context, key string) error
}

type Limiter struct {
	counter    counter
	prefix     string
	trustProxy bool
	logger     *slog.Logger
}

func New(rdb *redis.Client, prefix string, trustProxy bool, logger *slog.Logger) *Limiter {
	return &Limiter{counter: redisCounter{rdb}, prefix: prefix, trustProxy: trustProxy, logger: logger}
}

// Allow counts this attempt before the password is checked, instead of reading the
// counter and incrementing after a failure: many requests sent at once would all read
// "not over the limit yet". A successful login calls Reset, so the counter still
// reflects only failed attempts.
func (l *Limiter) Allow(r *http.Request, email string) (retryAfter time.Duration, ok bool) {
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	n, ttl, err := l.counter.hit(ctx, l.key(r, email))
	if err != nil {
		// If Redis is down, skip the limit: being lenient for a while is better than
		// nobody being able to log in.
		l.logger.Warn("login rate limit unavailable", "error", err)
		return 0, true
	}
	if n > maxFailures {
		return ttl, false
	}
	return 0, true
}

func (l *Limiter) Reset(r *http.Request, email string) {
	// The password was correct: even if the client disconnects, do not keep the counter.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), timeout)
	defer cancel()
	if err := l.counter.del(ctx, l.key(r, email)); err != nil {
		l.logger.Warn("reset login rate limit", "error", err)
	}
}

// key counts per (IP, email) pair so an attacker cannot lock someone else's account.
// It is hashed so the email is not stored in plain text in Redis.
func (l *Limiter) key(r *http.Request, email string) string {
	sum := sha256.Sum256([]byte(l.clientIP(r) + "\x00" + email))
	return l.prefix + hex.EncodeToString(sum[:])
}

// clientIP trusts X-Real-IP only when we know a reverse proxy sits in front and
// overwrites the header. A client connected directly to the API sets the header itself,
// and could escape the limit by changing the value every time.
func (l *Limiter) clientIP(r *http.Request) string {
	if l.trustProxy {
		if ip := r.Header.Get("X-Real-IP"); ip != "" {
			return ip
		}
	}
	// RemoteAddr includes the port, and the port changes with every connection.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type redisCounter struct{ rdb *redis.Client }

// The script runs atomically in Redis. With separate INCR and EXPIRE calls, a process
// dying in between would leave a key with no expiry, which means a permanent lock.
var hitScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then
	redis.call('PEXPIRE', KEYS[1], ARGV[1])
	ttl = tonumber(ARGV[1])
end
return {n, ttl}
`)

func (c redisCounter) hit(ctx context.Context, key string) (int64, time.Duration, error) {
	res, err := hitScript.Run(ctx, c.rdb, []string{key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return 0, 0, err
	}
	return res[0], time.Duration(res[1]) * time.Millisecond, nil
}

func (c redisCounter) del(ctx context.Context, key string) error {
	return c.rdb.Del(ctx, key).Err()
}
