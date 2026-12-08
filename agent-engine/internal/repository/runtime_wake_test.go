package repository

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestRuntimeWakeIsCommittedAndQueueRemainsAuthoritative(t *testing.T) {
	db, store, work := triggerFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	listener, err := pgx.Connect(ctx, os.Getenv("BACKEND_TEST_DATABASE_URL"))
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer func() {
		cancel()
		if err := listener.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	if _, err = listener.Exec(ctx, "LISTEN kiko_runtime_input_v1; LISTEN kiko_runtime_session_v1"); err != nil {
		t.Fatal(err)
	}
	events := make(chan *pgconn.Notification, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			e, err := listener.WaitForNotification(ctx)
			if err != nil {
				return
			}
			if e.Payload == work.SessionID {
				select {
				case events <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-done }()
	if fresh, err := store.Refresh(ctx, work.Assignment); err != nil || fresh.PendingInput {
		t.Fatalf("empty read: pending=%t err=%v", fresh.PendingInput, err)
	}
	insert := func(tx *sql.Tx) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,admission_epoch,seq,text,trigger_agent_loop,source_kind,delivery_mode)
  VALUES($1,$2,$3,$4,1,1,'fixture',true,'user','steer')`, fixtureID(69), work.WorkspaceID, work.SessionID, fixtureID(2))
		if err != nil {
			t.Fatal(err)
		}
	}
	// An input in an open transaction must not wake readers or appear in Refresh.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	insert(tx)
	expectNoRuntimeWake(t, events)
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	expectNoRuntimeWake(t, events)
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	insert(tx)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	expectRuntimeWake(t, ctx, events, "kiko_runtime_input_v1")
	if fresh, err := store.Refresh(ctx, work.Assignment); err != nil || !fresh.PendingInput || !fresh.SteeringQueued {
		t.Fatalf("committed read: pending=%t steering=%t err=%v", fresh.PendingInput, fresh.SteeringQueued, err)
	}
	claimExec(t, db, `UPDATE manager_inputs SET trigger_agent_loop=false WHERE id=$1`, fixtureID(69))
	expectNoRuntimeWake(t, events)
	claimExec(t, db, `UPDATE manager_inputs SET trigger_agent_loop=true WHERE id=$1`, fixtureID(69))
	expectRuntimeWake(t, ctx, events, "kiko_runtime_input_v1")
	claimExec(t, db, `UPDATE manager_sessions SET stop_revision=stop_revision+1 WHERE id=$1`, work.SessionID)
	expectRuntimeWake(t, ctx, events, "kiko_runtime_session_v1")
}
func expectNoRuntimeWake(t *testing.T, events <-chan *pgconn.Notification) {
	t.Helper()
	select {
	case e := <-events:
		t.Fatalf("unexpected wake: %s", e.Channel)
	case <-time.After(50 * time.Millisecond):
	}
}
func expectRuntimeWake(t *testing.T, ctx context.Context, events <-chan *pgconn.Notification, channel string) {
	t.Helper()
	select {
	case e := <-events:
		if e.Channel != channel {
			t.Fatalf("wake=%s want=%s", e.Channel, channel)
		}
	case <-ctx.Done():
		t.Fatalf("missing %s", channel)
	}
}
