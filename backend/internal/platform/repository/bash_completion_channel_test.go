package repository

import (
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestBashCompletionChannelReplyStaysOnOriginalInbox(t *testing.T) {
	db, m, store, workspace, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.ReceiveChannel(ctx, inboundFixture(binding, "bash-first", "sample-sender"))
	must(err)
	must(store.ProcessChannelInbox(ctx, m))
	var session, input string
	must(db.QueryRowContext(ctx, `SELECT i.session_id,i.id FROM manager_inputs i JOIN manager_channel_inbox n ON n.input_id=i.id WHERE n.id=$1`, first.ID).Scan(&session, &input))
	work, origin := startHistoryTestTask(t, store, workspace, session, input)
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, origin)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, input)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL,last_turn_no=1 WHERE id=$1`, session)

	latest, err := store.ReceiveChannel(ctx, inboundFixture(binding, "bash-later", "sample-sender"))
	must(err)
	must(store.ProcessChannelInbox(ctx, m))

	code := 0
	p := manager.ProcessCompletion{ProcessID: manager.NewID(), OriginTurnID: origin, Outcome: "succeeded", ExitCode: &code}
	batch := manager.ProcessCompletionBatch{EngineID: work.EngineID, AssignmentID: work.AssignmentID, Generation: work.Generation, Completions: []manager.ProcessCompletion{p}}
	receipts, err := store.AcceptProcessCompletions(ctx, session, batch)
	must(err)
	if len(receipts) != 1 || receipts[0] != p.ProcessID {
		t.Fatalf("unexpected receipt %v", receipts)
	}
	must(store.ReconcileProcessCompletions(ctx))

	var continuation string
	must(db.QueryRowContext(ctx, `SELECT id FROM manager_inputs WHERE process_completion_id=$1`, p.ProcessID).Scan(&continuation))
	turn, artifact := manager.NewID(), manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status)
 VALUES($1,$2,$3,$4,2,$5,1,'running')`, turn, workspace, session, continuation, work.AssignmentID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, continuation, turn)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2,last_turn_no=2 WHERE id=$1`, session, turn)
	reviewExec(t, db, `INSERT INTO manager_task_artifacts(id,turn_id,path,name,media_type,version,size_bytes)
 VALUES($1,$2,'outputs/kiko.txt','kiko.txt','text/plain',repeat('b',64),10)`, artifact, turn)
	identity := work.DelegationIdentity
	identity.InputID = continuation
	scope, err := store.DelegationSource(ctx, identity)
	must(err)
	_, err = store.AttachReplyFiles(ctx, scope, []manager.FileRef{{Kind: manager.FileArtifact, ID: artifact}})
	must(err)
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',result_summary='成片已验过。',finished_at=now() WHERE id=$1`, turn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, continuation)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, session)

	for i := 0; i < 2; i++ {
		must(store.MaterializeChannelReplies(ctx))
	}
	var anchored, wronglyRouted int
	must(db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE inbox_id=$1),count(*) FILTER (WHERE inbox_id=$2)
 FROM manager_channel_deliveries WHERE kind='process_reply:'||$3::text OR kind='artifact:'||$3::text||':'||$4::text`, first.ID, latest.ID, turn, artifact).Scan(&anchored, &wronglyRouted))
	if anchored != 2 || wronglyRouted != 0 {
		t.Fatalf("expected one text and artifact on original inbox only, got %d original, %d latest", anchored, wronglyRouted)
	}

	// A stop after materialization but before authorization still fences both
	// later sends, without treating the original inbox identity as fresh input.
	reviewExec(t, db, `UPDATE manager_sessions SET stop_input_seq=last_input_seq,stop_revision=1,applied_stop_revision=1 WHERE id=$1`, session)
	for _, kind := range []string{"process_reply:" + turn, "artifact:" + turn + ":" + artifact} {
		var id string
		lease := manager.NewID()
		must(db.QueryRowContext(ctx, `UPDATE manager_channel_deliveries SET status='leased',lease_token=$2,lease_until=now()+interval '45 seconds'
 WHERE kind=$1 RETURNING id`, kind, lease).Scan(&id))
		_, err := store.AuthorizeChannelDelivery(ctx, id, lease)
		assertChannelError(t, err, "access_revoked")
	}
}
