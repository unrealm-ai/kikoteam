package repository

import (
	"context"
	"errors"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"testing"

	proxy "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy"
	mprepo "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/repository"
	mpservice "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type localCodexFixture struct{}

func (localCodexFixture) Verify(_ context.Context, id string) (*service.CodexReasoning, error) {
	if id != "gpt-test-sol" {
		return nil, errors.New("model not offered")
	}
	return &service.CodexReasoning{Options: []string{"low", "medium", "high", "ultra"}, Default: "medium"}, nil
}

func TestPostgresLocalCodexModelsRequireProofAndDoNotExecuteViaPi(t *testing.T) {
	db, models, workspace, actor := modelFixture(t)
	ctx := context.Background()
	models.LocalCodex = localCodexFixture{}
	c := service.ModelConfig{Protocol: service.LocalCodexProtocol, Name: "Local Codex", ModelID: "gpt-test-sol"}
	if _, err := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: c}); err == nil {
		t.Fatal("workspace save accepted missing probe receipt")
	}
	receipt, err := models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: c})
	if err != nil || receipt.Text.Status != "passed" || receipt.Image.Status != "unsupported" || receipt.Receipt == "" {
		t.Fatalf("workspace probe: %+v, %v", receipt, err)
	}
	changed := c
	changed.ModelID = "changed"
	if _, err = models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: changed, TestReceipt: receipt.Receipt}); err == nil {
		t.Fatal("workspace receipt moved between model IDs")
	}
	saved, err := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: c, TestReceipt: receipt.Receipt})
	if err != nil || !saved.Enabled || !saved.Validated || saved.HasKey || saved.BaseURL != "" {
		t.Fatalf("workspace save: %+v, %v", saved, err)
	}
	if _, err = models.Change(ctx, workspace, actor, saved.ID, "set-default", saved.Version, false); err == nil {
		t.Fatal("workspace allowed local Codex as default before Engine support")
	}
	agents := service.AgentService{Store: &AgentStore{DB: db}}
	if _, err = db.Exec(`UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1`, actor); err != nil {
		t.Fatal(err)
	}
	official := mpservice.Models{Store: mprepo.Store{DB: db}, Secrets: mpservice.Secrets{Root: models.Secret}}
	p := proxy.ModelPatch{Name: &c.Name, Protocol: &c.Protocol, UpstreamID: &c.ModelID, Receipt: receipt.Receipt}
	for _, run := range []func() error{
		func() error { _, e := official.Test(ctx, actor, "", p); return e },
		func() error { _, e := official.Save(ctx, actor, "", p); return e },
	} {
		var fail *service.Error
		if e := run(); !errors.As(e, &fail) || fail.Code != "local_codex_workspace_only" {
			t.Fatalf("platform did not reject local login: %v", e)
		}
	}
	secrets := mpservice.Secrets{Root: models.Secret}
	agents.Store = &AgentStore{DB: db, EnsureKey: secrets.EnsureKey}
	selection, err := models.Selection(ctx, workspace, actor, 1, 20)
	if err != nil || selection.Total != 1 {
		t.Fatalf("model selection: %+v, %v", selection, err)
	}
	in := service.AgentCreate{Name: "Codex workspace", ModelProfileID: saved.ID}
	other, err := agents.Create(ctx, workspace, actor, in)
	if err != nil || other.Harness != "codex" || !other.ModelAvailable || other.Payer != nil || !other.ModelLocked {
		t.Fatalf("workspace Codex employee: %+v, %v", other, err)
	}
	ws := &service.WorkspaceService{Store: NewWorkspaceStore(db)}
	w2, err := ws.Create(ctx, actor, "Second workspace", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := models.Save(ctx, w2.ID, actor, "", service.ModelSaveRequest{ModelConfig: c, TestReceipt: receipt.Receipt}); err == nil {
		t.Fatal("workspace test receipt was reusable across workspaces")
	}
	if _, err := agents.Create(ctx, w2.ID, actor, in); err == nil {
		t.Fatal("employee used the other workspace's model profile")
	}
	if _, err := models.RuntimeModelKey(ctx, w2.ID, actor, saved.ID, c.Protocol, "", c.ModelID); err == nil {
		t.Fatal("runtime resolved the other workspace's model profile")
	}
	r, err := models.Test(ctx, w2.ID, actor, service.ModelTestRequest{ModelConfig: c})
	if err != nil {
		t.Fatal(err)
	}
	local2, err := models.Save(ctx, w2.ID, actor, "", service.ModelSaveRequest{ModelConfig: c, TestReceipt: r.Receipt})
	if err != nil || local2.ID == saved.ID {
		t.Fatalf("second workspace reuse: %+v, %v", local2, err)
	}
	e2, err := agents.Create(ctx, w2.ID, actor, service.AgentCreate{Name: "Other Codex", ModelProfileID: local2.ID})
	if err != nil || !e2.ModelAvailable || !e2.ModelLocked || e2.Payer != nil {
		t.Fatalf("second employee: %+v, %v", e2, err)
	}
	if saved.CodexReasoning == nil || saved.CodexReasoning.Default != "medium" || other.CodexReasoning == nil {
		t.Fatalf("catalog was not persisted or returned: %+v %+v", saved, other)
	}
	effort := "ultra"
	other, err = agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{Version: other.Version, ReasoningEffort: &effort})
	if err != nil || other.ReasoningEffort != "ultra" || other.ModelProfileID != saved.ID {
		t.Fatalf("employee effort was not saved independently: %+v %v", other, err)
	}
	sibling, err := agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "Shared profile", ModelProfileID: saved.ID})
	if err != nil || sibling.ReasoningEffort != "" {
		t.Fatalf("employee preference leaked to another employee: %+v %v", sibling, err)
	}
	invalid := "unlisted"
	if _, err = agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{Version: other.Version, ReasoningEffort: &invalid}); err == nil {
		t.Fatal("unlisted effort accepted")
	}
	reset := ""
	other, err = agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{Version: other.Version, ReasoningEffort: &reset})
	if err != nil || other.ReasoningEffort != "" {
		t.Fatalf("reset: %+v %v", other, err)
	}
	c.Name = "Renamed local"
	rename, err := models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: c, ProfileID: saved.ID, Version: saved.Version})
	if err != nil || rename.Receipt == "" {
		t.Fatalf("rename local model: %+v %v", rename, err)
	}
	c.ModelID = "different"
	if _, err = models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: c, ProfileID: saved.ID, Version: saved.Version}); err == nil {
		t.Fatal("local model ID edited")
	}

	// A different configuration using the same Mac login is still a
	// different bound profile and cannot replace a local-login employee's model.
	alternate := service.ModelConfig{Protocol: service.LocalCodexProtocol, Name: "Another local profile", ModelID: "gpt-test-sol"}
	alternateReceipt, err := models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: alternate})
	if err != nil {
		t.Fatal(err)
	}
	alternateProfile, err := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: alternate, TestReceipt: alternateReceipt.Receipt})
	if err != nil || alternateProfile.ID == saved.ID {
		t.Fatalf("alternate workspace profile: %+v %v", alternateProfile, err)
	}
	_, err = agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{ModelProfileID: &alternateProfile.ID, Version: other.Version})
	var locked *service.Error
	if !errors.As(err, &locked) || locked.Code != "agent_model_locked" {
		t.Fatalf("local employee model lock was not enforced for another local profile: %v", err)
	}

	pi := saveTestModel(t, models, workspace, actor)
	cc := configForTest()
	cc.Protocol, cc.Name = "openai_responses", "Shared Responses"
	receipt, err = models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: cc})
	if err != nil {
		t.Fatal(err)
	}
	response, err := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: cc, TestReceipt: receipt.Receipt})
	if err != nil {
		t.Fatalf("Responses model: %+v %v", response, err)
	}
	if _, err = agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{ModelProfileID: &response.ID, Version: other.Version}); err == nil {
		t.Fatal("local-to-API change succeeded")
	}
	api, err := agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "CX API", ModelProfileID: response.ID, Harness: "codex"})
	if err != nil || api.ModelLocked || api.Harness != "codex" {
		t.Fatalf("API employee: %+v %v", api, err)
	}
	if _, err = agents.Update(ctx, workspace, actor, api.ID, service.AgentPatch{ModelProfileID: &saved.ID, Version: api.Version}); err == nil {
		t.Fatal("API-to-local change succeeded")
	}
	cc.ModelID = "second-responses"
	r2, err := models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: cc})
	if err != nil {
		t.Fatal(err)
	}
	r2saved, err := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: cc, TestReceipt: r2.Receipt})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := agents.Update(ctx, workspace, actor, api.ID, service.AgentPatch{ModelProfileID: &r2saved.ID, Version: api.Version})
	if err != nil || updated.Harness != "codex" || updated.ModelProfileID != r2saved.ID {
		t.Fatalf("Responses model switch: %+v %v", updated, err)
	}
	if _, err = agents.Update(ctx, workspace, actor, api.ID, service.AgentPatch{ModelProfileID: &pi.ID, Version: updated.Version}); err == nil {
		t.Fatal("API CX switched to an incompatible Chat Completions model")
	}
	legacy, err := agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "Pi employee", ModelProfileID: pi.ID})
	if err != nil || legacy.Harness != "pi" {
		t.Fatalf("new Pi employee: %+v %v", legacy, err)
	}
	sharedPi, err := agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "Pi on shared Responses", ModelProfileID: response.ID})
	if err != nil || sharedPi.Harness != "pi" || sharedPi.ModelProfileID != api.ModelProfileID {
		t.Fatalf("the same Responses configuration must support independent Pi and CX employees: %+v %v", sharedPi, err)
	}
	legacy, err = agents.Update(ctx, workspace, actor, legacy.ID, service.AgentPatch{ModelProfileID: &response.ID, Version: legacy.Version})
	if err != nil || legacy.Harness != "pi" {
		t.Fatalf("Pi couldn't switch to a compatible shared Responses profile: %+v %v", legacy, err)
	}
	if _, err = agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "Incompatible CX", ModelProfileID: pi.ID, Harness: "codex"}); err == nil {
		t.Fatal("CX was allowed on Chat Completions")
	}
	if _, err = agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "Incompatible Pi", ModelProfileID: saved.ID, Harness: "pi"}); err == nil {
		t.Fatal("Pi was allowed on local Codex")
	}
	incompatible := cc
	incompatible.Protocol = "chat_completions"
	proof, err := models.Test(ctx, workspace, actor, service.ModelTestRequest{
		ModelConfig: incompatible, ProfileID: r2saved.ID, Version: r2saved.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = models.Save(ctx, workspace, actor, r2saved.ID, service.ModelSaveRequest{
		ModelConfig: incompatible, Version: r2saved.Version, TestReceipt: proof.Receipt,
	})
	var mismatch *service.Error
	if !errors.As(err, &mismatch) || mismatch.Code != "agent_harness_model_mismatch" {
		t.Fatalf("API protocol change would leave an existing CX employee unable to run: %v", err)
	}
	if _, err = agents.Update(ctx, workspace, actor, legacy.ID, service.AgentPatch{Version: legacy.Version, ReasoningEffort: &effort}); err == nil {
		t.Fatal("Pi accepted Codex effort")
	}
	if _, err = db.Exec(`UPDATE platform_agents SET harness='codex' WHERE id=$1`, legacy.ID); err == nil {
		t.Fatal("direct employee harness mutation succeeded")
	}
}

func TestPostgresEmployeeHarnessBackfill(t *testing.T) {
	// Rows written against main before any of the Codex migrations existed.
	const cutoff = "000148_process_completion_receipt_queue.sql"
	const oldEndpoint = "https://models.example.test/v1"
	ctx := t.Context()
	db, _, workspace, actor := modelFixtureThrough(t, cutoff)
	type binding struct {
		protocol, profile, official, workspaceAgent, platformAgent string
	}
	var before []binding
	for _, protocol := range []string{"chat_completions", "openai_responses", "anthropic_messages"} {
		b := binding{protocol, service.NewID(), service.NewID(), service.NewID(), service.NewID()}
		before = append(before, b)
		preferred := protocol == "chat_completions"
		reviewExec(t, db, `INSERT INTO platform_model_profiles(id,workspace_id,name,protocol,base_url,model_id,version,has_key,validated,enabled,is_default,credential,credential_revision,vision_status,tested_at)
 VALUES($1,$2,$3,$3,$4,'legacy-model',7,false,true,true,$5,''::bytea,1,'unknown',now())`, b.profile, workspace, protocol, oldEndpoint, preferred)
		reviewExec(t, db, `INSERT INTO platform_proxy_models(id,name,protocol,base_url,upstream_model_id,input_price_units,output_price_units,enabled,is_default,validated,version,updated_by)
 VALUES($1,$2,$2,$3,'legacy-platform-model',2,3,true,$4,true,9,$5)`, b.official, protocol, oldEndpoint, preferred, actor)
		reviewExec(t, db, `INSERT INTO platform_agents(id,workspace_id,name,model_profile_id,version,config_version,admission_epoch,creator_account_id)
 VALUES($1,$2,$3,$4,4,3,2,$5)`, b.workspaceAgent, workspace, "legacy workspace "+protocol, b.profile, actor)
		reviewExec(t, db, `INSERT INTO platform_agents(id,workspace_id,name,platform_model_id,version,config_version,admission_epoch,creator_account_id)
 VALUES($1,$2,$3,$4,4,3,2,$5)`, b.platformAgent, workspace, "legacy platform "+protocol, b.official, actor)
	}
	const previewCutoff = "000151_codex_reasoning_effort.sql"
	applyTestMigrations(t, ctx, db, cutoff, previewCutoff)
	previewModel, previewAgent := service.NewID(), service.NewID()
	reviewExec(t, db, `INSERT INTO platform_model_profiles(id,workspace_id,name,protocol,harness,base_url,model_id,version,validated,enabled,has_key,credential,credential_revision,vision_status,tested_at)
 VALUES($1,$2,'Preview Responses','openai_responses','codex',$3,'legacy-preview',1,true,true,false,''::bytea,1,'unknown',now())`, previewModel, workspace, oldEndpoint)
	reviewExec(t, db, `INSERT INTO platform_agents(id,workspace_id,name,model_profile_id,version,config_version,admission_epoch,creator_account_id,harness)
 VALUES($1,$2,'Preview CX employee',$3,1,1,1,$4,'codex')`, previewAgent, workspace, previewModel, actor)
	applyTestMigrations(t, ctx, db, previewCutoff, "000152_employee_owned_harness.sql")
	var preserved bool
	if err := db.QueryRowContext(ctx, `SELECT harness='codex' AND model_profile_id=$2 FROM platform_agents WHERE id=$1`, previewAgent, previewModel).Scan(&preserved); err != nil || !preserved {
		t.Fatalf("removing the model's harness reset a preview CX employee: %v", err)
	}
	for _, b := range before {
		var workspaceOK, platformOK bool
		preferred := b.protocol == "chat_completions"
		if err := db.QueryRowContext(ctx, `SELECT a.harness='pi' AND a.reasoning_effort='' AND a.version=4 AND a.config_version=3 AND a.admission_epoch=2
 AND m.protocol=$1 AND m.model_id='legacy-model' AND m.base_url=$4 AND m.version=7 AND m.enabled AND m.validated AND m.is_default=$5
 FROM platform_agents a JOIN platform_model_profiles m ON m.id=a.model_profile_id WHERE a.id=$2 AND m.id=$3`,
			b.protocol, b.workspaceAgent, b.profile, oldEndpoint, preferred).Scan(&workspaceOK); err != nil || !workspaceOK {
			t.Fatalf("legacy workspace %s changed on upgrade: %v", b.protocol, err)
		}
		if err := db.QueryRowContext(ctx, `SELECT a.harness='pi' AND a.reasoning_effort='' AND a.version=4 AND a.config_version=3 AND a.admission_epoch=2
 AND m.protocol=$1 AND m.upstream_model_id='legacy-platform-model' AND m.base_url=$4 AND m.version=9 AND m.enabled AND m.validated AND m.is_default=$5
 AND m.input_price_units=2 AND m.output_price_units=3
 FROM platform_agents a JOIN platform_proxy_models m ON m.id=a.platform_model_id WHERE a.id=$2 AND m.id=$3`,
			b.protocol, b.platformAgent, b.official, oldEndpoint, preferred).Scan(&platformOK); err != nil || !platformOK {
			t.Fatalf("legacy platform %s changed on upgrade: %v", b.protocol, err)
		}
	}
}

func TestPostgresLocalCodexEffortResolvedPerTurn(t *testing.T) {
	ctx := t.Context()
	db, models, w, actor := modelFixture(t)
	models.LocalCodex = localCodexFixture{}
	c := service.ModelConfig{Protocol: service.LocalCodexProtocol, Name: "Local runtime", ModelID: "gpt-test-sol"}
	receipt, err := models.Test(ctx, w, actor, service.ModelTestRequest{ModelConfig: c})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := models.Save(ctx, w, actor, "", service.ModelSaveRequest{ModelConfig: c, TestReceipt: receipt.Receipt, CodexDefaultEffort: "unlisted"}); err == nil {
		t.Fatal("unlisted model default accepted")
	}
	model, err := models.Save(ctx, w, actor, "", service.ModelSaveRequest{ModelConfig: c, TestReceipt: receipt.Receipt, CodexDefaultEffort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if model.CodexReasoning == nil || model.CodexReasoning.Default != "medium" || model.CodexReasoning.ConfiguredDefault != "high" {
		t.Fatalf("model defaults: %+v", model.CodexReasoning)
	}
	if _, err := models.Save(ctx, w, actor, "", service.ModelSaveRequest{ModelConfig: c, TestReceipt: receipt.Receipt, CodexDefaultEffort: "low"}); err == nil {
		t.Fatal("different default treated as replay")
	}
	agents := service.AgentService{Store: NewAgentStore(db)}
	employee, err := agents.Create(ctx, w, actor, service.AgentCreate{Name: "Runtime", ModelProfileID: model.ID})
	if err != nil {
		t.Fatal(err)
	}
	store := &managerrepo.Store{DB: db}
	m := &manager.Service{Store: store}
	conversation, err := m.CreateConversation(ctx, w, actor, manager.CreateConversation{AgentID: employee.ID})
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := m.CreateSession(ctx, w, actor, "", manager.CreateSession{ConversationID: conversation.ID, Mode: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	engine := manager.NewID()
	if err := store.RegisterEngine(ctx, manager.Engine{ID: engine, HostID: "reasoning-test", Endpoint: "http://127.0.0.1:1", Capacity: 4}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ effort, want string }{{"", "high"}, {"ultra", "ultra"}, {"", "high"}} {
		employee, err = agents.Update(ctx, w, actor, employee.ID, service.AgentPatch{Version: employee.Version, ReasoningEffort: &tt.effort})
		if err != nil {
			t.Fatal(err)
		}
		input, _, err := m.SubmitInput(ctx, w, actor, session.ID, manager.NewID(), "Synthetic turn")
		if err != nil {
			t.Fatal(err)
		}
		if err = store.Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
		var assignment string
		var generation int64
		if err = db.QueryRow(`SELECT assignment_id,generation FROM manager_sessions WHERE id=$1`, session.ID).Scan(&assignment, &generation); err != nil {
			t.Fatal(err)
		}
		turn := reviewStartTurn(t, db, w, session.ID, input.ID, assignment, generation)
		run, _, err := store.HarnessConfig(ctx, engine, session.ID, assignment, generation, input.ID)
		if err != nil || run.ReasoningEffort != tt.want || run.Configuration.ModelProfileID != model.ID {
			t.Fatalf("effort=%q want=%q model=%q err=%v", run.ReasoningEffort, tt.want, run.Configuration.ModelProfileID, err)
		}
		reviewFinishTurn(t, db, session.ID, input.ID, turn)
	}
}

type catalogFixture struct {
	list, validate, infer int
}

func (f *catalogFixture) Models(context.Context) ([]service.LocalCodexModel, error) {
	f.list++
	return []service.LocalCodexModel{{ID: "gpt-test-sol", IsDefault: true}}, nil
}
func (f *catalogFixture) VerifyCatalog(ctx context.Context, id string) (*service.CodexReasoning, error) {
	f.validate++
	return (localCodexFixture{}).Verify(ctx, id)
}
func (f *catalogFixture) Verify(context.Context, string) (*service.CodexReasoning, error) {
	f.infer++
	return nil, errors.New("model creation must not use inference")
}

func TestExistingWorkspaceLocalCodexCatalogSaveWithoutInference(t *testing.T) {
	db, models, workspace, actor := modelFixture(t)
	ctx := t.Context()
	catalog := &catalogFixture{}
	models.LocalCodex = catalog
	list, err := models.DiscoverLocalCodex(ctx, workspace, actor)
	if err != nil || len(list) != 1 || !list[0].IsDefault {
		t.Fatalf("catalog: %v, %v", list, err)
	}
	req := service.DiscoveredLocalCodexModel{ModelID: list[0].ID, CodexDefaultEffort: "high"}
	saved, err := models.SaveDiscoveredLocalCodex(ctx, workspace, actor, req)
	if err != nil || saved.Name != list[0].ID || saved.Protocol != service.LocalCodexProtocol ||
		saved.IsDefault || saved.HasKey || saved.CodexReasoning == nil || saved.CodexReasoning.ConfiguredDefault != "high" {
		t.Fatalf("catalog save: %+v, %v", saved, err)
	}
	req.ModelID = "missing"
	if _, err := models.SaveDiscoveredLocalCodex(ctx, workspace, actor, req); err == nil {
		t.Fatal("stale model ID saved")
	}
	if catalog.list != 1 || catalog.validate != 2 || catalog.infer != 0 {
		t.Fatalf("unexpected probe activity: %+v", catalog)
	}
	other := service.NewID()
	insertWorkspaceAccount(t, db, other, "catalog-member@example.test")
	reviewExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,status,role) VALUES($1,$2,'active','member')`, workspace, other)
	if _, err := models.DiscoverLocalCodex(ctx, workspace, other); err == nil {
		t.Fatal("member could discover the catalog")
	}
	if _, err := models.SaveDiscoveredLocalCodex(ctx, workspace, other, req); err == nil {
		t.Fatal("member could create a model")
	}
	reviewExec(t, db, `UPDATE platform_developer_mode_settings SET enabled=false WHERE singleton`)
	list, err = models.DiscoverLocalCodex(ctx, workspace, actor)
	if err != nil || len(list) != 0 || catalog.list != 1 {
		t.Fatalf("disabled developer mode reached Codex: %v, %v", list, err)
	}
	if _, err := models.SaveDiscoveredLocalCodex(ctx, workspace, actor, req); err == nil || catalog.validate != 2 {
		t.Fatal("disabled developer mode reached catalog validation")
	}
}
