package repository

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	managercontroller "github.com/unrealm-ai/kikoteam/backend/internal/manager/controller"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestXiaohongshuModelConfirmationAndScopedClaim(t *testing.T) {
	db, sessions, _, workspace, owner, agent, _ := managerFixture(t)
	ctx := t.Context()
	store := &managerrepo.Store{DB: db}
	rules, err := store.HumanRecipients(ctx, workspace, owner, agent, &manager.HumanRecipients{Version: 1, Recipients: []manager.HumanRecipient{
		{Ref: service.SelectionRef{Kind: "user", Provider: "web", WorkspaceID: workspace, AgentID: agent, ExternalID: owner}, IsDefault: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := sessions.CreateConversation(ctx, workspace, owner, manager.CreateConversation{AgentID: agent})
	if err != nil {
		t.Fatal(err)
	}
	task, _, err := sessions.CreateSession(ctx, workspace, owner, "test-xhs-claim", manager.CreateSession{ConversationID: conv.ID, Mode: "task", Input: &struct {
		Text string `json:"text"`
	}{Text: "Synthetic publication"}})
	if err != nil {
		t.Fatal(err)
	}
	identity := manager.DelegationIdentity{SessionID: task.ID, EngineID: manager.NewID(), AssignmentID: manager.NewID(), Generation: 1}
	if err = store.RegisterEngine(ctx, manager.Engine{ID: identity.EngineID, HostID: "xhs-testing", Endpoint: "http://127.0.0.1:1", Capacity: 1}); err != nil {
		t.Fatal(err)
	}
	input, turn := *task.InitialInputID, manager.NewID()
	attachHumanTestCard(t, db, task.ID, input)
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,1,$5,1,'running')`, turn, workspace, task.ID, input, identity.AssignmentID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, input, turn)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2,engine_id=$3,assignment_id=$4,generation=1 WHERE id=$1`, task.ID, turn, identity.EngineID, identity.AssignmentID)
	scope := manager.HumanRuntimeScope{Identity: identity, InputID: input}
	binding := manager.NewID()
	reviewExec(t, db, `INSERT INTO platform_xiaohongshu_employee_bindings(id,workspace_id,agent_id,account_id,account_name,bound_by) VALUES($1,$2,$3,'user-fixture','测试账号',$4)`, binding, workspace, agent, owner)
	checkXiaohongshuMCPAuth(t, &xhsCatalogFixture{store: store, service: sessions, scope: scope, workspace: workspace, agent: agent, actor: owner, binding: binding})
	review := strings.Repeat("拟", 1500)
	payload := json.RawMessage(`{"account_id":"user-fixture"}`)
	proposal, err := store.ProposeXiaohongshu(ctx, scope, binding, "post_comment", review, payload)
	if err != nil {
		t.Fatal(err)
	}
	same, err := store.ProposeXiaohongshu(ctx, scope, binding, "post_comment", review, payload)
	if err != nil || same.ID != proposal.ID {
		t.Fatalf("proposal replay not identical: %v %v", same, err)
	}
	ids := []string{binding}
	yes := true
	res, err := store.HumanTaskTool(ctx, scope, "request", "", &manager.HumanQuestion{
		CandidateID: rules.Recipients[0].ID, RulesVersion: rules.Version, Goal: "请批准测试评论", Background: "已经生成待人工复核的测试评论",
		KnownFacts: []manager.HumanFact{}, DecisionRequired: &yes, ProposedAction: "用指定账号发表测试评论",
		ImpactScope: "测试评论及其指定账号", IfNotConfirmed: "保持提案，不发表评论",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := res.(manager.HumanRequest)
	reviewExec(t, db, `UPDATE manager_human_requests SET state='pending',fenced_at=now() WHERE id=$1`, request.ID)
	reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, turn)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, task.ID)
	if _, err = store.AnswerHumanRequest(ctx, workspace, owner, request.ID, manager.HumanAnswer{Version: 1, Decision: "approve"}); err != nil {
		t.Fatal(err)
	}
	var resume string
	if err = db.QueryRow(`SELECT resume_input_id FROM manager_human_requests WHERE id=$1`, request.ID).Scan(&resume); err != nil {
		t.Fatal(err)
	}
	after := manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,2,$5,1,'running')`, after, workspace, task.ID, resume, identity.AssignmentID)
	reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, resume, after)
	reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1`, task.ID, after)
	scope.InputID = resume
	if _, _, err := store.ClaimXiaohongshu(ctx, scope, proposal.ID, "post_comment", []string{manager.NewID()}); err == nil {
		t.Fatal("unavailable account claimed")
	}
	if _, _, err := store.ClaimXiaohongshu(ctx, scope, proposal.ID, "publish_note", ids); err == nil {
		t.Fatal("same proposal accepted for different action")
	}
	v, claimed, err := store.ClaimXiaohongshu(ctx, scope, proposal.ID, "post_comment", ids)
	if err != nil || !claimed || v.Status != "sending" || v.BindingID != binding {
		t.Fatalf("approved claim: %v %t %v", v, claimed, err)
	}
	if err := store.FinishXiaohongshu(ctx, proposal.ID, false); err != nil {
		t.Fatal(err)
	}
	v, claimed, err = store.ClaimXiaohongshu(ctx, scope, proposal.ID, "post_comment", ids)
	if err != nil || claimed || v.Status != "unknown" {
		t.Fatalf("unknown outcome was reclaimable: %v %t %v", v, claimed, err)
	}
}

type xhsCatalogFixture struct {
	store                            *managerrepo.Store
	service                          *manager.Service
	scope                            manager.HumanRuntimeScope
	workspace, agent, actor, binding string
}

func checkXiaohongshuMCPAuth(t *testing.T, f *xhsCatalogFixture) {
	t.Helper()
	ctx := t.Context()
	packages := &service.PackageService{Store: NewPackageStore(f.store.DB)}
	p, err := packages.Create(ctx, f.workspace, f.actor, f.agent, service.PackageCreate{Name: "XHS entitlement"})
	if err != nil {
		t.Fatal(err)
	}
	reviewExec(t, f.store.DB, `INSERT INTO platform_xiaohongshu_package_bindings(workspace_id,agent_id,package_id,binding_id) VALUES($1,$2,$3,$4)`, f.workspace, f.agent, p.ID, f.binding)
	p, err = packages.Get(ctx, f.workspace, f.actor, f.agent, p.ID)
	if err != nil || len(p.XiaohongshuBindingIDs) != 1 {
		t.Fatalf("loading account refs: %v %v", p, err)
	}
	raw, err := json.Marshal(service.ExecutionCapabilities{ID: manager.NewID(), Packages: []service.CapabilityPackage{p}})
	if err != nil {
		t.Fatal(err)
	}
	identity := f.scope.Identity
	reviewExec(t, f.store.DB, `UPDATE manager_sessions SET configuration=configuration||jsonb_build_object('capabilities',$2::jsonb) WHERE id=$1`, identity.SessionID, raw)
	secret := strings.Repeat("s", 32)
	mux := http.NewServeMux()
	(&managercontroller.Server{Service: f.service, Engines: f.store, EngineToken: secret,
		Runtime: &service.RuntimeService{Packages: packages}, XiaohongshuAccounts: &XiaohongshuBindingStore{DB: f.store.DB},
		ResolveModelKey: func(context.Context, string, string, manager.Configuration) (string, error) {
			return "test-fixture", nil
		},
	}).Routes(mux)
	q := url.Values{"engine_id": {identity.EngineID}, "assignment_id": {identity.AssignmentID}, "input_id": {f.scope.InputID}, "generation": {"1"}}
	harness := func() string {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/internal/v1/sessions/"+identity.SessionID+"/harness-config?"+q.Encode(), nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var cfg manager.HarnessConfig
		if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil || rec.Code != 200 {
			t.Fatalf("harness returned %d: %s", rec.Code, rec.Body.String())
		}
		return cfg.XiaohongshuToken
	}
	token := harness()
	if token == "" {
		t.Fatal("authorized task did not receive MCP token")
	}
	call := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/mcp/platform-plugins/xiaohongshu", strings.NewReader(`{"jsonrpc":"2.0","id":"test","method":"tools/call","params":{"name":"xhs_list_accounts","arguments":{}}}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		return out
	}
	out := call(token)
	if out.Code != 200 || !strings.Contains(out.Body.String(), "user-fixture") || strings.Contains(out.Body.String(), f.binding) {
		t.Fatalf("MCP account response %d %s", out.Code, out.Body.String())
	}
	if out := call(secret); out.Code != 401 {
		t.Fatalf("unscoped credential accepted: %d", out.Code)
	}
	enabled := false
	if _, err := packages.Update(ctx, f.workspace, f.actor, f.agent, p.ID, service.PackagePatch{Version: p.Version, Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	if out := call(token); out.Code != 403 {
		t.Fatalf("revoked grant accepted: %d %s", out.Code, out.Body.String())
	}
	if harness() != "" {
		t.Fatal("disabled package was injected")
	}
}
