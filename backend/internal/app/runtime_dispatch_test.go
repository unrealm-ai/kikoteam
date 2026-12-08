package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestRuntimeDispatchWakeDoesNotWaitForRepair(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	wake := make(chan struct{}, 1)
	repairStarted := make(chan struct{})
	dispatch := make(chan struct{}, 4)
	repairDone, dispatchDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(repairDone)
		runRuntimeRepairs(ctx, log, func(ctx context.Context) error {
			close(repairStarted)
			<-ctx.Done()
			return ctx.Err()
		}, nopRuntimeStage)
	}()
	go func() {
		defer close(dispatchDone)
		runRuntimeDispatch(ctx, wake, func(context.Context) error {
			dispatch <- struct{}{}
			return nil
		}, log)
	}()
	defer func() { cancel(); <-repairDone; <-dispatchDone }()
	waitRuntimeTestSignal(t, ctx, repairStarted, "repair never started")
	waitRuntimeTestSignal(t, ctx, dispatch, "initial dispatch waited on repair")
	signalDispatch(wake)
	waitRuntimeTestSignal(t, ctx, dispatch, "commit wake was not processed independently of repair")
}
func TestRuntimeLaneReconcilesWithoutAnyWake(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	scanned := make(chan struct{}, 2)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runRuntimeLane(ctx, nil, 5*time.Millisecond, "fixture", func(context.Context) error {
			signalDispatch(scanned)
			return nil
		}, log)
	}()
	defer func() { cancel(); <-done }()
	waitRuntimeTestSignal(t, ctx, scanned, "initial scan missing")
	waitRuntimeTestSignal(t, ctx, scanned, "durable queue is not reconciled without a notification")
}

func nopRuntimeStage(context.Context) error { return nil }
func waitRuntimeTestSignal(t *testing.T, ctx context.Context, signal <-chan struct{}, reason string) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatal(reason)
	}
}

func TestRuntimeDispatchListenerRoutesSeparateWakeLanes(t *testing.T) {
	dsn := os.Getenv("BACKEND_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("BACKEND_TEST_DATABASE_URL required for real PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	input, boundary, reply := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := listenRuntimeDispatch(ctx, dsn, input, boundary, func() { signalDispatch(reply) }); err != nil && ctx.Err() == nil {
			t.Errorf("runtime listener failed: %v", err)
		}
	}()
	defer func() { cancel(); <-done }()
	for _, ch := range []<-chan struct{}{input, boundary, reply} {
		waitRuntimeTestSignal(t, ctx, ch, "no reconnect catch-up scan")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := conn.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	for _, scenario := range []struct {
		name string
		ch   <-chan struct{}
	}{
		{"kiko_runtime_input_v1", input},
		{"kiko_runtime_boundary_v1", boundary},
		{"kiko_channel_materialize_v1", reply},
	} {
		if _, err = conn.Exec(ctx, "SELECT pg_notify($1, '')", scenario.name); err != nil {
			t.Fatal(err)
		}
		waitRuntimeTestSignal(t, ctx, scenario.ch, "misrouted "+scenario.name)
	}
}
