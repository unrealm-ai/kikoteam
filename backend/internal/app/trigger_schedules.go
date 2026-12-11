package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
)

func startTriggerScheduleInitialization(ctx context.Context, store *repository.Store, log *slog.Logger, hubToken string) func() {
	if hubToken == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runRuntimeLane(ctx, nil, time.Second, "trigger.schedule_initialization_unavailable", func(work context.Context) error {
			return store.InitializeTriggerSchedules(work, func(retry repository.TriggerScheduleInitRetry) {
				log.WarnContext(work, "Schedule initialization deferred", "event", "trigger.schedule_initialization_deferred",
					"schedule_id", retry.ScheduleID, "version", retry.Version, "error_code", retry.Code, "retry_at", retry.RetryAt)
			})
		}, log)
	}()
	return func() { cancel(); <-done }
}
