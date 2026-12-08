package ttlworker

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

type metricsStore struct {
	mockStore
	partition string
	err       error
}

func (s *metricsStore) ListNodeMetricsPartitions(context.Context) ([]string, error) {
	return []string{s.partition}, s.err
}

func (s *metricsStore) Pool() *pgxpool.Pool { return &pgxpool.Pool{} }

func TestWorkerKeepsCurrentMetricsPartition(t *testing.T) {
	s := &metricsStore{partition: "ploy.node_metrics_2999_01"}
	w, err := New(Options{Store: s})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerReportsMetricsListingFailure(t *testing.T) {
	s := &metricsStore{err: errors.New("list failed")}
	w, err := New(Options{Store: s})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Run(context.Background()); !errors.Is(err, s.err) {
		t.Fatalf("Run() error = %v, want %v", err, s.err)
	}
}
