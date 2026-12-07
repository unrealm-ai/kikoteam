package repository

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestTaskCardConfirmationAfterExecutionEnds(t *testing.T) {
	for _, mode := range []string{"inline", "background", "stopped"} {
		t.Run(mode, func(t *testing.T) { testCardConfirmation(t, mode) })
	}
}

func testCardConfirmation(t *testing.T, mode string) {
	t.Helper()
	db, m, _, w, owner, agent, _ := managerFixture(t)
	store := m.Store.(*managerrepo.Store)
	ctx := t.Context()
	rules, err := store.HumanRecipients(ctx, w, owner, agent, &manager.HumanRecipients{Version: 1, Recipients: []manager.HumanRecipient{{
		Ref: service.SelectionRef{Provider: "web", Kind: "user", WorkspaceID: w, AgentID: agent, ExternalID: owner}, Scope: "复核", IsDefault: true,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.ResolveWebConversation(ctx, w, owner, agent)
	if err != nil {
		t.Fatal(err)
	}
	chat, _, err := m.CreateSession(ctx, w, owner, "confirm-card-chat", manager.CreateSession{ConversationID: c.ID, Mode: "chat", Input: &struct {
		Text string `json:"text"`
	}{Text: "请核对报表"}})
	if err != nil {
		t.Fatal(err)
	}
	var input string
	if err = db.QueryRow(`SELECT initial_input_id FROM manager_sessions WHERE id=$1`, chat.ID).Scan(&input); err != nil {
		t.Fatal(err)
	}
	chatID, turn := startHistoryTestTask(t, store, w, chat.ID, input)
	create := func(key string) string {
		t.Helper()
		v, err := store.WorkTool(ctx, manager.WorkScope{Identity: chatID.DelegationIdentity, InputID: input}, "create_task", manager.WorkArguments{RequestKey: key, Title: "复核" + key, Goal: "请核对报表"})
		if err != nil {
			t.Fatal(err)
		}
		var card struct {
			ID          string          `json:"task_id"`
			PlanVersion string          `json:"plan_version"`
			Progress    json.RawMessage `json:"progress"`
		}
		if err = json.Unmarshal(v.(json.RawMessage), &card); err != nil || card.ID == "" {
			t.Fatal(card, err)
		}
		if card.PlanVersion != "0" || strings.Contains(string(card.Progress), "steps") {
			t.Fatalf("new card without steps invented progress: %s", v)
		}
		return card.ID
	}
	target := create("first")
	other := create("second")
	origin := chat.ID
	active := chatID.DelegationIdentity
	if mode != "inline" {
		scope, err := store.DelegationSource(ctx, active)
		if err != nil {
			t.Fatal(err)
		}
		dg := manager.Delegation{Manager: m, Store: store}
		child, err := dg.Call(ctx, scope, "start_sub_session", manager.DelegationArgs{TaskID: target, Instruction: "核对报表", SourceFilesUnused: true})
		if err != nil {
			t.Fatal(err)
		}
		origin = child.(map[string]any)["sub_session_id"].(string)
		if err = db.QueryRow(`SELECT initial_input_id FROM manager_sessions WHERE id=$1`, origin).Scan(&input); err != nil {
			t.Fatal(err)
		}
		id, childTurn := startHistoryTestTask(t, store, w, origin, input)
		active, turn = id.DelegationIdentity, childTurn
	}
	scope := manager.HumanRuntimeScope{Identity: active, InputID: input}
	yes := true
	question := manager.HumanQuestion{TaskID: target, CandidateID: rules.Recipients[0].ID, RulesVersion: rules.Version,
		Goal: "是否同意提交报表？", Background: "报表已核对", KnownFacts: []manager.HumanFact{}, DecisionRequired: &yes,
		ProposedAction: "提交报表", ImpactScope: "测试工作区", IfNotConfirmed: "暂不提交", CompletionCriteria: []string{"取得明确决定"}}
	out, err := store.HumanTaskTool(ctx, scope, "request", "", &question)
	if err != nil {
		t.Fatal(err)
	}
	req := out.(manager.HumanRequest)
	var gates int
	if err = db.QueryRow(`SELECT jsonb_array_length(required_actions) FROM manager_sessions WHERE id=$1`, origin).Scan(&gates); err != nil || gates != 0 {
		t.Fatal(gates, err)
	}
	_, err = store.WorkTool(ctx, manager.WorkScope{Identity: active, InputID: input}, "finish_task", manager.WorkArguments{TaskID: target, Result: "测试"})
	if err == nil || !strings.Contains(err.Error(), "确认") {
		t.Fatalf("pending task should not be deliverable: %v", err)
	}
	// End and release the execution process before the human replies.
	reviewExec(t, db, `UPDATE manager_human_requests SET state='pending',fenced_at=now() WHERE id=$1`, req.ID)
	reviewExec(t, db, `UPDATE manager_turns SET status='interrupted',finished_at=now() WHERE id=$1`, turn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, input)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL,engine_id=NULL,assignment_id=NULL WHERE id=$1`, origin)
	var repeatScope manager.HumanRuntimeScope
	if mode == "inline" {
		next, _, err := m.SubmitInput(ctx, w, owner, chat.ID, "confirm-different-card", "另一张任务")
		if err != nil {
			t.Fatal(err)
		}
		nextID, nextTurn := chatID, manager.NewID()
		reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status)VALUES($1,$2,$3,$4,2,$5,1,'running')`, nextTurn, w, chat.ID, next.ID, nextID.AssignmentID)
		reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2,engine_id=$3,assignment_id=$4 WHERE id=$1`, chat.ID, nextTurn, nextID.EngineID, nextID.AssignmentID)
		reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, next.ID, nextTurn)
		nextScope := manager.WorkScope{Identity: nextID.DelegationIdentity, InputID: next.ID}

		progress, err := store.UpdateTaskProgress(ctx, nextScope, manager.ProgressUpdate{TaskID: other, BaseVersion: "0", Summary: "已核对另一张报表"})
		if err != nil || progress.PlanVersion != "1" || len(progress.Steps) != 0 {
			t.Fatalf("a card with no plan must accept its first factual update without inventing steps: %+v %v", progress, err)
		}
		if _, err = store.WorkTool(ctx, nextScope, "finish_task", manager.WorkArguments{TaskID: other, Result: "另一张已核对"}); err != nil {
			t.Fatal(err)
		}
		repeatScope = manager.HumanRuntimeScope{Identity: nextID.DelegationIdentity, InputID: next.ID}
		if _, err = store.HumanTaskTool(ctx, repeatScope, "request", "", &question); err == nil {
			t.Fatal("duplicate pending confirmation accepted")
		}
	}
	if mode == "stopped" {
		reviewExec(t, db, `UPDATE manager_sessions SET stop_revision=stop_revision+1,applied_stop_revision=applied_stop_revision+1 WHERE id=$1`, origin)
	}
	for i := 0; i < 2; i++ {
		_, err = store.AnswerHumanRequest(ctx, w, owner, req.ID, manager.HumanAnswer{Version: 1, Decision: "approve"})
		if (err != nil) != (mode == "stopped") {
			t.Fatalf("mode %s: %v", mode, err)
		}
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM manager_inputs i JOIN manager_task_card_inputs b ON b.input_id=i.id
 WHERE i.session_id=$1 AND i.human_request_id=$2 AND i.focus_task_id=$3 AND b.task_id=$3 AND b.edition=1 AND i.status='queued'`, origin, req.ID, target).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if mode == "stopped" && count != 0 || mode != "stopped" && count != 1 {
		t.Fatalf("mode %s queued %d", mode, count)
	}
	if mode == "inline" {
		question.Goal = "是否同意提交附件？"
		question.CompletionCriteria = nil // A model must not invent a missing acceptance criterion.
		second, err := store.HumanTaskTool(ctx, repeatScope, "request", "", &question)
		if err != nil || second.(manager.HumanRequest).ID == req.ID {
			t.Fatalf("next confirmation should be distinct: %+v %v", second, err)
		}
	}
}

func runtimeCardHumanReply(t *testing.T, w http.ResponseWriter, req runtimeRequest) bool {
	t.Helper()
	user := ""
	var tool string
	var outputs int
	for _, m := range req.Messages {
		if m.Role == "user" {
			user = reminderText(m.Content)
			tool = ""
			outputs = 0
		}
		if m.Role == "tool" {
			tool = reminderText(m.Content)
			outputs++
		}
	}
	if strings.Contains(user, "已收到本任务的人工答复") {
		humanTextStream(t, w, "TASK-CARD-RESUMED")
		return true
	}
	if strings.Contains(user, "card-human-create") && !strings.Contains(user, "card-human-run:") {
		if outputs == 0 {
			humanToolStream(t, w, []string{"mcp__task_cards__task_card_create"}, []any{map[string]any{"request_key": "card-human", "title": "E2E confirmation", "goal": "card-human-create"}})
		} else {
			humanTextStream(t, w, "CARD-CREATED")
		}
		return true
	}
	if _, tail, ok := strings.Cut(user, "card-human-send:"); ok && !strings.Contains(user, "card-human-run:") {
		if outputs == 0 {
			taskID := strings.Fields(tail)[0]
			humanToolStream(t, w, []string{"mcp__task_delegation__task_card_start_sub_session"}, []any{map[string]any{"task_id": taskID, "instructions": "card-human-run:" + taskID, "source_files_unused": true}})
		} else {
			humanTextStream(t, w, "CARD-DELEGATED")
		}
		return true
	}
	_, tail, background := strings.Cut(user, "card-human-run:")
	if !background {
		var ok bool
		_, tail, ok = strings.Cut(user, "card-human-ask:")
		if !ok {
			return false
		}
	}
	taskID := strings.Fields(tail)[0]
	switch outputs {
	case 0:
		candidate := "task_card_confirmation_list_candidates"
		if background {
			candidate = "mcp__human_confirmation__task_card_confirmation_list_candidates"
		}
		humanToolStream(t, w, []string{candidate}, []any{map[string]any{}})
	case 1:
		var list struct {
			Version string `json:"version"`
			Default struct {
				Candidate string `json:"candidateId"`
			} `json:"default_recipient"`
		}
		if e := json.Unmarshal([]byte(tool), &list); e != nil || list.Default.Candidate == "" {
			t.Errorf("candidate unavailable: %v, %s", e, tool)
			w.WriteHeader(500)
			return true
		}
		humanToolStream(t, w, []string{"task_card_confirmation_request"}, []any{map[string]any{
			"task_id": taskID, "candidateId": list.Default.Candidate, "rules_version": list.Version, "type": "approval", "background": "测试确认", "goal": "批准提交报表吗？", "knownFacts": []any{}, "completionCriteria": []string{"明确是否批准"}, "proposedAction": "提交测试报表", "impactScope": "测试", "ifNotConfirmed": "不提交",
		}})
	default:
		t.Error("provider called after successful terminal confirmation tool")
		humanTextStream(t, w, "UNEXPECTED")
	}
	return true
}

func testRuntimeCardHuman(t *testing.T, db *sql.DB, store *managerrepo.Store, base, workspace, actor, agent, path string, background bool, call func(string, string, any, string) map[string]any, wait func(func() bool), stop, restart func()) {
	t.Helper()
	_, err := store.HumanRecipients(t.Context(), workspace, actor, agent, &manager.HumanRecipients{Version: 1, Recipients: []manager.HumanRecipient{{
		Ref: service.SelectionRef{Provider: "web", Kind: "user", WorkspaceID: workspace, AgentID: agent, ExternalID: actor}, Scope: "报表", IsDefault: true,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	call("POST", path+"/inputs", map[string]string{"text": "card-human-create", "delivery_mode": "queue"}, "make-confirm-card")
	var id string
	wait(func() bool {
		return db.QueryRow(`SELECT id FROM manager_tasks WHERE card_title='E2E confirmation'`).Scan(&id) == nil
	})
	action := "card-human-ask:"
	if background {
		action = "card-human-send:"
	}
	call("POST", path+"/inputs", map[string]string{"text": action + id, "delivery_mode": "queue"}, "ask-confirm-card")
	var request string
	wait(func() bool {
		return db.QueryRow(`SELECT r.id FROM manager_human_requests r JOIN manager_sessions s ON s.id=r.session_id WHERE card_task_id=$1 AND r.state='pending' AND s.active_turn_id IS NULL AND s.required_actions='[]'`, id).Scan(&request) == nil
	})
	stop()
	call("POST", base+"/human-requests/"+request+"/answer", map[string]any{"version": "1", "decision": "approve"}, "")
	restart()
	wait(func() bool {
		var count int
		return db.QueryRow(`SELECT count(*) FROM manager_human_requests r JOIN manager_inputs i ON i.id=r.resume_input_id JOIN manager_turns t ON t.id=i.turn_id WHERE r.id=$1 AND i.focus_task_id=$2 AND t.status='completed' AND t.result_summary='TASK-CARD-RESUMED'`, request, id).Scan(&count) == nil && count == 1
	})
}

// The confirmation rules and channel fixtures exercise the production task-card
// boundary; a bare legacy Session is intentionally not eligible.
func attachHumanTestCard(t *testing.T, db *sql.DB, session, input string) {
	t.Helper()
	reviewExec(t, db, `UPDATE manager_tasks k SET card_title=COALESCE(k.card_title,'确认测试'),card_goal=COALESCE(k.card_goal,'核对确认事项'),card_edition=COALESCE(k.card_edition,1)
 FROM manager_sessions s WHERE s.id=$1 AND k.id=s.task_id AND k.card_title IS NULL`, session)
	reviewExec(t, db, `INSERT INTO manager_task_card_editions(task_id,edition,requirements)
 SELECT k.id,k.card_edition,'核对确认事项' FROM manager_tasks k JOIN manager_sessions s ON s.task_id=k.id WHERE s.id=$1 ON CONFLICT DO NOTHING`, session)
	reviewExec(t, db, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition)
 SELECT i.id,k.id,k.card_edition FROM manager_tasks k JOIN manager_sessions s ON s.task_id=k.id
 JOIN manager_inputs i ON i.session_id=s.id WHERE s.id=$1 AND i.id=$2 ON CONFLICT DO NOTHING`, session, input)
}

func bindSeededHumanTestRequest(t *testing.T, db *sql.DB, request string) {
	t.Helper()
	var session, input string
	if err := db.QueryRow(`SELECT session_id,input_id FROM manager_human_requests WHERE id=$1`, request).Scan(&session, &input); err != nil {
		t.Fatal(err)
	}
	attachHumanTestCard(t, db, session, input)
	reviewExec(t, db, `UPDATE manager_human_requests r SET card_task_id=s.task_id,card_edition=k.card_edition
 FROM manager_sessions s JOIN manager_tasks k ON k.id=s.task_id WHERE r.id=$1 AND r.session_id=s.id`, request)
}
