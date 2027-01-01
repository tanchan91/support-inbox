package database

import (
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
)

// NewRedis does not ping: Redis is only auxiliary, and the process must run without it.
func NewRedis(url string) (*redis.Client, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("redis config: %w", err)
	}
	// By default go-redis ignores the context deadline during network reads and writes.
	// Turn this on so a hung Redis cannot keep a request waiting past our deadline.
	opts.ContextTimeoutEnabled = true
	opts.DialTimeout = time.Second
	// A feature only for Redis Cloud/Enterprise; disabled to avoid warning logs.
	opts.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
	return redis.NewClient(opts), nil
}
