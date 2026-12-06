package repository

import (
	"context"
	"errors"
	"testing"

	proxy "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy"
	mprepo "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/repository"
	mpservice "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

type localCodexFixture struct{}

func (localCodexFixture) Verify(_ context.Context, id string) error {
	if id != "gpt-test-sol" {
		return errors.New("model not offered")
	}
	return nil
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
	official := mpservice.Models{Store: mprepo.Store{DB: db}, Secrets: mpservice.Secrets{Root: models.Secret}, LocalCodex: localCodexFixture{}}
	prices := proxy.Price{Input: proxy.Amount(2500000), Output: proxy.Amount(5000000)}
	active := true
	p := proxy.ModelPatch{Name: &c.Name, Protocol: &c.Protocol, UpstreamID: &c.ModelID, Enabled: &active, Prices: &prices}
	if _, err = official.Save(ctx, actor, "", p); err == nil {
		t.Fatal("platform save accepted missing probe receipt")
	}
	result, err := official.Test(ctx, actor, "", p)
	if err != nil || result["connected"] != true || result["usage_available"] != false {
		t.Fatalf("platform probe: %+v, %v", result, err)
	}
	p.Receipt, _ = result["receipt"].(string)
	record, err := official.Save(ctx, actor, "", p)
	if err != nil || p.Receipt == "" || record.Prices.Input != prices.Input || record.Prices.Output != prices.Output || record.HasKey || !record.Validated {
		t.Fatalf("platform save: %+v, %v", record, err)
	}
	secrets := mpservice.Secrets{Root: models.Secret}
	agents.Store = &AgentStore{DB: db, EnsureKey: secrets.EnsureKey}
	selection, err := models.Selection(ctx, workspace, actor, 1, 20)
	if err != nil || selection.Total != 2 {
		t.Fatalf("lab model selection: %+v, %v", selection, err)
	}
	in := service.AgentCreate{Name: "Codex platform", PlatformModelID: record.ID}
	employee, err := agents.Create(ctx, workspace, actor, in)
	if err != nil || employee.Harness != "codex" || !employee.ModelAvailable || employee.Payer != nil || employee.PlatformModelID != record.ID {
		t.Fatalf("platform lab employee: %+v, %v", employee, err)
	}
	var keyed bool
	if err = db.QueryRow(`SELECT EXISTS(SELECT FROM platform_agent_model_keys WHERE agent_id=$1)`, employee.ID).Scan(&keyed); err != nil || keyed {
		t.Fatalf("lab employee obtained a proxy key: %v, %v", keyed, err)
	}
	in = service.AgentCreate{Name: "Codex workspace", ModelProfileID: saved.ID}
	other, err := agents.Create(ctx, workspace, actor, in)
	if err != nil || other.Harness != "codex" || !other.ModelAvailable || other.Payer != nil {
		t.Fatalf("workspace lab employee: %+v, %v", other, err)
	}
	if !employee.ModelLocked || !other.ModelLocked {
		t.Fatal("native login model must be locked")
	}
	if _, err = agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{PlatformModelID: &record.ID, Version: other.Version}); err == nil {
		t.Fatal("local model changed to another local profile")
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

	pi := saveTestModel(t, models, workspace, actor)
	cc := configForTest()
	cc.Protocol, cc.Harness, cc.Name = "openai_responses", "codex", "CX Responses"
	receipt, err = models.Test(ctx, workspace, actor, service.ModelTestRequest{ModelConfig: cc})
	if err != nil {
		t.Fatal(err)
	}
	response, err := models.Save(ctx, workspace, actor, "", service.ModelSaveRequest{ModelConfig: cc, TestReceipt: receipt.Receipt})
	if err != nil || response.Harness != "codex" {
		t.Fatalf("Responses model: %+v %v", response, err)
	}
	if _, err = agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{ModelProfileID: &response.ID, Version: other.Version}); err == nil {
		t.Fatal("local-to-API change succeeded")
	}
	api, err := agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "CX API", ModelProfileID: response.ID})
	if err != nil || api.ModelLocked {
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
		t.Fatal("API CX switched to Pi model")
	}
	legacy, err := agents.Create(ctx, workspace, actor, service.AgentCreate{Name: "Pi employee", ModelProfileID: pi.ID})
	if err != nil || legacy.Harness != "pi" {
		t.Fatalf("new Pi employee: %+v %v", legacy, err)
	}
	if _, err = agents.Update(ctx, workspace, actor, legacy.ID, service.AgentPatch{ModelProfileID: &response.ID, Version: legacy.Version}); err == nil {
		t.Fatal("Pi switched to a CX Responses model")
	}
	if _, err = db.Exec(`UPDATE platform_agents SET harness='codex' WHERE id=$1`, legacy.ID); err == nil {
		t.Fatal("direct employee harness mutation succeeded")
	}
}

func TestPostgresEmployeeHarnessBackfill(t *testing.T) {
	const cutoff = "000132_local_codex_models.sql"
	ctx := context.Background()
	db, _, workspace, actor := modelFixtureThrough(t, cutoff)
	for _, row := range []struct{ protocol, base, harness string }{
		{"openai_responses", "https://models.example.test/v1", "pi"},
		{"codex_local", "", "codex"},
	} {
		model, agent := service.NewID(), service.NewID()
		if _, err := db.ExecContext(ctx, `INSERT INTO platform_model_profiles(id,workspace_id,name,protocol,base_url,model_id,version,has_key,validated,credential,credential_revision,vision_status,tested_at)
  VALUES($1,$2,$3,$3,$4,'synthetic',1,false,true,''::bytea,1,'unknown',now())`, model, workspace, row.protocol, row.base); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO platform_agents(id,workspace_id,name,model_profile_id,version,config_version,admission_epoch,creator_account_id) VALUES($1,$2,$3,$4,1,1,1,$5)`, agent, workspace, row.protocol, model, actor); err != nil {
			t.Fatal(err)
		}
	}
	applyTestMigrations(t, ctx, db, cutoff, "000133_employee_harness.sql")
	for _, row := range []struct{ protocol, harness string }{{"openai_responses", "pi"}, {"codex_local", "codex"}} {
		var model, agent string
		err := db.QueryRowContext(ctx, `SELECT m.harness,a.harness FROM platform_agents a JOIN platform_model_profiles m ON m.id=a.model_profile_id WHERE a.workspace_id=$1 AND m.protocol=$2`, workspace, row.protocol).Scan(&model, &agent)
		if err != nil || model != row.harness || agent != row.harness {
			t.Fatalf("%s backfill: model=%s agent=%s err=%v", row.protocol, model, agent, err)
		}
	}
}
