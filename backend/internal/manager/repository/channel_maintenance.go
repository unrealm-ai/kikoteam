package repository

import (
	"context"
	"time"
)

const channelMaintenanceBatch = 50

// Each statement commits independently of normal claims. A maintenance error
// is retried by the next poll without discarding an unrelated healthy claim.
func (s *Store) runChannelMaintenance(ctx context.Context, stage, query string, args ...any) {
	step, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if _, err := s.DB.ExecContext(step, query, args...); err != nil && ctx.Err() == nil {
		s.channelLog(ctx, "channel.maintenance_retry", "stage", stage, "error_code", channelErrorCode(err))
	}
}

// Keep a contended row from consuming an entire materialization stage.
func runChannelMaterializationItem(ctx context.Context, run func(context.Context) error) error {
	step, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	return run(step)
}
