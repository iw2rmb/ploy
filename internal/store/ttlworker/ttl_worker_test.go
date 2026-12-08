package ttlworker

import (
	"errors"
	"testing"
	"time"

	"github.com/iw2rmb/ploy/internal/store"
)

type mockStore struct{ store.Store }

func TestNew(t *testing.T) {
	customTTL := 7 * 24 * time.Hour
	customInterval := 30 * time.Minute
	tests := []struct {
		name         string
		opts         Options
		wantErr      error
		wantTTL      time.Duration
		wantInterval time.Duration
	}{
		{
			name:    "nil store returns error",
			opts:    Options{},
			wantErr: ErrNilStore,
		},
		{
			name:         "defaults",
			opts:         Options{Store: &mockStore{}},
			wantTTL:      30 * 24 * time.Hour,
			wantInterval: time.Hour,
		},
		{
			name:         "custom TTL and interval",
			opts:         Options{Store: &mockStore{}, TTL: customTTL, Interval: customInterval},
			wantTTL:      customTTL,
			wantInterval: customInterval,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			worker, err := New(tt.opts)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("New() error=%v, want %v", err, tt.wantErr)
				}
				if worker != nil {
					t.Fatalf("New() worker=%v, want nil", worker)
				}
				return
			}
			if err != nil {
				t.Fatalf("New() failed: %v", err)
			}
			if worker.Name() != "ttl-worker" {
				t.Fatalf("Name()=%q, want ttl-worker", worker.Name())
			}
			if worker.ttl != tt.wantTTL {
				t.Fatalf("ttl=%v, want %v", worker.ttl, tt.wantTTL)
			}
			if worker.Interval() != tt.wantInterval {
				t.Fatalf("Interval()=%v, want %v", worker.Interval(), tt.wantInterval)
			}
		})
	}
}
