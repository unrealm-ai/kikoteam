package scheduler

import (
	"context"
	"errors"
	"github.com/unrealm-ai/kikoteam/event-hub/internal/channel"
	"github.com/unrealm-ai/kikoteam/event-hub/internal/election"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

type TriggerScheduleBackend interface {
	PollTriggerSchedules(context.Context) (channel.TriggerSchedules, error)
	TickTriggerSchedule(context.Context, channel.TriggerSchedule, time.Time) error
}

// Manager owns persisted plans and atomic occurrence admission. Leader loss
// cancels this loop; competing/stale ticks are fenced by binding version+due.
type Triggers struct {
	Backend  TriggerScheduleBackend
	Logger   *slog.Logger
	Interval time.Duration
}

func (*Triggers) Recover(context.Context, *election.Session) error { return nil }
func (w *Triggers) Run(ctx context.Context, _ *election.Session) error {
	interval := w.Interval
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var started time.Time
	for {
		if ctx.Err() != nil {
			return nil
		}
		if err := w.tick(ctx, &started); err != nil && ctx.Err() == nil && w.Logger != nil {
			w.Logger.Warn("Trigger schedules pending", "event", "trigger.schedule_retry")
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
func (w *Triggers) tick(ctx context.Context, started *time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pollStarted := time.Now()
	batch, err := w.Backend.PollTriggerSchedules(ctx)
	if err != nil {
		return err
	}
	if batch.ServerTime.IsZero() {
		return errors.New("missing scheduler server time")
	}
	if w.Logger != nil && len(batch.Items) > 0 {
		w.Logger.InfoContext(ctx, "Schedule candidates loaded", "event", "trigger.schedule_poll",
			"count", len(batch.Items), "server_time", batch.ServerTime, "duration_ms", time.Since(pollStarted).Milliseconds())
	}
	if started.IsZero() {
		*started = batch.ServerTime
	}
	return w.dispatchDue(ctx, batch, *started)
}

const maxConcurrentScheduleTicks = 4

func (w *Triggers) dispatchDue(ctx context.Context, batch channel.TriggerSchedules, started time.Time) error {
	due := make([]channel.TriggerSchedule, 0, len(batch.Items))
	for _, item := range batch.Items {
		// Also tolerate a scan from an older Backend during rolling upgrades.
		if !item.NextDue.After(batch.ServerTime) {
			due = append(due, item)
		}
	}
	workers := min(maxConcurrentScheduleTicks, len(due))
	errs := make([]error, len(due))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(due) {
					return
				}
				errs[i] = w.Backend.TickTriggerSchedule(ctx, due[i], started)
			}
		})
	}
	wg.Wait()
	return errors.Join(errors.Join(errs...), ctx.Err())
}
