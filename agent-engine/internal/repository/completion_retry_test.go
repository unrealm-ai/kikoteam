package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRetryTurnCompletionRetriesOnlyKnownRollbacks(t *testing.T) {
	deadlock := fmt.Errorf("finish: %w", &pgconn.PgError{Code: "40P01"})
	for _, tc := range []struct {
		name  string
		first error
		calls int
	}{
		{"deadlock", deadlock, 2},
		{"connection state uncertain", &pgconn.PgError{Code: "08006"}, 1},
		{"assignment changed", ErrStale, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := retryTurnCompletion(t.Context(), func() error {
				calls++
				if calls == 1 {
					return tc.first
				}
				return nil
			})
			if calls != tc.calls || (tc.calls > 1 && err != nil) || (tc.calls == 1 && !errors.Is(err, tc.first)) {
				t.Fatalf("completion attempts=%d, err=%v", calls, err)
			}
		})
	}
}

func TestRetryTurnCompletionStopsAfterThreeDeadlocksOrCancellation(t *testing.T) {
	deadlock := &pgconn.PgError{Code: "40P01"}
	calls := 0
	err := retryTurnCompletion(t.Context(), func() error {
		calls++
		return deadlock
	})
	if calls != 3 || !errors.Is(err, deadlock) {
		t.Fatalf("completion attempts=%d, err=%v", calls, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	calls = 0
	err = retryTurnCompletion(ctx, func() error {
		calls++
		cancel()
		return deadlock
	})
	if calls != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled attempts=%d, err=%v", calls, err)
	}
}

// Simulate a concurrent intake that owns the conversation before touching
// its session. Complete must wait on the parent without owning the session.
func TestCompleteTakesParentLockBeforeSession(t *testing.T) {
	db, store, work := triggerFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	triggerInsert(t, db, fixtureID(43), 1, true, "user")
	turn, err := store.Claim(ctx, work, fixtureID(44))
	if err != nil || turn == nil {
		t.Fatal(turn, err)
	}
	parent, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Rollback() }()
	var parentPID int
	if err := parent.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM manager_conversations WHERE id=$1 FOR UPDATE`, work.ConversationID).Scan(&parentPID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- store.Complete(ctx, work, *turn, "completed", "", "verified result") }()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waits bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND $1=ANY(pg_blocking_pids(pid)))`, parentPID).Scan(&waits); err != nil {
			t.Fatal(err)
		}
		if waits {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("completion did not wait for the parent: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	var session string
	if err := parent.QueryRowContext(ctx, `SELECT id FROM manager_sessions WHERE id=$1 FOR UPDATE NOWAIT`, work.SessionID).Scan(&session); err != nil {
		t.Fatalf("completion took the child lock before it acquired the parent: %v", err)
	}
	if err := parent.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var settled bool
	if err := db.QueryRowContext(ctx, `SELECT active_turn_id IS NULL FROM manager_sessions WHERE id=$1`, work.SessionID).Scan(&settled); err != nil || !settled {
		t.Fatalf("turn stayed active after commit: %v (%v)", settled, err)
	}
}
