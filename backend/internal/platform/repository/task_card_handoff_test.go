package repository

import (
	"encoding/json"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestTaskCardCrossEmployeeHandoff(t *testing.T) {
	for _, source := range []string{"chat", "background", "trigger"} {
		t.Run(source, func(t *testing.T) { testTaskCardCrossEmployeeHandoff(t, source) })
	}
}

func testTaskCardCrossEmployeeHandoff(t *testing.T, source string) {
	trigger := source == "trigger"
	var store *managerrepo.Store
	var m *manager.Service
	var workspace, owner, first string
	var binding manager.Trigger
	var credential manager.TriggerCredential
	if trigger {
		store, m, workspace, owner, first, binding, credential = triggerFixture(t)
	} else {
		_, m, _, workspace, owner, first, _ = managerFixture(t)
		store = m.Store.(*managerrepo.Store)
	}
	db := store.DB
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var profile string
	check(db.QueryRow(`SELECT model_profile_id FROM platform_agents WHERE id=$1`, first).Scan(&profile))
	agents := &service.AgentService{Store: NewAgentStore(db)}
	b, err := agents.Create(ctx, workspace, owner, service.AgentCreate{Name: "复核员工 B", ModelProfileID: profile})
	check(err)
	c, err := agents.Create(ctx, workspace, owner, service.AgentCreate{Name: "交付员工 C", ModelProfileID: profile})
	check(err)
	var originChat, originSession, input, originConversation, originSpace, noticeConversation string
	var card struct {
		ID string `json:"task_id"`
	}
	const requirement = "核对原始报表"
	if trigger {
		key := "handoff-original-space"
		receipt, err := signedTrigger(t, store, binding, credential, manager.TriggerCommand{
			Version: 1, EventID: "handoff-1", Action: "create_task", Description: requirement, BusinessKey: &key,
		})
		check(err)
		originSession, input, originSpace, card.ID = receipt.SessionID, receipt.InputID, receipt.TaskSpaceID, receipt.TaskID
		group := manager.NewID()
		noticeConversation = manager.NewID()
		reviewExec(t, db, `INSERT INTO platform_web_groups(id,workspace_id,title,created_by) VALUES($1,$2,'handoff notice group',$3)`, group, workspace, owner)
		reviewExec(t, db, `INSERT INTO platform_web_group_members(group_id,workspace_id,user_id,role,status) VALUES($1,$2,$3,'owner','active')`, group, workspace, owner)
		reviewExec(t, db, `INSERT INTO platform_web_group_agents(group_id,workspace_id,agent_id,status) VALUES($1,$2,$3,'active')`, group, workspace, first)
		reviewExec(t, db, `INSERT INTO manager_conversations(id,workspace_id,agent_id,created_by,web_group_id,web_group_epoch,web_group_agent_epoch) VALUES($1,$2,$3,$4,$5,1,1)`, noticeConversation, workspace, first, owner, group)
		reviewExec(t, db, `INSERT INTO manager_sessions(id,workspace_id,agent_id,conversation_id,created_by,mode,configuration) VALUES($1,$2,$3,$4,$5,'chat','{}')`, manager.NewID(), workspace, first, noticeConversation, owner)
		raw := json.RawMessage(`[{"conversation_id":"` + noticeConversation + `"}]`)
		tx, err := db.BeginTx(ctx, nil)
		check(err)
		defer func() { _ = tx.Rollback() }()
		check(managerrepo.ValidateTriggerTargetsTx(ctx, tx, workspace, owner, first, raw))
		check(managerrepo.SnapshotTriggerNotificationsTx(ctx, tx, binding.ID, card.ID, binding.Version, raw))
		check(tx.Commit())
	} else {
		conv, err := m.ResolveWebConversation(ctx, workspace, owner, first)
		check(err)
		chat, _, err := m.CreateSession(ctx, workspace, owner, "handoff-chat", manager.CreateSession{ConversationID: conv.ID, Mode: "chat", Input: &struct {
			Text string `json:"text"`
		}{Text: requirement}})
		check(err)
		originChat, originSession, input, originConversation = chat.ID, chat.ID, *chat.InitialInputID, conv.ID
	}
	id, turn := startHistoryTestTask(t, store, workspace, originSession, input)
	if !trigger {
		value, err := store.WorkTool(ctx, manager.WorkScope{Identity: id.DelegationIdentity, InputID: input}, "create_task", manager.WorkArguments{RequestKey: "same-card", Title: "核对报表", Goal: requirement})
		check(err)
		check(json.Unmarshal(value.(json.RawMessage), &card))
		if source == "background" {
			scope, err := store.DelegationSource(ctx, id.DelegationIdentity)
			check(err)
			d := manager.Delegation{Manager: m, Store: store}
			receipt, err := d.CallModel(ctx, scope, "start_sub_session", manager.DelegationArgs{TaskID: card.ID, Instruction: requirement})
			check(err)
			originSession = receipt.(map[string]any)["sub_session_id"].(string)
			check(db.QueryRow(`SELECT initial_input_id::text FROM manager_sessions WHERE id=$1`, originSession).Scan(&input))
			reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, turn)
			reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=(SELECT input_id FROM manager_turns WHERE id=$1)`, turn)
			reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, originChat)
			id, turn = startHistoryTestTask(t, store, workspace, originSession, input)
		}
	}
	handoff := func(scope manager.HumanRuntimeScope, turn, destination, facts string) (string, string) {
		t.Helper()
		out, err := store.CardHandoffTool(ctx, scope, "card_handoff_candidates", manager.WorkArguments{TaskID: card.ID})
		check(err)
		candidates := out.(map[string]any)["items"].([]map[string]string)
		found := false
		for _, candidate := range candidates {
			found = found || candidate["id"] == destination
		}
		if !found {
			t.Fatalf("receiver missing: %v", candidates)
		}
		args := manager.WorkArguments{TaskID: card.ID, TargetEmployeeID: destination, Summary: facts, OperationID: "handoff-current-turn"}
		out, err = store.CardHandoffTool(ctx, scope, "card_handoff_prepare", args)
		check(err)
		receipt := out.(map[string]string)
		out, err = store.CardHandoffTool(ctx, scope, "card_handoff_prepare", args)
		check(err)
		if receipt["task_id"] != card.ID || receipt["id"] != out.(map[string]string)["id"] {
			t.Fatal("expected idempotent same-card handoff")
		}
		check(store.ReconcileCardHandoffs(ctx))
		var waiting bool
		check(db.QueryRow(`SELECT state='preparing' AND destination_session_id IS NULL FROM manager_task_card_handoffs WHERE id=$1`, receipt["id"]).Scan(&waiting))
		if !waiting {
			t.Fatal("handoff started before the old turn settled")
		}
		reviewExec(t, db, `UPDATE manager_turns SET status='interrupted',finished_at=now(),error='{"code":"awaiting_work_commit"}' WHERE id=$1`, turn)
		reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, scope.InputID)
		reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, scope.Identity.SessionID)
		reviewExec(t, db, `UPDATE manager_task_card_handoffs SET state='safe',fenced_at=now() WHERE id=$1`, receipt["id"])
		check(store.ReconcileCardHandoffs(ctx))
		var session, next, brief string
		var admitted bool
		check(db.QueryRow(`SELECT COALESCE(h.destination_session_id::text,''),COALESCE(s.initial_input_id::text,''),COALESCE(i.text,h.state||':'||COALESCE(h.error_code,'')),COALESCE(manager_input_admission_allowed(i.id),false)
 FROM manager_task_card_handoffs h LEFT JOIN manager_sessions s ON s.id=h.destination_session_id LEFT JOIN manager_inputs i ON i.id=s.initial_input_id WHERE h.id=$1`, receipt["id"]).Scan(&session, &next, &brief, &admitted))
		if !admitted || session == "" || !strings.Contains(brief, facts) || !strings.Contains(brief, requirement) {
			t.Fatalf("wrong dispatch: %s (%v)", brief, admitted)
		}
		return session, next
	}
	second, next := handoff(manager.HumanRuntimeScope{Identity: id.DelegationIdentity, InputID: input}, turn, b.ID, "A 已核对三个原始字段")
	if !trigger {
		independent, _, err := m.SubmitInput(ctx, workspace, owner, originChat, "chat-still-open", "另一件不相关的事")
		check(err)
		if independent.ID == "" {
			t.Fatal("main chat did not accept another input")
		}
	}
	bid, bturn := startHistoryTestTask(t, store, workspace, second, next)
	third, last := handoff(manager.HumanRuntimeScope{Identity: bid.DelegationIdentity, InputID: next}, bturn, c.ID, "B 已对照原始编号")
	var firstConversation, firstSpace, secondConversation, secondSpace, thirdConversation, thirdSpace string
	var sourceConversation, sourceSpace, designatedSpace string
	readScope := func(session string, conversation, space *string) {
		t.Helper()
		check(db.QueryRow(`SELECT COALESCE(conversation_id::text,''),COALESCE(task_space_id::text,'') FROM manager_sessions WHERE id=$1`, session).Scan(conversation, space))
	}
	readScope(originSession, &firstConversation, &firstSpace)
	readScope(second, &secondConversation, &secondSpace)
	readScope(third, &thirdConversation, &thirdSpace)
	check(db.QueryRow(`SELECT COALESCE(conversation_id::text,''),COALESCE(task_space_id::text,''),COALESCE(handoff_task_space_id::text,'') FROM manager_tasks WHERE id=$1`, card.ID).Scan(&sourceConversation, &sourceSpace, &designatedSpace))
	if firstConversation != originConversation || firstSpace != originSpace || sourceConversation != originConversation || sourceSpace != originSpace {
		t.Fatalf("source conversation changed: A=(%q,%q) card=(%q,%q)", firstConversation, firstSpace, sourceConversation, sourceSpace)
	}
	expectedReceiverSpace := designatedSpace
	if trigger {
		if designatedSpace != "" {
			t.Fatalf("trigger did not need a dedicated handoff space: %q", designatedSpace)
		}
		expectedReceiverSpace = originSpace
	}
	if expectedReceiverSpace == "" || secondSpace != expectedReceiverSpace || thirdSpace != expectedReceiverSpace || secondConversation != "" || thirdConversation != "" {
		t.Fatalf("handoff did not group B/C in the card's dedicated space: B=(%q,%q) C=(%q,%q) designated=%q", secondConversation, secondSpace, thirdConversation, thirdSpace, designatedSpace)
	}
	var stale bool
	check(db.QueryRow(`SELECT manager_input_actor_allowed($1)`, next).Scan(&stale))
	if stale {
		t.Fatal("old worker retains authorization")
	}
	cid, finalTurn := startHistoryTestTask(t, store, workspace, third, last)
	if _, err := store.TaskSpaceHistoryTasks(ctx, cid, manager.TaskFilter{Limit: 10}); err == nil {
		t.Fatal("handoff assignment unexpectedly grants generic space history")
	}
	cfg, _, err := store.HarnessConfig(ctx, cid.EngineID, cid.SessionID, cid.AssignmentID, cid.Generation, last)
	check(err)
	if cfg.TaskID != card.ID || cfg.AgentID != c.ID || !cfg.CardEnabled {
		t.Fatalf("wrong recipient harness: %+v", cfg)
	}
	_, err = store.WorkTool(ctx, manager.WorkScope{Identity: cid.DelegationIdentity, InputID: last}, "finish_task", manager.WorkArguments{TaskID: card.ID, Result: "已按原要求核对完毕"})
	check(err)
	var cards, active, work int
	check(db.QueryRow(`SELECT (SELECT count(*) FROM manager_tasks WHERE card_title IS NOT NULL),
 (SELECT count(*) FROM manager_sessions WHERE task_id=$1 AND card_released_at IS NULL),(SELECT count(*) FROM manager_work_items)`, card.ID).Scan(&cards, &active, &work))
	if cards != 1 || active != 1 || work != 0 {
		t.Fatal(cards, active, work)
	}
	if _, err := store.Session(ctx, workspace, owner, third); err != nil {
		t.Fatalf("original authorized user lost the handoff execution: %v", err)
	}
	if trigger {
		endNoticeExecution(t, db, last)
		check(store.MaterializeTriggerNotifications(ctx))
		var status, content string
		check(db.QueryRow(`SELECT status,text FROM manager_trigger_notifications WHERE source_input_id=$1 AND conversation_id=$2`, last, noticeConversation).Scan(&status, &content))
		if status != "sent" || !strings.Contains(content, "public result") {
			t.Fatalf("wrong trigger handoff notice: %s %q", status, content)
		}
	} else {
		reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now(),result_summary='核对完毕' WHERE id=$1`, finalTurn)
		reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, last)
		report, err := store.ReportTaskResult(ctx, manager.TaskResult{TurnID: finalTurn})
		check(err)
		var reportSession string
		if report.TargetInputID == nil {
			t.Fatalf("no report received by originating chat: %+v", report)
		}
		check(db.QueryRow(`SELECT session_id::text FROM manager_inputs WHERE id=$1`, *report.TargetInputID).Scan(&reportSession))
		if reportSession != originChat {
			t.Fatalf("handoff result reached %q instead of originating chat %q", reportSession, originChat)
		}
	}
	detail, err := store.Task(ctx, workspace, owner, card.ID)
	check(err)
	if detail.TaskID != card.ID || detail.Agent.ID != c.ID || detail.Card == nil || detail.Card.State != "delivered" {
		t.Fatalf("wrong original task card: %+v", detail)
	}
}
