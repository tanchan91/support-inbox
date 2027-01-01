package realtime

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"support-inbox/backend/internal/database"
)

// A hung Redis (accepts connections but never answers) is worse than a stopped one:
// only a deadline rescues whoever is waiting.
func TestPublishToHungRedisReturnsQuickly(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	rdb, err := database.NewRedis("redis://" + listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()

	publisher := NewPublisher(rdb, "test", slog.New(slog.DiscardHandler))
	for range 3 {
		start := time.Now()
		publisher.TicketChanged(context.Background(), 1)
		if took := time.Since(start); took > 500*time.Millisecond {
			t.Fatalf("publish took %v", took)
		}
	}
}
