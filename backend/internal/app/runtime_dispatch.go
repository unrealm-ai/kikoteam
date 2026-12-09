package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
)

func loadRuntimeToken() (string, error) {
	token := os.Getenv("KIKO_ENGINE_TOKEN")
	if token != "" && len(token) < 32 {
		return "", errors.New("invalid runtime credential")
	}
	return token, nil
}
func startRuntimeDispatch(ctx context.Context, store *repository.Store, log *slog.Logger, token, dsn string, wakeReplies func()) func() {
	if token == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	wake := make(chan struct{}, 1)
	boundaryWake := make(chan struct{}, 1)
	listened := make(chan struct{})
	go func() {
		defer close(listened)
		watchRuntimeDispatch(ctx, dsn, wake, boundaryWake, wakeReplies, log)
	}()
	dispatched := make(chan struct{})
	go func() {
		defer close(dispatched)
		runRuntimeDispatch(ctx, wake, func(work context.Context) error {
			committed := 0
			err := store.DispatchObserved(work, func(v repository.DispatchObservation) {
				committed++
				fields := []any{"event", "runtime.assignment_committed", "session_id", v.SessionID, "assignment_id", v.AssignmentID,
					"engine_id", v.EngineID, "reservation_ms", time.Since(v.ReservationStartedAt).Milliseconds()}
				if v.QueuedAt != nil && v.QueuedInputID != nil {
					fields = append(fields, "oldest_queued_input_id", *v.QueuedInputID, "oldest_queue_wait_ms", max(0, time.Since(*v.QueuedAt).Milliseconds()))
				}
				log.Info("Runtime assignment committed", fields...)
			})
			if committed >= 100 { // A full page made progress; keep draining without the fallback delay.
				signalDispatch(wake)
			}
			return err
		}, log)
	}()
	boundaries := make(chan struct{})
	go func() {
		defer close(boundaries)
		runRuntimeLane(ctx, boundaryWake, time.Second, "runtime.card_handoff_repair_failed", store.ReconcileCardHandoffs, log)
	}()
	processReceipts := make(chan struct{})
	go func() {
		defer close(processReceipts)
		runRuntimeLane(ctx, nil, time.Second, "runtime.process_receipt_repair_failed", store.ReconcileProcessCompletions, log)
	}()
	repaired := make(chan struct{})
	go func() {
		defer close(repaired)
		runRuntimeRepairs(ctx, log, store.ReconcileWorkItems, store.ReconcileWorkProgress)
	}()
	return func() {
		cancel()
		<-listened
		<-dispatched
		<-boundaries
		<-repaired
		<-processReceipts
	}
}

func signalDispatch(wake chan<- struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

func watchRuntimeDispatch(ctx context.Context, dsn string, wake, boundaryWake chan<- struct{}, wakeReplies func(), log *slog.Logger) {
	for ctx.Err() == nil {
		err := listenRuntimeDispatch(ctx, dsn, wake, boundaryWake, wakeReplies)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Warn("Dispatch wake disconnected; scanning durable queue", "event", "runtime.dispatch_wake_unavailable", "error_code", "listen_unavailable")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func listenRuntimeDispatch(ctx context.Context, dsn string, wake, boundaryWake chan<- struct{}, wakeReplies func()) error {
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, err := pgx.Connect(setup, dsn)
	if err != nil {
		cancel()
		return err
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer stop()
		_ = conn.Close(cleanup) //nolint:errcheck // Broken listeners are replaced on the next attempt.
	}()
	_, err = conn.Exec(setup, "LISTEN kiko_runtime_input_v1; LISTEN kiko_runtime_boundary_v1; LISTEN kiko_channel_materialize_v1")
	cancel()
	if err != nil {
		return err
	}
	signalDispatch(wake) // Catch writes made while the subscription was offline.
	signalDispatch(boundaryWake)
	if wakeReplies != nil {
		wakeReplies()
	}
	for {
		event, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		switch event.Channel {
		case "kiko_runtime_input_v1":
			signalDispatch(wake)
		case "kiko_runtime_boundary_v1":
			signalDispatch(boundaryWake)
		case "kiko_channel_materialize_v1":
			if wakeReplies != nil {
				wakeReplies()
			}
		}
	}
}

func runRuntimeDispatch(ctx context.Context, wake <-chan struct{}, dispatch func(context.Context) error, log *slog.Logger) {
	runRuntimeLane(ctx, wake, 3*time.Second, "runtime.dispatch_failed", dispatch, log)
}

func runRuntimeLane(ctx context.Context, wake <-chan struct{}, interval time.Duration, event string, run func(context.Context) error, log *slog.Logger) {
	fallback := time.NewTicker(interval)
	defer fallback.Stop()
	for ctx.Err() == nil {
		runtimeStage(ctx, log, event, run)
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-fallback.C:
		}
	}
}

func runRuntimeRepairs(ctx context.Context, log *slog.Logger, legacy, progress func(context.Context) error) {
	fallback := time.NewTicker(time.Second)
	defer fallback.Stop()
	for ctx.Err() == nil {
		runtimeStage(ctx, log, "runtime.legacy_work_repair_failed", legacy)
		runtimeStage(ctx, log, "runtime.work_progress_repair_failed", progress)
		select {
		case <-ctx.Done():
			return
		case <-fallback.C:
		}
	}
}

func runtimeStage(ctx context.Context, log *slog.Logger, event string, run func(context.Context) error) {
	if ctx.Err() != nil {
		return
	}
	work, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if err := run(work); err != nil && ctx.Err() == nil {
		log.Warn("Runtime maintenance temporarily unavailable", "event", event, "error_code", "maintenance_stage_failed")
	}
}
