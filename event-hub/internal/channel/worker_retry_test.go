package channel

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestChannelWorkerBackoffBoundedAndReset(t *testing.T) {
	var log bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&log, nil))
	var retry workerRetry
	transient := workerFailure("reply", "claim", &BackendError{Status: 503})
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		got, err := retry.next(t.Context(), logger, transient)
		if err != nil || got != want*time.Second {
			t.Fatalf("retry delay = %s, %v; want %s", got, err, want*time.Second)
		}
	}
	for _, want := range []string{`"event":"channel.worker_retry"`, `"worker":"reply"`, `"operation":"claim"`, `"http_status":503`, `"attempt":7`, `"retry_ms":30000`} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log missing %s", want)
		}
	}
	if _, err := retry.next(t.Context(), logger, nil); err != nil {
		t.Fatal(err)
	}
	if delay, err := retry.next(t.Context(), logger, transient); err != nil || delay != time.Second {
		t.Fatalf("backoff not reset: %s %v", delay, err)
	}
	for _, fatal := range []error{backendInvalidResponse, &BackendError{Status: 401}, errors.New("target mismatch")} {
		if _, err := retry.next(t.Context(), logger, fatal); !errors.Is(err, fatal) {
			t.Errorf("fatal error masked: %v -> %v", fatal, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := retry.next(ctx, logger, transient); !errors.Is(err, context.Canceled) {
		t.Fatalf("ignored canceled elected context: %v", err)
	}
}

func TestChannelWorkerTemporaryItemFailureDoesNotHoldOtherLeasedJobs(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	delivered := make(chan string, 2)
	done := make(chan error, 1)
	go func() {
		done <- runChannelPoll(ctx, &Backend{}, "group_checks", func(context.Context) ([]string, error) {
			return []string{"A", "B"}, nil
		}, func(_ context.Context, item string) error {
			delivered <- item
			if item == "A" {
				return &BackendError{Status: 503}
			}
			return nil
		})
	}()
	for _, want := range []string{"A", "B"} {
		select {
		case got := <-delivered:
			if got != want {
				t.Fatalf("unexpected item: %s, want %s", got, want)
			}
		case err := <-done:
			t.Fatalf("local failure stopped the worker: %v", err)
		case <-ctx.Done():
			t.Fatal("unrelated leased work did not progress")
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("worker did not stop during backoff: %v", err)
	}
}
