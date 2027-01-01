package inbox

import (
	"context"
	"fmt"
	"slices"
	"time"
)

const backfillBatch = 1000

type ticketTimes interface {
	CreatedAt(ctx context.Context, ids []int64) (map[int64]time.Time, error)
}

type messageTimes interface {
	TicketsWithoutCreatedAt(ctx context.Context) ([]int64, error)
	SetTicketCreatedAt(ctx context.Context, times map[int64]time.Time) (int64, error)
}

// BackfillTicketCreatedAt fills ticketCreatedAt on messages stored before the field
// existed, and returns how many it changed. It can stop anywhere and run again: only
// messages without the field are touched, and when there are none it costs one index seek.
func BackfillTicketCreatedAt(ctx context.Context, tickets ticketTimes, messages messageTimes) (int64, error) {
	ids, err := messages.TicketsWithoutCreatedAt(ctx)
	if err != nil {
		return 0, fmt.Errorf("find messages: %w", err)
	}
	var total int64
	for batch := range slices.Chunk(ids, backfillBatch) {
		times, err := tickets.CreatedAt(ctx, batch)
		if err != nil {
			return total, fmt.Errorf("read tickets: %w", err)
		}
		n, err := messages.SetTicketCreatedAt(ctx, times)
		if err != nil {
			return total, fmt.Errorf("update messages: %w", err)
		}
		total += n
	}
	return total, nil
}
