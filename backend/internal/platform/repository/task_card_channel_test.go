package repository

import (
	"encoding/json"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestChannelTaskCardStartQuerySupplementStop(t *testing.T) {
	for _, provider := range []string{"feishu", "wecom", "dingtalk"} {
		for _, kind := range []string{"direct", "group"} {
			t.Run(provider+"/"+kind, func(t *testing.T) { testChannelTaskCardStartQuerySupplementStop(t, provider, kind) })
		}
	}
}

func testChannelTaskCardStartQuerySupplementStop(t *testing.T, provider, kind string) {
	t.Helper()
	db, m, store, w, _, _, binding := channelManagerFixture(t)
	ctx := t.Context()
	reviewExec(t, db, "UPDATE platform_channel_bindings SET provider=$2, external_tenant_id=CASE WHEN $2='wecom' THEN app_id ELSE external_tenant_id END WHERE id=$1", binding, provider)
	d := manager.Delegation{Manager: m, Store: store}
	receive := func(event, sender string) (string, string) {
		t.Helper()
		in := inboundFixture(binding, event, sender)
		in.ChatType = kind
		if provider != "feishu" {
			in.BotID, in.SenderTenant, in.SenderIDType = "fixture-bot", in.ExternalTenantID, "user_id"
		}
		if provider == "wecom" {
			in.BotID, in.ExternalTenantID = "cli_test", "cli_test"
		}
		if kind == "group" {
			in.ExternalChatID, in.BotMentioned = "card-group", true
		}
		r, err := store.ReceiveChannel(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if err = store.ProcessChannelInbox(ctx, m); err != nil {
			t.Fatal(err)
		}
		var session, input string
		if err = db.QueryRow("SELECT i.session_id,i.id FROM manager_channel_inbox n JOIN manager_inputs i ON i.id=n.input_id WHERE n.id=$1", r.ID).Scan(&session, &input); err != nil {
			t.Fatal(err)
		}
		return session, input
	}
	session, input := receive("card-first", "owner")
	ident, turn := startHistoryTestTask(t, store, w, session, input)
	scope, err := store.DelegationSource(ctx, ident.DelegationIdentity)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := store.HarnessConfig(ctx, ident.EngineID, ident.SessionID, ident.AssignmentID, ident.Generation, input)
	if err != nil || !cfg.CardEnabled {
		t.Fatalf("group card not enabled: %+v %v", cfg, err)
	}
	work := manager.WorkScope{Identity: ident.DelegationIdentity, InputID: input}
	out, err := store.WorkTool(ctx, work, "create_task", manager.WorkArguments{RequestKey: "card", Title: "核对", Goal: "核对原记录", Steps: []string{"核对记录"}})
	if err != nil {
		t.Fatal(err)
	}
	var card struct {
		TaskID string `json:"task_id"`
	}
	if err = json.Unmarshal(out.(json.RawMessage), &card); err != nil || card.TaskID == "" {
		t.Fatal(card, err)
	}
	listed, err := store.WorkTool(ctx, work, "list_task_cards", manager.WorkArguments{Query: "核对", Limit: 1})
	if err != nil || len(listed.(map[string]any)["items"].([]map[string]any)) != 1 {
		t.Fatal(listed, err)
	}
	next, err := store.WorkTool(ctx, work, "list_task_cards", manager.WorkArguments{Query: "核对", Limit: 1, BeforeTaskID: card.TaskID})
	if err != nil || len(next.(map[string]any)["items"].([]map[string]any)) != 0 {
		t.Fatal(next, err)
	}
	start := manager.DelegationArgs{TaskID: card.TaskID, Instruction: "后台继续核对", SourceFilesUnused: true}
	started, err := d.Call(ctx, scope, "start_sub_session", start)
	if err != nil {
		t.Fatal(err)
	}
	child := started.(map[string]any)["sub_session_id"].(string)
	again, err := d.Call(ctx, scope, "start_sub_session", start)
	if err != nil || again.(map[string]any)["sub_session_id"] != child {
		t.Fatal(again, err)
	}

	// Move the same group conversation to a different speaker.
	reviewExec(t, db, "UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1", turn)
	reviewExec(t, db, "UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1", input)
	reviewExec(t, db, "UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1", session)
	var childInput string
	if err = db.QueryRow("SELECT initial_input_id FROM manager_sessions WHERE id=$1", child).Scan(&childInput); err != nil {
		t.Fatal(err)
	}
	childScope, childTurn := startHistoryTestTask(t, store, w, child, childInput)
	if _, e := store.DelegationSource(ctx, childScope.DelegationIdentity); e == nil {
		t.Fatal("execution session must not obtain delegation authority")
	}
	if _, err = store.WorkTool(ctx, manager.WorkScope{Identity: childScope.DelegationIdentity, InputID: childInput}, "finish_task", manager.WorkArguments{TaskID: card.TaskID, Result: "已核对原记录"}); err != nil {
		t.Fatal(err)
	}
	reviewExec(t, db, "UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1", childTurn)
	reviewExec(t, db, "UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1", childInput)
	reviewExec(t, db, "UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1", child)
	report, err := store.ReportTaskResult(ctx, manager.TaskResult{TurnID: childTurn})
	if err != nil || report.TargetInputID == nil || report.Status != "admitted" {
		t.Fatal(report, err)
	}
	var reportTarget, body string
	if err = db.QueryRow("SELECT session_id,text FROM manager_inputs WHERE id=$1", *report.TargetInputID).Scan(&reportTarget, &body); err != nil || reportTarget != session || !strings.Contains(body, "已核对原记录") {
		t.Fatal(reportTarget, body, err)
	}
	replayed, err := store.ReportTaskResult(ctx, manager.TaskResult{TurnID: childTurn})
	if err != nil || replayed.ID != report.ID {
		t.Fatal(replayed, err)
	}
	// Simulate the report input being consumed before another user's turn.
	reviewExec(t, db, "UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1", *report.TargetInputID)
	if kind == "group" {
		peerSession, peerInput := receive("card-peer", "other")
		if peerSession != session {
			t.Fatal("expected same group conversation")
		}
		peerTurn := manager.NewID()
		reviewExec(t, db, "INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,2,$5,1,'running')", peerTurn, w, session, peerInput, ident.AssignmentID)
		reviewExec(t, db, "UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1", session, peerTurn)
		reviewExec(t, db, "UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1", peerInput, peerTurn)
		peer, err := store.DelegationSource(ctx, ident.DelegationIdentity)
		if err != nil {
			t.Fatal(err)
		}
		_, err = store.WorkTool(ctx, manager.WorkScope{Identity: ident.DelegationIdentity, InputID: peerInput}, "list_task_cards", manager.WorkArguments{TaskID: card.TaskID})
		if err == nil {
			t.Fatal("other group speaker read private task card")
		}
		for _, op := range []string{"supplement_card", "stop_card"} {
			if _, e := store.WorkTool(ctx, manager.WorkScope{Identity: ident.DelegationIdentity, InputID: peerInput}, op, manager.WorkArguments{TaskID: card.TaskID, Goal: "无权修改"}); e == nil {
				t.Fatalf("other speaker used %s", op)
			}
		}
		if _, e := store.WorkTool(ctx, manager.WorkScope{Identity: ident.DelegationIdentity, InputID: peerInput}, "supplement_card", manager.WorkArguments{TaskID: card.TaskID, Goal: "无权重开", RestartEdition: 1}); e == nil {
			t.Fatal("other speaker restarted")
		}
		for _, name := range []string{"inspect_sub_session", "send_to_sub_session", "stop_sub_session"} {
			if _, err = d.Call(ctx, peer, name, manager.DelegationArgs{SubSessionID: child, Instruction: "不能执行"}); err == nil {
				t.Fatalf("other speaker called %s", name)
			}
		}
		reviewExec(t, db, "UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1", peerTurn)
		reviewExec(t, db, "UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1", peerInput)
		reviewExec(t, db, "UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1", session)
	}
	ownerSession, ownerInput := receive("card-followup", "owner")
	if ownerSession != session {
		t.Fatal("must keep origin group session")
	}
	ownerTurn := manager.NewID()
	reviewExec(t, db, "INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,3,$5,1,'running')", ownerTurn, w, session, ownerInput, ident.AssignmentID)
	reviewExec(t, db, "UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1", session, ownerTurn)
	reviewExec(t, db, "UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1", ownerInput, ownerTurn)
	owner, err := store.DelegationSource(ctx, ident.DelegationIdentity)
	if err != nil {
		t.Fatal(err)
	}
	supp := manager.DelegationArgs{SubSessionID: child, Instruction: "补充检索范围", SourceFilesUnused: true}
	if _, err = d.Call(ctx, owner, "send_to_sub_session", supp); err != nil {
		t.Fatal(err)
	}
	if got, e := d.Call(ctx, owner, "inspect_sub_session", supp); e != nil || got.(map[string]any)["latest_result"] == nil {
		t.Fatal(got, e)
	}
	if _, err = d.Call(ctx, owner, "stop_sub_session", supp); err != nil {
		t.Fatal(err)
	}
	var tasks int
	var state string
	if err = db.QueryRow("SELECT count(*),min(e.state) FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition) WHERE k.source_chat_session_id=$1", session).Scan(&tasks, &state); err != nil || tasks != 1 || state != "working" {
		t.Fatal(tasks, state, err)
	}
	var stopRevision int
	if err = db.QueryRow("SELECT stop_revision FROM manager_sessions WHERE id=$1", child).Scan(&stopRevision); err != nil || stopRevision != 1 {
		t.Fatal(stopRevision, err)
	}
	control := manager.WorkScope{Identity: ident.DelegationIdentity, InputID: ownerInput}
	if _, err = store.WorkTool(ctx, control, "stop_card", manager.WorkArguments{TaskID: card.TaskID}); err != nil {
		t.Fatal(err)
	}
	var edition int
	if err = db.QueryRow(`SELECT card_edition FROM manager_tasks WHERE id=$1`, card.TaskID).Scan(&edition); err != nil {
		t.Fatal(err)
	}
	// The stopped child settles before the original speaker can restart it.
	if _, err = store.WorkTool(ctx, control, "supplement_card", manager.WorkArguments{TaskID: card.TaskID, Goal: "没有指示重开"}); err == nil {
		t.Fatal("ordinary supplement restarted a stopped card")
	}
	reviewExec(t, db, `UPDATE manager_sessions SET applied_stop_revision=stop_revision, background_process_count=0,block_reason=NULL,active_turn_id=NULL WHERE id=$1`, child)
	arg := manager.WorkArguments{TaskID: card.TaskID, Goal: "重新核对", RestartEdition: edition}
	renewed, err := store.WorkTool(ctx, control, "supplement_card", arg)
	if err != nil || renewed.(map[string]any)["status"] != "queued" {
		t.Fatal(renewed, err)
	}
	var same, admission bool
	if err = db.QueryRow(`SELECT b.edition=k.card_edition AND b.edition=$4+1 AND i.session_id=$3,manager_input_admission_allowed(i.id)
      FROM manager_task_card_inputs b JOIN manager_tasks k ON k.id=b.task_id JOIN manager_inputs i ON i.id=b.input_id
      WHERE i.id=$1 AND k.id=$2`, renewed.(map[string]any)["input_id"], card.TaskID, child, edition).Scan(&same, &admission); err != nil || !same || !admission {
		t.Fatal(same, admission, err)
	}

}
