package assistant

import (
	"context"
	"sync"
	"time"
)

// Limiter spaces model calls evenly, so that any minute holds at most the allowed number.
type Limiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

func NewLimiter(perMinute int) *Limiter {
	return &Limiter{interval: time.Minute / time.Duration(perMinute)}
}

// Wait blocks until a call may be made. It fails at once, without using up a turn, when
// that would be after ctx's deadline.
func (l *Limiter) Wait(ctx context.Context) error {
	l.mu.Lock()
	at := time.Now()
	if l.next.After(at) {
		at = l.next
	}
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(at) {
		l.mu.Unlock()
		return context.DeadlineExceeded
	}
	l.next = at.Add(l.interval)
	l.mu.Unlock()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(at)):
		return nil
	}
}
