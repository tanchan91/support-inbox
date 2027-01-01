// Package metrics holds the values that are read when Prometheus asks for them. Counters
// and histograms live next to the code that updates them. See docs/monitoring.md.
package metrics

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"support-inbox/backend/internal/conversation"
)

// readTimeout is shorter than Prometheus's scrape timeout, so that a hanging database
// does not take the other metrics of the process down with it.
const readTimeout = 2 * time.Second

// Pool exports the state of the PostgreSQL pool. Call it once per process.
func Pool(pool *pgxpool.Pool) {
	for state, read := range map[string]func(*pgxpool.Stat) int32{
		"in_use": (*pgxpool.Stat).AcquiredConns,
		"idle":   (*pgxpool.Stat).IdleConns,
		"max":    (*pgxpool.Stat).MaxConns,
	} {
		promauto.NewGaugeFunc(prometheus.GaugeOpts{
			Name:        "db_pool_connections",
			Help:        "PostgreSQL connections in the pool.",
			ConstLabels: prometheus.Labels{"state": state},
		}, func() float64 { return float64(read(pool.Stat())) })
	}
	promauto.NewCounterFunc(prometheus.CounterOpts{
		Name: "db_pool_wait_seconds_total",
		Help: "Total time spent waiting for a free PostgreSQL connection.",
	}, func() float64 { return pool.Stat().EmptyAcquireWaitTime().Seconds() })
}

// Deliveries is the part of conversation.Repo that PendingDeliveries reads.
type Deliveries interface {
	CountPending(ctx context.Context) (int64, error)
	OldestPending(ctx context.Context) (time.Time, error)
}

// PendingDeliveries exports the replies waiting to be sent.
func PendingDeliveries(source Deliveries, logger *slog.Logger) {
	prometheus.MustRegister(newPending(source, logger))
}

// DraftCounts is the part of draft.Repo that DraftOutcomes reads.
type DraftCounts interface {
	OutcomeCounts(ctx context.Context) (map[string]int64, error)
}

// DraftOutcomes exports what agents did with the drafts.
func DraftOutcomes(source DraftCounts, logger *slog.Logger) {
	prometheus.MustRegister(newOutcomes(source, logger))
}

// A value that cannot be read is left out rather than reported as 0 or as a collector
// error, which would fail the whole scrape.

type pending struct {
	source        Deliveries
	logger        *slog.Logger
	count, oldest *prometheus.Desc
}

func newPending(source Deliveries, logger *slog.Logger) *pending {
	return &pending{
		source: source,
		logger: logger,
		count:  prometheus.NewDesc("deliveries_pending", "Replies waiting to be sent.", nil, nil),
		oldest: prometheus.NewDesc("deliveries_oldest_pending_seconds", "Age of the reply that has waited longest, 0 when none.", nil, nil),
	}
}

func (p *pending) Describe(ch chan<- *prometheus.Desc) {
	ch <- p.count
	ch <- p.oldest
}

func (p *pending) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()

	n, err := p.source.CountPending(ctx)
	if err != nil {
		p.logger.Warn("read pending deliveries", "error", err)
		return
	}
	ch <- prometheus.MustNewConstMetric(p.count, prometheus.GaugeValue, float64(n))

	var age float64
	created, err := p.source.OldestPending(ctx)
	switch {
	case err == nil:
		age = time.Since(created).Seconds()
	case !errors.Is(err, conversation.ErrNotFound):
		p.logger.Warn("read oldest pending delivery", "error", err)
		return
	}
	ch <- prometheus.MustNewConstMetric(p.oldest, prometheus.GaugeValue, age)
}

type outcomes struct {
	source DraftCounts
	logger *slog.Logger
	desc   *prometheus.Desc
}

func newOutcomes(source DraftCounts, logger *slog.Logger) *outcomes {
	return &outcomes{
		source: source,
		logger: logger,
		desc:   prometheus.NewDesc("draft_outcomes", "Drafts by what the agent did with them.", []string{"outcome"}, nil),
	}
}

func (o *outcomes) Describe(ch chan<- *prometheus.Desc) { ch <- o.desc }

func (o *outcomes) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()

	counts, err := o.source.OutcomeCounts(ctx)
	if err != nil {
		o.logger.Warn("read draft outcomes", "error", err)
		return
	}
	for outcome, n := range counts {
		ch <- prometheus.MustNewConstMetric(o.desc, prometheus.GaugeValue, float64(n), outcome)
	}
}
