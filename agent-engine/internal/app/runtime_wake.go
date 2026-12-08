package app

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/integration"
	"github.com/unrealm-ai/kikoteam/agent-engine/internal/runtime"
)

type sessionWake struct {
	session  string
	discover bool
}

type residentSession struct {
	wake chan struct{}
	done chan struct{}
}

func watchRuntimeWake(ctx context.Context, dsn string, wake chan<- sessionWake, log *slog.Logger) {
	for ctx.Err() == nil {
		err := listenRuntimeWake(ctx, dsn, wake)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Warn("Runtime wake disconnected; scanning durable state", "event", "engine.runtime_wake_unavailable", "error_code", "listen_unavailable")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func listenRuntimeWake(ctx context.Context, dsn string, wake chan<- sessionWake) error {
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
	_, err = conn.Exec(setup, "LISTEN kiko_runtime_input_v1; LISTEN kiko_runtime_session_v1")
	cancel()
	if err != nil {
		return err
	}
	signalSession(wake, sessionWake{discover: true}) // Recover commits made before subscription.
	for {
		event, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		signalSession(wake, sessionWake{session: event.Payload, discover: event.Channel == "kiko_runtime_session_v1"})
	}
}

func signalSession(wake chan<- sessionWake, event sessionWake) {
	select {
	case wake <- event:
	default: // The authoritative database will be checked by the fallback scan.
	}
}

func discoverRuntime(ctx context.Context, ready *atomic.Bool, wake <-chan sessionWake, backend *integration.Backend, worker *runtime.Worker, log *slog.Logger) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var workers sync.WaitGroup
	defer workers.Wait()
	running := map[string]residentSession{} // keyed by fenced assignment ID, not just session
	bySession := map[string]string{}
	refresh := true
	for ctx.Err() == nil {
		if refresh && ready.Load() {
			findAssignments(ctx, backend, worker, &workers, running, bySession, log)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh = true
		case event := <-wake:
			refresh = notifyResident(event.session, running, bySession) || event.discover
			// One database read is enough for a burst of committed hints.
			for range len(wake) {
				event = <-wake
				refresh = notifyResident(event.session, running, bySession) || event.discover || refresh
			}
		}
	}
}

func notifyResident(session string, running map[string]residentSession, bySession map[string]string) bool {
	if live, ok := running[bySession[session]]; ok && session != "" {
		select {
		case <-live.done:
			return true
		default:
		}
		select {
		case live.wake <- struct{}{}:
		default:
		}
		return false
	}
	return true
}

func findAssignments(ctx context.Context, backend *integration.Backend, worker *runtime.Worker, workers *sync.WaitGroup, running map[string]residentSession, bySession map[string]string, log *slog.Logger) {
	assignments, err := backend.Assignments(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Warn("Runtime assignment reads temporarily unavailable", "event", "engine.assignments_unavailable", "error_code", "assignment_read_failed")
		}
		return
	}
	for assignment, live := range running {
		select {
		case <-live.done:
			delete(running, assignment)
		default:
		}
	}
	for session, assignment := range bySession {
		if _, ok := running[assignment]; !ok {
			delete(bySession, session)
		}
	}
	for _, assignment := range assignments {
		if live, ok := running[assignment.AssignmentID]; ok {
			select {
			case <-live.done:
			default:
				continue
			}
		}
		live := residentSession{wake: make(chan struct{}, 1), done: make(chan struct{})}
		running[assignment.AssignmentID] = live
		bySession[assignment.SessionID] = assignment.AssignmentID
		log.Info("Runtime assignment discovered", "event", "engine.assignment_discovered",
			"session_id", assignment.SessionID, "assignment_id", assignment.AssignmentID, "generation", assignment.Generation)
		workers.Go(func() {
			defer close(live.done)
			worker.Run(ctx, assignment, live.wake)
		})
	}
}

func reapRuntime(ctx context.Context, sandboxes *runtime.Sandboxes, log *slog.Logger) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := sandboxes.Reap(ctx); err != nil && ctx.Err() == nil {
			log.Warn("Sandbox reclamation pending", "event", "sandbox.reclaim_pending", "error_code", "sandbox_reclaim_pending")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
