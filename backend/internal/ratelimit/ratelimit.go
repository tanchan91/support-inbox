// Package ratelimit đếm số lần đăng nhập sai trong Redis.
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

// counter tách riêng để test được quyết định chặn mà không cần Redis.
type counter interface {
	// hit tăng bộ đếm và trả về giá trị mới cùng thời gian còn lại của cửa sổ.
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

// Allow tính lần thử này ngay trước khi kiểm tra mật khẩu, thay vì đọc bộ đếm rồi
// tăng sau khi sai: nhiều request gửi cùng lúc sẽ cùng đọc thấy "chưa quá hạn mức".
// Đăng nhập đúng thì Reset, nên bộ đếm vẫn chỉ phản ánh các lần sai.
func (l *Limiter) Allow(r *http.Request, email string) (retryAfter time.Duration, ok bool) {
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	n, ttl, err := l.counter.hit(ctx, l.key(r, email))
	if err != nil {
		// Redis chết thì bỏ qua giới hạn: thà nới lỏng tạm thời còn hơn không ai đăng nhập được.
		l.logger.Warn("login rate limit unavailable", "error", err)
		return 0, true
	}
	if n > maxFailures {
		return ttl, false
	}
	return 0, true
}

func (l *Limiter) Reset(r *http.Request, email string) {
	// Mật khẩu đã đúng: client ngắt kết nối cũng không nên giữ lại bộ đếm.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), timeout)
	defer cancel()
	if err := l.counter.del(ctx, l.key(r, email)); err != nil {
		l.logger.Warn("reset login rate limit", "error", err)
	}
}

// key đếm theo cặp (IP, email) để kẻ xấu không khoá được tài khoản của người khác.
// Băm để email không nằm dạng rõ trong Redis.
func (l *Limiter) key(r *http.Request, email string) string {
	sum := sha256.Sum256([]byte(l.clientIP(r) + "\x00" + email))
	return l.prefix + hex.EncodeToString(sum[:])
}

// clientIP chỉ tin X-Real-IP khi biết chắc có reverse proxy đứng trước và ghi đè
// header này. Nếu client nối thẳng tới API thì header là do họ tự đặt, đổi giá trị
// mỗi lần là thoát giới hạn.
func (l *Limiter) clientIP(r *http.Request) string {
	if l.trustProxy {
		if ip := r.Header.Get("X-Real-IP"); ip != "" {
			return ip
		}
	}
	// RemoteAddr có kèm cổng, mà cổng đổi theo từng kết nối.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type redisCounter struct{ rdb *redis.Client }

// Script chạy nguyên khối trong Redis. Nếu gọi INCR rồi EXPIRE riêng, tiến trình
// chết ở giữa sẽ để lại key không có hạn, tức là khoá vĩnh viễn.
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
