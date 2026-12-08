// Package ttlworker provides a background worker for purging expired data from the database.
package ttlworker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/iw2rmb/ploy/internal/store"
)

// ErrNilStore is returned when New is called with a nil Store.
var ErrNilStore = errors.New("ttlworker: store is required")

// Options configures the TTL worker.
type Options struct {
	// Store is the database store for executing TTL cleanup queries.
	Store store.Store
	// TTL is the retention period for monthly node metrics partitions. Default: 30 days.
	TTL time.Duration
	// Interval is how often the worker runs. Default: 1 hour.
	Interval time.Duration
	// Logger is used for structured logging. If nil, a default logger is used.
	Logger *slog.Logger
}

// Worker is a background task that purges expired data from the database.
type Worker struct {
	store    store.Store
	ttl      time.Duration
	interval time.Duration
	logger   *slog.Logger
}

// New constructs a new TTL worker.
// Returns ErrNilStore if opts.Store is nil.
func New(opts Options) (*Worker, error) {
	if opts.Store == nil {
		return nil, ErrNilStore
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour // 30 days default
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = time.Hour // 1 hour default
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{
		store:    opts.Store,
		ttl:      ttl,
		interval: interval,
		logger:   logger,
	}, nil
}

// Name returns the task name for the scheduler.
func (w *Worker) Name() string {
	return "ttl-worker"
}

// Interval returns how often the task should run.
func (w *Worker) Interval() time.Duration {
	return w.interval
}

func (w *Worker) Run(ctx context.Context) error {
	if w == nil || w.store == nil || w.store.Pool() == nil {
		return nil
	}
	return w.dropOldNodeMetricsPartitions(ctx, time.Now().Add(-w.ttl))
}
