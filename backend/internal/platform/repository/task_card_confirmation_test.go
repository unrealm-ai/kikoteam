package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	managercontroller "github.com/unrealm-ai/kikoteam/backend/internal/manager/controller"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/humanconfirmation"
	workmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/workitems"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestTaskCardConfirmationAfterExecutionEnds(t *testing.T) {
	for _, mode := range []string{"inline", "background", "stopped", "control-stop", "replace-inline", "replace-background-form", "revise-inline", "revise-background", "cx-revise-inline", "cx-revise-background"} {
		t.Run(mode, func(t *testing.T) { testCardConfirmation(t, mode) })
	}
}

func testCardConfirmation(t *testing.T, mode string) {
	t.Helper()
	db, m, _, w, owner, agent, _ := managerFixture(t)
	store := m.Store.(*managerrepo.Store)
	ctx := t.Context()
	cx := strings.HasPrefix(mode, "cx-")
	if cx {
		mode = strings.TrimPrefix(mode, "cx-")
		models := &service.ModelService{Store: NewModelStore(db), Secret: []byte(strings.Repeat("x", 40)), LocalCodex: localCodexFixture{}}
		cfg := service.ModelConfig{Protocol: service.LocalCodexProtocol, ModelID: "gpt-test-sol", Name: "CX confirmation model"}
		receipt, err := models.Test(ctx, w, owner, service.ModelTestRequest{ModelConfig: cfg})
		if err != nil {
			t.Fatal(err)
		}
		profile, err := models.Save(ctx, w, owner, "", service.ModelSaveRequest{ModelConfig: cfg, TestReceipt: receipt.Receipt})
		if err != nil {
			t.Fatal(err)
		}
		codex, err := (&service.AgentService{Store: NewAgentStore(db)}).Create(ctx, w, owner, service.AgentCreate{Name: "CX confirmation", ModelProfileID: profile.ID})
		if err != nil {
			t.Fatal(err)
		}
		agent = codex.ID
	}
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
	inline := strings.HasSuffix(mode, "inline")
	var mutationTarget string
	if inline {
		mutationTarget = create("independent-write-check")
	}
	if !inline {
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
	if !inline {
		question.TaskID = "" // the model-facing task schema omits the selector
	}
	out, err := store.HumanTaskTool(ctx, scope, "request", "", &question)
	if err != nil {
		t.Fatal(err)
	}
	req := out.(manager.HumanRequest)
	if req.Fenced || req.State != "preparing" || req.Question.TaskID != target {
		t.Fatalf("receipt reported drain before Engine: %+v", req)
	}

	var gates int
	if err = db.QueryRow(`SELECT jsonb_array_length(required_actions) FROM manager_sessions WHERE id=$1`, origin).Scan(&gates); err != nil || gates != 0 {
		t.Fatal(gates, err)
	}
	_, err = store.WorkTool(ctx, manager.WorkScope{Identity: active, InputID: input}, "finish_task", manager.WorkArguments{TaskID: target, Result: "测试"})
	var denied *manager.Error
	if !errors.As(err, &denied) || denied.Code != "task_waiting_confirmation" {
		t.Fatalf("pending task should not be deliverable: %v", err)
	}
	if inline {
		actor := manager.WorkScope{Identity: active, InputID: input}
		note, e := store.UpdateTaskProgress(ctx, actor, manager.ProgressUpdate{TaskID: target, BaseVersion: "0", Summary: "已核对三份报表"})
		if e != nil || note.PlanVersion != "0" {
			t.Fatalf("factual note advanced or failed: %+v %v", note, e)
		}
		steps := []manager.ProgressStep{{ID: "submit", Label: "提交", Status: "done"}}
		_, e = store.UpdateTaskProgress(ctx, actor, manager.ProgressUpdate{TaskID: target, BaseVersion: "0", Summary: "提交了", Steps: &steps})
		if !errors.As(e, &denied) || denied.Code != "task_waiting_confirmation" {
			t.Fatalf("waiting card accepted new step state: %v", e)
		}
		if _, e = store.WorkTool(ctx, actor, "get_card", manager.WorkArguments{TaskID: other}); e != nil {
			t.Fatalf("one waiting card gated another card: %v", e)
		}
		if _, e = store.UpdateTaskProgress(ctx, actor, manager.ProgressUpdate{TaskID: mutationTarget, BaseVersion: "0", Summary: "推进另一张卡"}); e != nil {
			t.Fatalf("Manager denied an authorized update on the independent card: %v", e)
		}

		store.RuntimeRoot = t.TempDir()
		store.WorkAssets, e = skillasset.NewStore(ctx, skillasset.Config{LocalRoot: t.TempDir()})
		if e != nil {
			t.Fatal(e)
		}
		dir := filepath.Join(store.RuntimeRoot, "workspaces", w, "projects", "conv-"+c.ID)
		if e = os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("verified only"), 0600); e != nil {
			t.Fatal(e)
		}
		material, e := store.WorkTool(ctx, actor, "artifact_publish", manager.WorkArguments{TaskID: target, Path: "notes.txt", Purpose: "supporting_material"})
		if e != nil {
			t.Fatal(e)
		}
		body, e := json.Marshal(material)
		if e != nil {
			t.Fatal(e)
		}
		var saved struct {
			File manager.FileRef `json:"file"`
		}
		if e = json.Unmarshal(body, &saved); e != nil || saved.File.Kind != manager.FileCardMaterial || strings.Contains(string(body), "digest") {
			t.Fatalf("material returned the wrong reference: %s %v", body, e)
		}
		if _, e = store.WorkTool(ctx, actor, "file_materialize", manager.WorkArguments{TaskID: target, File: &saved.File}); e != nil {
			t.Fatal(e)
		}
		download, data, e := m.TaskArtifact(ctx, w, owner, target, saved.File.ID)
		if e != nil || download.Name != "notes.txt" || string(data) != "verified only" {
			t.Fatalf("supporting material not downloadable from its card: %+v %q %v", download, data, e)
		}
		if _, _, e = m.TaskArtifact(ctx, w, owner, other, saved.File.ID); e == nil {
			t.Fatal("material accessible from an unrelated card")
		}
		_, e = store.WorkTool(ctx, actor, "artifact_publish", manager.WorkArguments{TaskID: target, Path: "notes.txt"})
		if !errors.As(e, &denied) || denied.Code != "task_waiting_confirmation" {
			t.Fatalf("waiting card published deliverable: %v", e)
		}
		var count int
		if e = db.QueryRow(`SELECT count(*) FROM manager_task_card_artifacts WHERE task_id=$1`, target).Scan(&count); e != nil || count != 0 {
			t.Fatalf("material counted as deliverable: %d %v", count, e)
		}
	}
	// This call never reaches the provider: even a preflight performed
	// before receipt must revalidate once it acquires the Session lock.
	err = store.RecordCapabilityCall(ctx, active, manager.CapabilityCall{ID: manager.NewID(), InputID: input, Status: "authorized"})
	if !errors.As(err, &denied) || denied.Code != "turn_tool_window_closed" {
		t.Fatalf("new external side effect authorized after receipt: %v", err)
	}
	// End and release the execution process before the human replies.
	reviewExec(t, db, `UPDATE manager_human_requests SET state='pending',fenced_at=now() WHERE id=$1`, req.ID)
	reviewExec(t, db, `UPDATE manager_turns SET status='interrupted',finished_at=now() WHERE id=$1`, turn)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, input)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL,engine_id=NULL,assignment_id=NULL WHERE id=$1`, origin)
	if mode == "inline" || mode == "background" {
		comment, err := m.AddWebCardComment(ctx, w, owner, target, "confirmation-held-comment", "补充事实，不修改确认范围")
		if err != nil || !comment.WaitingConfirmation {
			t.Fatalf("pending confirmation comment: %+v %v", comment, err)
		}
		var held bool
		if err = db.QueryRow(`SELECT queued_input_id IS NULL AND held_for_confirmation FROM manager_task_card_comments WHERE id=$1`, comment.ID).Scan(&held); err != nil || !held {
			t.Fatalf("pending comment woke the agent: %v %v", held, err)
		}
	}
	if strings.HasPrefix(mode, "revise-") {
		testCardReapproval(t, store, w, owner, target, other, active, req, question, cx)
		return
	}
	if strings.HasPrefix(mode, "replace-") {
		sourceInput := input
		if inline {
			next, _, err := m.SubmitInput(ctx, w, owner, chat.ID, "confirm-replacement", "改成核对明细")
			if err != nil {
				t.Fatal(err)
			}
			nextTurn := manager.NewID()
			reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status)VALUES($1,$2,$3,$4,2,$5,1,'running')`, nextTurn, w, chat.ID, next.ID, chatID.AssignmentID)
			reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2,engine_id=$3,assignment_id=$4 WHERE id=$1`, chat.ID, nextTurn, chatID.EngineID, chatID.AssignmentID)
			reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, next.ID, nextTurn)
			sourceInput = next.ID
		} else if err = db.QueryRow(`SELECT initial_input_id FROM manager_sessions WHERE id=$1`, chat.ID).Scan(&sourceInput); err != nil {
			t.Fatal(err)
		}
		testCardConfirmationReplacement(t, store, manager.HumanRuntimeScope{Identity: chatID.DelegationIdentity, InputID: sourceInput}, question, req, w, owner, origin, mode)
		return
	}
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

		if _, err = store.WorkTool(ctx, nextScope, "supplement_card", manager.WorkArguments{TaskID: target, Changes: "另发给其他人"}); err == nil || !strings.Contains(err.Error(), "确认范围") {
			t.Fatalf("approval-changing supplement should be rejected before mutation: %v", err)
		}
		for _, patch := range []manager.WorkArguments{
			{TaskID: target, Deliverables: []manager.Deliverable{{Filename: "changed.pdf"}}, PreserveConfirmation: true},
			{TaskID: target, NeedsAcceptance: true, PreserveConfirmation: true},
		} {
			_, err = store.WorkTool(ctx, nextScope, "supplement_card", patch)
			var denied *manager.Error
			if !errors.As(err, &denied) || denied.Code != "task_confirmation_scope_changed" {
				t.Fatalf("delivery change bypassed the pending confirmation: %v", err)
			}
		}
		note, err := store.WorkTool(ctx, nextScope, "supplement_card", manager.WorkArguments{TaskID: target, Changes: "备注：原始报表归档名为日报", PreserveConfirmation: true})
		if err != nil || note.(map[string]any)["status"] != "recorded" || note.(map[string]any)["waiting_confirmation"] != true {
			t.Fatalf("unrelated supplement must preserve existing gate: %+v %v", note, err)
		}
		var reqText string
		if err = db.QueryRow(`SELECT requirements FROM manager_task_card_editions WHERE task_id=$1 AND edition=1`, target).Scan(&reqText); err != nil || !strings.Contains(reqText, "归档名为日报") || strings.Contains(reqText, "另发给其他人") {
			t.Fatalf("incorrect approved-scope preservation: %s %v", reqText, err)
		}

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
	if mode == "control-stop" {
		var sourceInput string
		if err = db.QueryRow(`SELECT initial_input_id FROM manager_sessions WHERE id=$1`, chat.ID).Scan(&sourceInput); err != nil {
			t.Fatal(err)
		}
		if _, err = store.WorkTool(ctx, manager.WorkScope{Identity: chatID.DelegationIdentity, InputID: sourceInput}, "stop_card", manager.WorkArguments{TaskID: target}); err != nil {
			t.Fatal(err)
		}
	}
	stopped := mode == "stopped" || mode == "control-stop"
	for i := 0; i < 2; i++ {
		_, err = store.AnswerHumanRequest(ctx, w, owner, req.ID, manager.HumanAnswer{Version: 1, Decision: "approve"})
		if (err != nil) != stopped {
			t.Fatalf("mode %s: %v", mode, err)
		}
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM manager_inputs i JOIN manager_task_card_inputs b ON b.input_id=i.id
 WHERE i.session_id=$1 AND i.human_request_id=$2 AND i.focus_task_id=$3 AND b.task_id=$3 AND b.edition=1 AND i.status='queued'`, origin, req.ID, target).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if stopped && count != 0 || !stopped && count != 1 {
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

func testCardReapproval(t *testing.T, store *managerrepo.Store, workspace, owner, target, other string, active manager.DelegationIdentity, old manager.HumanRequest, question manager.HumanQuestion, cx bool) {
	t.Helper()
	ctx, db := t.Context(), store.DB
	if _, err := store.AnswerHumanRequest(ctx, workspace, owner, old.ID, manager.HumanAnswer{Version: 1, Decision: "revise", Text: "仅保留本月数据"}); err != nil {
		t.Fatal(err)
	}
	var input string
	if err := db.QueryRowContext(ctx, "SELECT resume_input_id FROM manager_human_requests WHERE id=$1", old.ID).Scan(&input); err != nil {
		t.Fatal(err)
	}
	turn := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,2,$5,1,'running')`, turn, workspace, active.SessionID, input, active.AssignmentID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, input, turn)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2,engine_id=$3,assignment_id=$4 WHERE id=$1`, active.SessionID, turn, active.EngineID, active.AssignmentID)
	scope := manager.HumanRuntimeScope{Identity: active, InputID: input}
	no, required := false, true
	form := question
	form.TaskID = ""
	form.DecisionRequired = &no
	form.Questions = []manager.HumanQuestionItem{{ID: "period", Text: "统计周期", Required: &required, AnswerType: "text"}}
	_, err := store.HumanTaskTool(ctx, scope, "request", "", &form)
	var denied *manager.Error
	if !errors.As(err, &denied) || denied.Code != "human_reapproval_required" {
		t.Fatalf("Manager accepted form or gave wrong rejection in correction: %v", err)
	}
	wrong := question
	wrong.TaskID = other
	if _, err = store.HumanTaskTool(ctx, scope, "request", "", &wrong); err == nil {
		t.Fatal("correction can address an unrelated card")
	}
	var gateStillHeld bool
	if err = db.QueryRowContext(ctx, "SELECT card_gate_released_at IS NULL FROM manager_human_requests WHERE id=$1", old.ID).Scan(&gateStillHeld); err != nil || !gateStillHeld {
		t.Fatalf("rejected correction changed the old gate: %v %v", gateStillHeld, err)
	}
	question.TaskID = ""
	question.Goal = "仅保留本月数据，是否批准提交？"
	if cx {
		testCardReapprovalMCP(t, store, scope, workspace, owner, old.ID, target, other, question)
		return
	}
	out, err := store.HumanTaskTool(ctx, scope, "request", "", &question)
	if err != nil {
		t.Fatal(err)
	}
	next := out.(manager.HumanRequest)
	if next.ID == old.ID || next.Question.TaskID != target || next.Question.AnswerType != "decision" {
		t.Fatalf("reapproval did not bind to the original card: %+v", next)
	}
}

// Drive the actual Manager config and MCP entries; the native Engine seam is
// exercised separately. The new approval must derive the original card from
// the trusted input and keep settlement pending.
func testCardReapprovalMCP(t *testing.T, store *managerrepo.Store, scope manager.HumanRuntimeScope, workspace, owner, old, target, other string, q manager.HumanQuestion) {
	t.Helper()
	engineSecret := strings.Repeat("x", 40)
	mux := http.NewServeMux()
	(&managercontroller.Server{Service: &manager.Service{Store: store}, Engines: store, EngineToken: engineSecret,
		ResolveModelKey: func(context.Context, string, string, manager.Configuration) (string, error) { return "", nil },
	}).Routes(mux)
	query := url.Values{
		"engine_id": {scope.Identity.EngineID}, "assignment_id": {scope.Identity.AssignmentID},
		"generation": {fmt.Sprint(scope.Identity.Generation)}, "input_id": {scope.InputID},
		"task_cards": {"1"}, "sub_sessions": {"1"}, "fixed_chat_catalog": {"1"},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/internal/v1/sessions/"+scope.Identity.SessionID+"/harness-config?"+query.Encode(), nil)
	req.Header.Set("Authorization", "Bearer "+engineSecret)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var cfg manager.HarnessConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); rec.Code != http.StatusOK || err != nil || cfg.Configuration.Harness != "codex" ||
		cfg.CardBoundaryMCPToken == "" || cfg.HumanToolsToken == "" {
		t.Fatalf("CX correction config not complete: HTTP %d (%v)", rec.Code, err)
	}
	unwrapped, err := manager.VerifyCardBoundaryMCP(engineSecret, "correction-"+cfg.Mode, scope.InputID, cfg.CardBoundaryMCPToken)
	if err != nil || unwrapped != scope.Identity {
		t.Fatalf("incorrect correction identity: %v", err)
	}
	if _, err := manager.VerifyCardBoundaryMCP(engineSecret, cfg.Mode, scope.InputID, cfg.CardBoundaryMCPToken); err == nil {
		t.Fatal("correction credential authorized an ordinary profile")
	}
	args := map[string]any{"type": "approval", "candidate_id": q.CandidateID, "rules_version": fmt.Sprint(q.RulesVersion),
		"goal": q.Goal, "known_facts": q.KnownFacts, "background": q.Background, "completion_criteria": q.CompletionCriteria,
		"proposed_action": q.ProposedAction, "if_not_confirmed": q.IfNotConfirmed, "impact_scope": q.ImpactScope,
	}
	if cfg.Mode == "chat" {
		args["task_id"] = target
	}
	body, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, humanconfirmation.BoundaryMCPPrefix+"correction-"+cfg.Mode, strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_card_confirmation_request","arguments":`+string(body)+`}}`))
	req.Header.Set("Authorization", "Bearer "+cfg.CardBoundaryMCPToken)
	req.Header.Set("X-Kiko-Human-Input", scope.InputID)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var result struct {
		Result struct {
			IsError bool                                 `json:"isError"`
			Meta    map[string]struct{ Kind, ID string } `json:"_meta"`
		}
	}
	if err = json.Unmarshal(rec.Body.Bytes(), &result); rec.Code != http.StatusOK || err != nil ||
		result.Result.IsError || result.Result.Meta["kiko_boundary"].Kind != "human" {
		t.Fatalf("correction MCP rejected: HTTP %d %s (%v)", rec.Code, rec.Body, err)
	}
	next := result.Result.Meta["kiko_boundary"].ID
	var card, state, kind string
	var fenced bool
	err = store.DB.QueryRowContext(t.Context(), `SELECT card_task_id,state,question->>'answer_type',fenced_at IS NOT NULL
 FROM manager_human_requests WHERE id=$1 AND session_id=$2 AND input_id=$3`, next, scope.Identity.SessionID, scope.InputID).
		Scan(&card, &state, &kind, &fenced)
	if err != nil || next == old || card != target || state != "preparing" || kind != "decision" || fenced {
		t.Fatalf("correction did not retain original card and honest pending fence: %s %s %s %t %v", card, state, kind, fenced, err)
	}

	// Simulate the native Engine's completed fence, then approve through
	// the real Manager and read only the confirmed card via its MCP.
	db := store.DB
	reviewExec(t, db, `UPDATE manager_human_requests SET state='pending',fenced_at=now() WHERE id=$1`, next)
	reviewExec(t, db, `UPDATE manager_turns SET status='interrupted',finished_at=now() WHERE input_id=$1`, scope.InputID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, scope.InputID)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, scope.Identity.SessionID)
	if _, err := store.AnswerHumanRequest(t.Context(), workspace, owner, next, manager.HumanAnswer{Version: 1, Decision: "approve"}); err != nil {
		t.Fatal(err)
	}
	var resume string
	if err := db.QueryRowContext(t.Context(), `SELECT resume_input_id FROM manager_human_requests WHERE id=$1`, next).Scan(&resume); err != nil {
		t.Fatal(err)
	}
	resumeTurn := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status)
 VALUES($1,$2,$3,$4,3,$5,$6,'running')`, resumeTurn, workspace, scope.Identity.SessionID, resume, scope.Identity.AssignmentID, scope.Identity.Generation)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, resume, resumeTurn)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1`, scope.Identity.SessionID, resumeTurn)

	if err := workmcp.Register(mux, store, engineSecret); err != nil {
		t.Fatal(err)
	}
	bearer, err := manager.SignWorkTool(engineSecret, "mcp-task-cards", resume, scope.Identity)
	if err != nil {
		t.Fatal(err)
	}
	workPath := "/mcp/work-items/task-cards"
	argsJSON := fmt.Sprintf(`{"task_id":%q}`, target)
	if cfg.Mode == "task" {
		workPath += "?profile=task"
		argsJSON = "{}"
	}
	call := func(name, args string) struct {
		IsError bool           `json:"isError"`
		Content map[string]any `json:"structuredContent"`
	} {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, workPath, strings.NewReader(
			fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)))
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set(manager.WorkInputHeader, resume)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var response struct {
			Result struct {
				IsError bool           `json:"isError"`
				Content map[string]any `json:"structuredContent"`
			} `json:"result"`
		}
		err := json.Unmarshal(w.Body.Bytes(), &response)
		if err != nil || w.Code != http.StatusOK || response.Result.Content == nil {
			t.Fatalf("bad task-card MCP response for approval continuation: %d %s %v", w.Code, w.Body, err)
		}
		return response.Result
	}
	got := call("task_card_get", argsJSON)
	if got.IsError || got.Content["task_id"] != target {
		t.Fatalf("approved continuation could not read its original card: %+v", got)
	}
	resultArgs := `{"result":"已按复核批准的当月口径完成报表"}`
	if cfg.Mode == "chat" {
		if otherCard := call("task_card_get", fmt.Sprintf(`{"task_id":%q}`, other)); !otherCard.IsError || otherCard.Content["task_id"] != nil {
			t.Fatalf("approved continuation read a different card in the same chat: %+v", otherCard)
		}
		if list := call("task_card_list", "{}"); !list.IsError || list.Content["items"] != nil {
			t.Fatalf("approved continuation could browse sibling cards: %+v", list)
		}
		resultArgs = fmt.Sprintf(`{"task_id":%q,"result":"已按复核批准的当月口径完成报表"}`, target)
	}
	if result := call("task_card_submit_result", resultArgs); result.IsError {
		t.Fatalf("after reading the correct card, the approved continuation could not finish it: %+v", result)
	}
	var finalState string
	if err := db.QueryRowContext(t.Context(), `SELECT e.state FROM manager_task_card_editions e JOIN manager_tasks k ON k.id=e.task_id AND k.card_edition=e.edition WHERE k.id=$1`, target).Scan(&finalState); err != nil || finalState != "delivered" {
		t.Fatalf("expected the approved card to finish: %s %v", finalState, err)
	}
}

func testCardConfirmationReplacement(t *testing.T, store *managerrepo.Store, scope manager.HumanRuntimeScope, question manager.HumanQuestion, old manager.HumanRequest, workspace, owner, origin, mode string) {
	t.Helper()
	ctx, db := t.Context(), store.DB
	question.Goal = "确认新的报表明细"
	answer := manager.HumanAnswer{Version: 1, Decision: "approve"}
	if strings.HasSuffix(mode, "form") {
		no, required := false, true
		question.DecisionRequired = &no
		question.Questions = []manager.HumanQuestionItem{{ID: "period", Text: "填核对周期", Required: &required, AnswerType: "text"}}
		answer.Decision = "information"
		answer.Answers = []manager.HumanAnswerItem{{QuestionID: "period", Value: "本月"}}
	}
	if _, err := store.ReplaceCardConfirmation(ctx, scope, old.ID, old.Version+1, &question); err == nil {
		t.Fatal("accepted wrong predecessor version")
	}
	invalid := question
	invalid.Goal = ""
	if _, err := store.ReplaceCardConfirmation(ctx, scope, old.ID, old.Version, &invalid); err == nil {
		t.Fatal("accepted invalid replacement")
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM manager_human_requests WHERE id=$1`, old.ID).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("invalid replacement mutated predecessor: %q, %v", state, err)
	}
	out, err := store.ReplaceCardConfirmation(ctx, scope, old.ID, old.Version, &question)
	if err != nil {
		t.Fatal(err)
	}
	next := out.(manager.HumanRequest)
	if next.ID == old.ID || next.State != "pending" || next.Question.Goal != question.Goal {
		t.Fatalf("bad new confirmation: %+v", next)
	}
	replay, err := store.ReplaceCardConfirmation(ctx, scope, old.ID, old.Version, &question)
	if err != nil || replay.(manager.HumanRequest).ID != next.ID {
		t.Fatalf("retry did not replay original replacement: %v, %v", replay, err)
	}
	if _, err = store.AnswerHumanRequest(ctx, workspace, owner, old.ID, manager.HumanAnswer{Version: old.Version, Decision: "approve"}); err == nil {
		t.Fatal("old confirmation accepted a late decision")
	}
	cards, err := store.WorkTool(ctx, manager.WorkScope{Identity: scope.Identity, InputID: scope.InputID}, "get_card", manager.WorkArguments{TaskID: question.TaskID})
	if err != nil || !strings.Contains(string(cards.(json.RawMessage)), next.ID) {
		t.Fatalf("active confirmation not discoverable: %v, %v", cards, err)
	}
	if _, err = store.ClaimHumanNotices(ctx, 10, false); err != nil {
		t.Fatal(err)
	}
	var notices int
	if err = db.QueryRow(`SELECT count(*) FROM manager_inputs WHERE source_kind='system' AND text LIKE '%'||$1||'%'`, manager.HumanShortCode(next.ID, next.Version)).Scan(&notices); err != nil || notices != 1 {
		t.Fatalf("new Web confirmation notice missing: %d, %v", notices, err)
	}
	if _, err = store.AnswerHumanRequest(ctx, workspace, owner, next.ID, answer); err != nil {
		t.Fatal(err)
	}
	if _, err = store.ReplaceCardConfirmation(ctx, scope, next.ID, next.Version, &question); err == nil {
		t.Fatal("accepted replacement of submitted conclusion")
	}
	var oldVersion int64
	var resumed string
	if err = db.QueryRow(`SELECT o.state,o.version,i.session_id FROM manager_human_requests o JOIN manager_human_requests n ON n.replaces_request_id=o.id
 JOIN manager_inputs i ON i.id=n.resume_input_id WHERE o.id=$1 AND o.resume_input_id IS NULL AND o.card_gate_released_at IS NOT NULL`, old.ID).Scan(&state, &oldVersion, &resumed); err != nil || state != "cancelled" || oldVersion != old.Version || resumed != origin {
		t.Fatalf("wrong cancelled or continuation state: %s, %d, %s, %v", state, oldVersion, resumed, err)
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
	// Check the actual schema Pi sends to the model, not just the arguments
	// that this deterministic model will choose to submit.
	var confirmationSchema *struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	for _, tool := range req.Tools {
		if tool.Function.Name == "task_card_confirmation_request" {
			if err := json.Unmarshal(tool.Function.Parameters, &confirmationSchema); err != nil {
				t.Error(err)
			}
			break
		}
	}
	if confirmationSchema == nil {
		t.Error("Pi did not expose the confirmation schema")
	} else {
		_, exposesTaskID := confirmationSchema.Properties["task_id"]
		requiresTaskID := false
		for _, field := range confirmationSchema.Required {
			requiresTaskID = requiresTaskID || field == "task_id"
		}
		if exposesTaskID == background || requiresTaskID == background {
			t.Errorf("wrong task_id on confirmation schema: background=%t exposed=%t required=%t", background, exposesTaskID, requiresTaskID)
		}
	}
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
		args := map[string]any{
			"candidate_id": list.Default.Candidate, "rules_version": list.Version, "type": "approval", "background": "测试确认", "goal": "批准提交报表吗？", "known_facts": []any{}, "completion_criteria": []string{"明确是否批准"}, "proposed_action": "提交测试报表", "impact_scope": "测试", "if_not_confirmed": "不提交",
		}
		if !background {
			args["task_id"] = taskID
		}
		humanToolStream(t, w, []string{"task_card_confirmation_request"}, []any{args})
	case 2:
		if !strings.Contains(tool, "accepted") {
			t.Errorf("card receipt did not reach the model: %s", tool)
		}
		humanTextStream(t, w, "CARD-CONFIRMATION-ACK")
	default:
		t.Error("provider repeated the confirmation")
		humanTextStream(t, w, "UNEXPECTED")
	}
	return true
}

func testRuntimeCardHuman(t *testing.T, db *sql.DB, store *managerrepo.Store, base, workspace, actor, agent, path string, background bool, browser, origin, token string, call func(string, string, any, string) map[string]any, wait func(func() bool), stop, restart func()) {
	t.Helper()
	_, err := store.HumanRecipients(t.Context(), workspace, actor, agent, &manager.HumanRecipients{Version: 1, Recipients: []manager.HumanRecipient{{
		Ref: service.SelectionRef{Provider: "web", Kind: "user", WorkspaceID: workspace, AgentID: agent, ExternalID: actor}, Scope: "报表", IsDefault: true,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	browserPhase := func(phase string, ids ...string) {
		t.Helper()
		mode := "inline"
		if background {
			mode = "background"
		}
		cmd := exec.CommandContext(t.Context(), "node", append([]string{browser, origin, workspace, agent, phase, mode}, ids...)...)
		cmd.Stdin = strings.NewReader(token)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Chrome %s: %v\n%s", phase, err, output)
		} else {
			t.Logf("%s", output)
		}
	}
	if browser == "" {
		call("POST", path+"/inputs", map[string]string{"text": "card-human-create", "delivery_mode": "queue"}, "make-confirm-card")
	} else {
		browserPhase("begin")
	}
	var id string
	wait(func() bool {
		return db.QueryRow(`SELECT id FROM manager_tasks WHERE card_title='E2E confirmation'`).Scan(&id) == nil
	})
	action := "card-human-ask:"
	if background {
		action = "card-human-send:"
	}
	if browser == "" {
		call("POST", path+"/inputs", map[string]string{"text": action + id, "delivery_mode": "queue"}, "ask-confirm-card")
	}
	var request string
	wait(func() bool {
		return db.QueryRow(`SELECT r.id FROM manager_human_requests r JOIN manager_sessions s ON s.id=r.session_id WHERE card_task_id=$1 AND r.state='pending' AND s.active_turn_id IS NULL AND s.required_actions='[]'`, id).Scan(&request) == nil
	})
	var replied bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT FROM manager_session_events e JOIN manager_human_requests r ON r.session_id=e.session_id
 WHERE r.id=$1 AND e.event->>'turn_id'=r.turn_id::text AND e.event->>'type'='agent.message'
 AND e.event#>>'{content,0,text}'='CARD-CONFIRMATION-ACK')`, request).Scan(&replied); err != nil || !replied {
		t.Fatalf("card request did not allow a final reply on the initiating turn: %t %v", replied, err)
	}
	stop()
	if browser == "" {
		call("POST", base+"/human-requests/"+request+"/answer", map[string]any{"version": "1", "decision": "approve"}, "")
	} else {
		browserPhase("approve", id, request)
	}
	restart()
	wait(func() bool {
		var count int
		return db.QueryRow(`SELECT count(*) FROM manager_human_requests r JOIN manager_inputs i ON i.id=r.resume_input_id JOIN manager_turns t ON t.id=i.turn_id WHERE r.id=$1 AND i.focus_task_id=$2 AND t.status='completed' AND t.result_summary='TASK-CARD-RESUMED'`, request, id).Scan(&count) == nil && count == 1
	})
	if browser != "" {
		browserPhase("verify", id)
	}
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
