// Package ttlworker provides a background worker for purging expired data from the database.
package ttlworker

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// partitionPattern matches partition names like "ploy.logs_2025_10" and extracts year and month.
// partitionPattern enforces month range 01..12 to avoid mis-parsing invalid names
// like 00 or 13, which Go's time.Date would otherwise normalize to adjacent months.
var partitionPattern = regexp.MustCompile(`^ploy\.(\w+)_(\d{4})_(0[1-9]|1[0-2])$`)

func (w *Worker) dropOldNodeMetricsPartitions(ctx context.Context, cutoff time.Time) error {
	partitions, err := w.store.ListNodeMetricsPartitions(ctx)
	if err != nil {
		return fmt.Errorf("list node metrics partitions: %w", err)
	}

	droppedCount := 0
	for _, partName := range partitions {
		// Parse partition name to extract year and month.
		matches := partitionPattern.FindStringSubmatch(partName)
		if len(matches) != 4 {
			// Not a recognized partition pattern; skip.
			w.logger.Warn("partition-dropper: unrecognized partition name", "partition", partName)
			continue
		}

		// matches[1] = table name, matches[2] = year, matches[3] = month
		year, err := strconv.Atoi(matches[2])
		if err != nil {
			w.logger.Warn("partition-dropper: invalid year in partition", "partition", partName, "err", err)
			continue
		}
		month, err := strconv.Atoi(matches[3])
		if err != nil {
			w.logger.Warn("partition-dropper: invalid month in partition", "partition", partName, "err", err)
			continue
		}

		// Calculate the end of the partition month (start of next month).
		partitionEnd := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)

		// If the partition end is before the cutoff, the entire partition is expired.
		if partitionEnd.Before(cutoff) {
			// Drop the partition.
			dropSQL := fmt.Sprintf("DROP TABLE IF EXISTS %s CASCADE", partName)
			if _, err := w.store.Pool().Exec(ctx, dropSQL); err != nil {
				w.logger.Error("partition-dropper: failed to drop partition", "partition", partName, "err", err)
				continue
			}
			w.logger.Info("partition-dropper: dropped partition", "partition", partName)
			droppedCount++
		}
	}

	if droppedCount > 0 {
		w.logger.Info("partition-dropper: dropped partitions", "count", droppedCount)
	}

	return nil
}
