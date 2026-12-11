package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestChannelExpiredHistorySkipsLockedJobAndInbox(t *testing.T) {
	for _, target := range []struct{ name, lock string }{
		{"job", `SELECT id FROM manager_channel_history_jobs WHERE inbox_id=$1 FOR UPDATE`},
		{"inbox", `SELECT id FROM manager_channel_inbox WHERE id=$1 FOR UPDATE`},
	} {
		t.Run(target.name, func(t *testing.T) {
			db, svc, store, _, _, _, binding := channelManagerFixture(t)
			ctx := t.Context()
			reviewExec(t, db, `UPDATE platform_channel_bindings SET history='{"enabled":true,"limit":20}' WHERE id=$1`, binding)
			makeGroupHistory := func(event, group string) string {
				t.Helper()
				v := inboundFixture(binding, event, "sender")
				v.ChatType, v.ExternalChatID, v.BotMentioned, v.CreatedAtMS = "group", group, true, 1000
				n, err := store.ReceiveChannel(ctx, v)
				channelTestRequire(t, err)
				channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
				channelTestInboxStatus(t, db, n.ID, "history")
				return n.ID
			}
			blocked := makeGroupHistory("blocked-history", "group-a")
			makeGroupHistory("ready-history", "group-b")
			ready, err := store.ReceiveChannel(ctx, inboundFixture(binding, "unrelated-dm", "dm"))
			channelTestRequire(t, err)
			reviewExec(t, db, `UPDATE manager_channel_history_jobs SET deadline=now()-interval '1 second' WHERE inbox_id=$1`, blocked)
			tx := channelTestLock(t, db, target.lock, blocked)
			step, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			jobs, err := store.ClaimChannelHistory(step, 10)
			if err != nil || len(jobs) != 1 || jobs[0].TriggerMessageID != "ready-history" {
				t.Fatalf("locked previous history blocked an unrelated claim: %v %v", jobs, err)
			}
			channelTestRequire(t, store.ProcessChannelInbox(step, svc))
			channelTestInboxStatus(t, db, ready.ID, "accepted")
			channelTestInboxStatus(t, db, blocked, "history")
			channelTestRequire(t, tx.Rollback())
			channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
			channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
			channelTestInboxStatus(t, db, blocked, "accepted")
			var snapshot string
			var inputCount int
			channelTestRequire(t, db.QueryRowContext(ctx, `SELECT snapshot->>'error_code' FROM manager_channel_history_jobs WHERE inbox_id=$1 AND status='completed'`, blocked).Scan(&snapshot))
			channelTestRequire(t, db.QueryRowContext(ctx, `SELECT count(*) FROM manager_inputs i JOIN manager_channel_inbox n ON n.input_id=i.id WHERE n.id=$1`, blocked).Scan(&inputCount))
			if snapshot != "history_deadline" || inputCount != 1 {
				t.Fatalf("lost fallback or duplicate input: snapshot=%s count=%d", snapshot, inputCount)
			}
		})
	}
}

func TestChannelInboxDefersOnlyTheContendedConversation(t *testing.T) {
	db, svc, store, _, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	receive := func(event, sender string) string {
		t.Helper()
		row, err := store.ReceiveChannel(ctx, inboundFixture(binding, event, sender))
		channelTestRequire(t, err)
		return row.ID
	}
	old := receive("known-actor", "alice")
	channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
	first := receive("a-first", "alice")
	next := receive("a-next", "alice")
	other := receive("b-first", "bob")
	reviewExec(t, db, `UPDATE manager_channel_inbox SET status='processing',lease_token=$2,lease_until=now()-interval '1 second' WHERE id=$1`, first, manager.NewID())
	tx := channelTestLock(t, db, `SELECT p.id FROM manager_channel_principals p JOIN manager_channel_inbox n ON n.principal_id=p.id WHERE n.id=$1 FOR UPDATE OF p`, old)
	step, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	channelTestRequire(t, store.ProcessChannelInbox(step, svc))
	channelTestRequire(t, store.ProcessChannelInbox(step, svc))
	channelTestInboxStatus(t, db, first, "processing")
	var workerReleased bool
	channelTestRequire(t, db.QueryRowContext(ctx, `SELECT lease_token IS NULL AND lease_until>now() FROM manager_channel_inbox WHERE id=$1`, first).Scan(&workerReleased))
	if !workerReleased {
		t.Fatal("deferral renewed an expired claim token")
	}
	channelTestInboxStatus(t, db, next, "pending")
	channelTestInboxStatus(t, db, other, "accepted")
	channelTestRequire(t, tx.Rollback())
	reviewExec(t, db, `UPDATE manager_channel_inbox SET lease_until=now()-interval '1 second' WHERE id=$1`, first)
	channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
	channelTestInboxStatus(t, db, first, "accepted")
	channelTestInboxStatus(t, db, next, "pending")
	channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
	channelTestInboxStatus(t, db, next, "accepted")
}

func TestChannelOutboxMaintenanceSkipsLockedDelivery(t *testing.T) {
	for _, kind := range []string{"expired_send", "exhausted_artifact"} {
		t.Run(kind, func(t *testing.T) {
			db, svc, store, workspace, _, _, binding := channelManagerFixture(t)
			ctx := t.Context()
			receive := func(event, sender string) string {
				t.Helper()
				n, err := store.ReceiveChannel(ctx, inboundFixture(binding, event, sender))
				channelTestRequire(t, err)
				return n.ID
			}
			oldInbox := receive("old-destination", "alice")
			channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
			oldID, nextID, otherID := manager.NewID(), manager.NewID(), manager.NewID()
			wantState, attempts := "unknown", 1
			if kind == "expired_send" {
				reviewExec(t, db, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text,created_at,status,attempts,lease_until)
 VALUES($1,$2,$3,1,'fixed','ambiguous',now()-interval '10 seconds','sending',1,now()-interval '1 second')`, oldID, oldInbox, binding)
			} else {
				wantState, attempts = "failed", 3
				turn, artifact := manager.NewID(), manager.NewID()
				reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status,finished_at)
 SELECT $2,$3,i.session_id,i.id,1,$4,1,'completed',now() FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, oldInbox, turn, workspace, manager.NewID())
				reviewExec(t, db, `INSERT INTO manager_task_artifacts(id,turn_id,path,name,media_type,version,size_bytes)
 VALUES($1,$2,'example.csv','example.csv','text/csv','fixture',0)`, artifact, turn)
				reviewExec(t, db, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text,created_at,attempts,content_format,artifact_id)
 VALUES($1,$2,$3,1,'artifact:' || $4::uuid::text || ':' || $5::uuid::text,'',now()-interval '10 seconds',3,'file',$5)`, oldID, oldInbox, binding, turn, artifact)
			}
			for _, v := range []struct{ id, inbox string }{
				{nextID, receive("same-destination", "alice")},
				{otherID, receive("other-destination", "bob")},
			} {
				reviewExec(t, db, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text)
 VALUES($1,$2,$3,1,'fixed','ready')`, v.id, v.inbox, binding)
			}
			tx := channelTestLock(t, db, `SELECT id FROM manager_channel_deliveries WHERE id=$1 FOR UPDATE`, oldID)
			claim := func(want string) {
				t.Helper()
				step, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				got, err := store.ClaimChannelDeliveries(step, 50, true, true, true, true, true)
				if err != nil || len(got) != 1 || got[0].ID != want {
					t.Fatalf("wanted claim %s: %v %v", want, got, err)
				}
			}
			claim(otherID)
			channelTestRequire(t, tx.Rollback())
			claim(nextID)
			var gotState string
			var gotAttempts int
			channelTestRequire(t, db.QueryRowContext(ctx, `SELECT status,attempts FROM manager_channel_deliveries WHERE id=$1`, oldID).Scan(&gotState, &gotAttempts))
			if gotState != wantState || gotAttempts != attempts {
				t.Fatalf("outcome rewritten or attempt repeated: got %s/%d, want %s/%d", gotState, gotAttempts, wantState, attempts)
			}
		})
	}
}

func TestChannelMaterializationKeepsIndependentStagesAndSessionsMoving(t *testing.T) {
	db, svc, store, workspace, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	engine := manager.NewID()
	channelTestRequire(t, store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "materialization-test", Endpoint: "http://127.0.0.1:1", Capacity: 10}))
	tasks := map[string]string{}
	for _, user := range []string{"alice", "bob", "carol"} {
		n, err := store.ReceiveChannel(ctx, inboundFixture(binding, user, user))
		channelTestRequire(t, err)
		channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
		tasks[user] = n.ID
	}
	channelTestRequire(t, store.Dispatch(ctx))
	for _, user := range []string{"alice", "bob", "carol"} {
		var session, input, assignment string
		var generation int64
		channelTestRequire(t, db.QueryRowContext(ctx, `SELECT s.id,i.id,s.assignment_id,s.generation FROM manager_channel_inbox n
 JOIN manager_inputs i ON i.id=n.input_id JOIN manager_sessions s ON s.id=i.session_id WHERE n.id=$1`, tasks[user]).Scan(&session, &input, &assignment, &generation))
		turn := reviewStartTurn(t, db, workspace, session, input, assignment, generation)
		if user == "carol" {
			reviewFinishTurn(t, db, session, input, turn)
		} else {
			writePiIntermediate(t, db, workspace, session, turn, input, user+" text")
			if user == "alice" {
				for range 51 {
					writePiIntermediate(t, db, workspace, session, turn, input, "later from alice")
				}
			}
		}
	}
	// Inject a record-local persistence failure, not a provider or HTTP mock.
	reviewExec(t, db, `CREATE FUNCTION fixture_fail_intermediate() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF NEW.text='alice text' THEN RAISE EXCEPTION 'test-only intermediate failure'; END IF; RETURN NEW; END $$`)
	reviewExec(t, db, `CREATE TRIGGER fixture_fail_intermediate BEFORE INSERT ON manager_channel_deliveries
 FOR EACH ROW EXECUTE FUNCTION fixture_fail_intermediate()`)
	if err := store.MaterializeChannelReplies(ctx); err == nil || !strings.Contains(err.Error(), "test-only intermediate failure") {
		t.Fatalf("materialization must still surface the injected failure: %v", err)
	} else {
		t.Logf("expected isolated fault: %v", err)
	}
	checkCount := func(inbox string, want int) {
		t.Helper()
		var n int
		channelTestRequire(t, db.QueryRowContext(ctx, `SELECT count(*) FROM manager_channel_deliveries WHERE inbox_id=$1`, inbox).Scan(&n))
		if n != want {
			t.Fatalf("inbox %s: got %d deliveries, want %d", inbox, n, want)
		}
	}
	checkCount(tasks["alice"], 0)
	checkCount(tasks["bob"], 1)
	checkCount(tasks["carol"], 1)
	reviewExec(t, db, `DROP TRIGGER fixture_fail_intermediate ON manager_channel_deliveries`)
	// Recovery is periodic. Time-sliced scans can still make durable progress
	// when there is a large backlog; they need not finish on the first tick.
	for range 5 {
		if err := store.MaterializeChannelReplies(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		var sent int
		channelTestRequire(t, db.QueryRowContext(ctx, `SELECT count(*) FROM manager_channel_deliveries WHERE inbox_id=$1`, tasks["alice"]).Scan(&sent))
		if sent >= 52 {
			break
		}
	}
	channelTestRequire(t, store.MaterializeChannelReplies(ctx))
	checkCount(tasks["alice"], 52)
	checkCount(tasks["bob"], 1)
	checkCount(tasks["carol"], 1)
}

func TestChannelArtifactProjectionDefersOnlyTheAffectedSelectionLane(t *testing.T) {
	db, svc, store, workspace, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	selectFiles := func(user string, fileNames ...string) string {
		t.Helper()
		n, err := store.ReceiveChannel(ctx, inboundFixture(binding, user, user))
		channelTestRequire(t, err)
		channelTestRequire(t, store.ProcessChannelInbox(ctx, svc))
		turn := manager.NewID()
		reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status,finished_at)
 SELECT $2,$3,i.session_id,i.id,1,$4,1,'completed',now() FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, n.ID, turn, workspace, manager.NewID())
		for _, name := range fileNames {
			file := manager.NewID()
			reviewExec(t, db, `INSERT INTO manager_task_artifacts(id,turn_id,path,name,media_type,version,size_bytes)
 VALUES($1,$2,$3,$3,'text/csv','fixture',0)`, file, turn, name)
			reviewExec(t, db, `INSERT INTO manager_artifact_selections(chat_turn_id,artifact_id,inbox_id) VALUES($1,$2,$3)`, turn, file, n.ID)
		}
		return n.ID
	}
	a := selectFiles("alice", "blocked.csv", "ordered-next.csv")
	b := selectFiles("bob", "independent.csv")
	reviewExec(t, db, `CREATE FUNCTION fixture_fail_artifact() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF EXISTS(SELECT FROM manager_task_artifacts WHERE id=NEW.artifact_id AND name='blocked.csv')
 THEN RAISE EXCEPTION 'test-only artifact projection failure'; END IF; RETURN NEW; END $$`)
	reviewExec(t, db, `CREATE TRIGGER fixture_fail_artifact BEFORE INSERT ON manager_channel_deliveries
 FOR EACH ROW EXECUTE FUNCTION fixture_fail_artifact()`)
	if err := store.MaterializeChannelReplies(ctx); err == nil || !strings.Contains(err.Error(), "test-only artifact projection failure") {
		t.Fatalf("materialization must still surface the injected failure: %v", err)
	}
	checkCount := func(inbox string, want int) {
		t.Helper()
		var n int
		channelTestRequire(t, db.QueryRowContext(ctx, `SELECT count(*) FROM manager_channel_deliveries WHERE inbox_id=$1 AND artifact_id IS NOT NULL`, inbox).Scan(&n))
		if n != want {
			t.Fatalf("inbox %s: got %d artifact deliveries, want %d", inbox, n, want)
		}
	}
	checkCount(a, 0)
	checkCount(b, 1)
	reviewExec(t, db, `DROP TRIGGER fixture_fail_artifact ON manager_channel_deliveries`)
	channelTestRequire(t, store.MaterializeChannelReplies(ctx))
	channelTestRequire(t, store.MaterializeChannelReplies(ctx))
	checkCount(a, 2)
	checkCount(b, 1)
}

func channelTestRequire(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func channelTestLock(t *testing.T, db *sql.DB, query, id string) *sql.Tx {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	channelTestRequire(t, err)
	t.Cleanup(func() { _ = tx.Rollback() }) //nolint:errcheck // The test releases successful locks explicitly.
	var locked string
	channelTestRequire(t, tx.QueryRowContext(t.Context(), query, id).Scan(&locked))
	return tx
}

func channelTestInboxStatus(t *testing.T, db *sql.DB, id, want string) {
	t.Helper()
	var got string
	channelTestRequire(t, db.QueryRowContext(t.Context(), `SELECT status FROM manager_channel_inbox WHERE id=$1`, id).Scan(&got))
	if got != want {
		t.Fatalf("inbox %s: got %s, want %s", id, got, want)
	}
}
