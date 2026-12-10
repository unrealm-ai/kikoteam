package repository

import (
	"strings"
	"testing"
	"time"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestAcceptedChatScheduleAndReportSurviveOrdinaryUsageChange(t *testing.T) {
	db, m, s, w, _, employee, binding := channelManagerFixture(t)
	ctx := t.Context()
	s.SnapshotCapabilities = SnapshotCapabilities
	n, err := s.ReceiveChannel(ctx, inboundFixture(binding, "pinned-plan", "manager-schedule-user"))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ProcessChannelInbox(ctx, m); err != nil {
		t.Fatal(err)
	}
	var chat, source string
	var marked bool
	if err = db.QueryRow(`SELECT i.session_id,i.id,i.chat_admission_snapshot IS NOT NULL FROM manager_channel_inbox n
 JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, n.ID).Scan(&chat, &source, &marked); err != nil || !marked {
		t.Fatal(chat, source, marked, err)
	}
	identity := manager.DelegationIdentity{SessionID: chat, EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	reviewExec(t, db, "UPDATE manager_sessions SET engine_id=$2,assignment_id=$3,generation=1 WHERE id=$1", chat, identity.EngineID, identity.AssignmentID)
	rootTurn := reviewStartTurn(t, db, w, chat, source, identity.AssignmentID, 1)
	scope, err := s.DelegationSource(ctx, identity)
	if err != nil {
		t.Fatal(err)
	}
	d := &manager.Delegation{Manager: m, Store: s}
	raw, err := d.Call(ctx, scope, "create_scheduled_task", manager.DelegationArgs{
		Instruction: "safe dry fixture", Schedule: &manager.ChatScheduleRule{Frequency: "daily", Times: []string{"09:00"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	plan := raw.(manager.ChatSchedule)
	reviewFinishTurn(t, db, chat, source, rootTurn)

	// An ordinary usage edit changes the old epoch and current authorizer.
	// It is not an explicit employee or channel stop.
	reviewExec(t, db, "UPDATE platform_agents SET admission_epoch=admission_epoch+1 WHERE id=$1", employee)
	reviewExec(t, db, `UPDATE platform_channel_bindings SET access=jsonb_set(access,'{mode}','"allowlist"'::jsonb) WHERE id=$1`, binding)
	var legacy, frozen bool
	if err = db.QueryRow("SELECT manager_input_actor_allowed($1),manager_admitted_chat_input_live($1)", source).Scan(&legacy, &frozen); err != nil || legacy || !frozen {
		t.Fatal(legacy, frozen, err)
	}
	due := time.Now().UTC().Truncate(time.Minute).Add(-time.Minute)
	reviewExec(t, db, "UPDATE manager_chat_schedules SET next_due=$2 WHERE id=$1", plan.ID, due)
	tick := manager.TriggerScheduleTick{Kind: "chat", Version: 1, ExpectedDue: due, RecoveryStartedAt: due}
	res, err := m.TickChatSchedule(ctx, plan.ID, tick)
	if err != nil || res.Status != "accepted" || res.Receipt == nil {
		t.Fatal(res, err)
	}
	turn := reviewStartTurn(t, db, w, res.Receipt.SessionID, res.Receipt.InputID, manager.NewID(), 1)
	file, unrelatedFile := manager.NewID(), manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_task_artifacts(id,turn_id,path,name,media_type,version,size_bytes)
 VALUES ($1,$2,'report.txt','report.txt','text/plain',$3,7),($4,$5,'different.txt','different.txt','text/plain',$3,7)`,
		file, turn, strings.Repeat("a", 64), unrelatedFile, rootTurn)
	reviewExec(t, db, `INSERT INTO manager_task_card_artifacts(artifact_id,task_id,edition)
 SELECT $1,task_id,edition FROM manager_task_card_inputs WHERE input_id=$2`, file, res.Receipt.InputID)
	reviewExec(t, db, `UPDATE manager_task_card_editions e SET state='delivered',result='completed fixture'
 FROM manager_task_card_inputs b WHERE b.input_id=$1 AND (e.task_id,e.edition)=(b.task_id,b.edition)`, res.Receipt.InputID)
	reviewFinishTurn(t, db, res.Receipt.SessionID, res.Receipt.InputID, turn)
	report, err := s.ReportTaskResult(ctx, manager.TaskResult{TurnID: turn})
	if err != nil || report.Status != "admitted" || report.TargetInputID == nil {
		t.Fatal(report, err)
	}
	var live bool
	if err = db.QueryRow("SELECT manager_admitted_task_report_live($1)", *report.TargetInputID).Scan(&live); err != nil || !live {
		t.Fatal(live, err)
	}
	reportTurn := reviewStartTurn(t, db, w, chat, *report.TargetInputID, identity.AssignmentID, 1)
	identity.InputID = *report.TargetInputID
	reportScope, err := s.ConversationDelegationSource(ctx, identity)
	if err != nil || !reportScope.ReportOnly {
		t.Fatal("report lost its original destination", err)
	}
	_, err = s.AttachReplyFiles(ctx, reportScope, []manager.FileRef{{Kind: manager.FileArtifact, ID: unrelatedFile}})
	assertChannelError(t, err, "artifact_forbidden")
	if _, err = s.AttachReplyFiles(ctx, reportScope, []manager.FileRef{{Kind: manager.FileArtifact, ID: file}}); err != nil {
		t.Fatal("admitted report file was denied after usage policy change", err)
	}
	reviewFinishTurn(t, db, chat, *report.TargetInputID, reportTurn)
	if err = s.MaterializeChannelReplies(ctx); err != nil {
		t.Fatal(err)
	}
	deliveries, err := s.ClaimChannelDeliveries(ctx, 10, true, true)
	if err != nil {
		t.Fatal(err)
	}
	var admitted manager.ChannelDelivery
	for _, item := range deliveries {
		if item.ArtifactID == file {
			admitted, err = s.AuthorizeChannelDelivery(ctx, item.ID, item.LeaseToken)
			if err != nil {
				t.Fatal("original report file delivery was not authorized", err)
			}
		}
	}
	if admitted.ID == "" {
		t.Fatal("no delivery was queued for the report attachment")
	}
	if artifact, _, err := s.ReadDeliveryArtifact(ctx, admitted.ID, admitted.LeaseToken, false); err != nil || artifact.ID != file {
		t.Fatal("original report file was not readable for this delivery", artifact, err)
	}

	// A later hard stop invalidates the delivery destination and next occurrence.
	reviewExec(t, db, "UPDATE platform_channel_bindings SET enabled=false WHERE id=$1", binding)
	if err = db.QueryRow("SELECT manager_admitted_task_report_live($1)", *report.TargetInputID).Scan(&live); err != nil || live {
		t.Fatal(live, err)
	}
	if _, _, err = s.ReadDeliveryArtifact(ctx, admitted.ID, admitted.LeaseToken, false); err == nil {
		t.Fatal("the report attachment remained readable after channel stop")
	}
	reviewExec(t, db, "UPDATE manager_chat_schedules SET next_due=$2 WHERE id=$1", plan.ID, due.Add(-time.Minute))
	tick.ExpectedDue, tick.RecoveryStartedAt = due.Add(-time.Minute), due.Add(-time.Minute)
	res, err = m.TickChatSchedule(ctx, plan.ID, tick)
	if err != nil || res.Status != "skipped" || res.Receipt != nil {
		t.Fatal(res, err)
	}
}

func TestTaskReportReceiptIsDurableWhileChatQueueIsFull(t *testing.T) {
	db, _, d, scope := plannedFixture(t)
	ctx := t.Context()
	s := d.Store.(*managerrepo.Store)
	v, err := d.Call(ctx, scope, "create_session", manager.DelegationArgs{Instruction: "fixture task"})
	if err != nil {
		t.Fatal(err)
	}
	receipt := v.(map[string]any)
	task, input := receipt["session_id"].(string), *receipt["input_id"].(*string)
	turn := reviewStartTurn(t, db, scope.WorkspaceID, task, input, manager.NewID(), 1)
	reviewFinishTurn(t, db, task, input, turn)
	reviewExec(t, db, "UPDATE manager_inputs SET finished_at=now()-interval '1 minute' WHERE id=$1", input)
	reviewExec(t, db, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,admission_epoch,seq,text,status)
 SELECT gen_random_uuid(),s.workspace_id,s.id,$2,a.admission_epoch,n,'waiting','queued'
 FROM manager_sessions s JOIN platform_agents a ON a.id=s.agent_id CROSS JOIN generate_series(2,101) n WHERE s.id=$1`,
		scope.Identity.SessionID, scope.ActorID)
	reviewExec(t, db, "UPDATE manager_sessions SET last_input_seq=101 WHERE id=$1", scope.Identity.SessionID)

	r := manager.TaskResult{TurnID: turn}
	first, err := s.ReportTaskResult(ctx, r)
	if err != nil || first.Status != "received" || first.TargetInputID != nil {
		t.Fatal(first, err)
	}
	second, err := s.ReportTaskResult(ctx, r)
	if err != nil || second.ID != first.ID || second.Status != "received" {
		t.Fatal(second, err)
	}
	if count, err := s.ReconcileTaskReports(ctx, 100); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	reviewExec(t, db, "UPDATE manager_inputs SET status='canceled',cancel_reason='stopped',finished_at=now() WHERE session_id=$1 AND seq=101", scope.Identity.SessionID)
	if count, err := s.ReconcileTaskReports(ctx, 100); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	final, err := s.ReportTaskResult(ctx, r)
	if err != nil || final.ID != first.ID || final.Status != "admitted" || final.TargetInputID == nil {
		t.Fatal(final, err)
	}
	var duplicates int
	if err = db.QueryRow("SELECT count(*) FROM manager_inputs WHERE report_id=$1", first.ID).Scan(&duplicates); err != nil || duplicates != 1 {
		t.Fatal(duplicates, err)
	}
}

func TestChatScheduleInstructionEditKeepsOriginalReportDestination(t *testing.T) {
	db, m, s, w, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	s.SnapshotCapabilities = SnapshotCapabilities
	identity := manager.DelegationIdentity{EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	receive := func(key string) (string, string, manager.DelegationScope) {
		t.Helper()
		n, err := s.ReceiveChannel(ctx, inboundFixture(binding, key, "manager-plan-editor"))
		if err != nil {
			t.Fatal(err)
		}
		if err = s.ProcessChannelInbox(ctx, m); err != nil {
			t.Fatal(err)
		}
		var chat, input string
		if err = db.QueryRow(`SELECT i.session_id,i.id FROM manager_channel_inbox n
 JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1`, n.ID).Scan(&chat, &input); err != nil {
			t.Fatal(err)
		}
		if identity.SessionID == "" {
			identity.SessionID = chat
			reviewExec(t, db, "UPDATE manager_sessions SET engine_id=$2,assignment_id=$3,generation=1 WHERE id=$1", chat, identity.EngineID, identity.AssignmentID)
		}
		if chat != identity.SessionID {
			t.Fatal("expected same source conversation")
		}
		turn := reviewStartTurn(t, db, w, chat, input, identity.AssignmentID, 1)
		scope, err := s.DelegationSource(ctx, identity)
		if err != nil {
			t.Fatal(err)
		}
		return input, turn, scope
	}
	original, firstTurn, firstScope := receive("plan-original")
	d := &manager.Delegation{Manager: m, Store: s}
	raw, err := d.Call(ctx, firstScope, "create_scheduled_task", manager.DelegationArgs{
		Instruction: "original report", Schedule: &manager.ChatScheduleRule{Frequency: "daily", Times: []string{"09:00"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reviewFinishTurn(t, db, identity.SessionID, original, firstTurn)
	plan := raw.(manager.ChatSchedule)
	editedFrom, secondTurn, secondScope := receive("plan-edit")
	if _, err = d.Call(ctx, secondScope, "update_scheduled_task", manager.DelegationArgs{ScheduleID: plan.ID, Instruction: "explicitly edited report"}); err != nil {
		t.Fatal(err)
	}
	reviewFinishTurn(t, db, identity.SessionID, editedFrom, secondTurn)
	var source, authorized string
	if err = db.QueryRow("SELECT source_input_id,authorization_input_id FROM manager_chat_schedules WHERE id=$1", plan.ID).Scan(&source, &authorized); err != nil || source != original || authorized != editedFrom {
		t.Fatal(source, authorized, original, editedFrom, err)
	}
	due := time.Now().UTC().Truncate(time.Minute).Add(-time.Minute)
	reviewExec(t, db, "UPDATE manager_chat_schedules SET next_due=$2 WHERE id=$1", plan.ID, due)
	tick := manager.TriggerScheduleTick{Kind: "chat", Version: 1, ExpectedDue: due, RecoveryStartedAt: due}
	if res, err := m.TickChatSchedule(ctx, plan.ID, tick); err != nil || res.Status != "stale" {
		t.Fatal(res, err)
	}
	tick.Version = 2
	res, err := m.TickChatSchedule(ctx, plan.ID, tick)
	if err != nil || res.Status != "accepted" || res.Receipt == nil {
		t.Fatal(res, err)
	}
	var instruction string
	err = db.QueryRow(`SELECT k.source_chat_input_id,i.delegated_from_input_id,k.card_goal
 FROM manager_tasks k JOIN manager_sessions s ON s.task_id=k.id JOIN manager_inputs i ON i.id=s.initial_input_id
 WHERE k.id=$1`, res.Receipt.TaskID).Scan(&source, &authorized, &instruction)
	if err != nil || source != original || authorized != editedFrom || instruction != "explicitly edited report" {
		t.Fatal(source, authorized, instruction, err)
	}
}
