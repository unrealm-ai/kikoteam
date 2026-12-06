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
	t.Setenv("KIKO_CODEX_ENGINE_LAB", "0")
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
	in := service.AgentCreate{Name: "Blocked", ModelProfileID: saved.ID}
	agents := service.AgentService{Store: &AgentStore{DB: db}}
	if _, err = agents.Create(ctx, workspace, actor, in); err == nil {
		t.Fatal("workspace model admitted to Pi employee")
	}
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
	in.ModelProfileID, in.PlatformModelID = "", record.ID
	if _, err = agents.Create(ctx, workspace, actor, in); err == nil {
		t.Fatal("platform model admitted to Pi employee")
	}
	selection, err := models.Selection(ctx, workspace, actor, 1, 20)
	if err != nil || selection.Total != 0 {
		t.Fatalf("employee list lists configuration-only providers: %+v, %v", selection, err)
	}

	t.Setenv("KIKO_CODEX_ENGINE_LAB", "1")
	secrets := mpservice.Secrets{Root: models.Secret}
	agents.Store = &AgentStore{DB: db, EnsureKey: secrets.EnsureKey}
	selection, err = models.Selection(ctx, workspace, actor, 1, 20)
	if err != nil || selection.Total != 2 {
		t.Fatalf("lab model selection: %+v, %v", selection, err)
	}
	in.Name = "Codex platform"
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
	patched, err := agents.Update(ctx, workspace, actor, other.ID, service.AgentPatch{PlatformModelID: &record.ID, Version: other.Version})
	if err != nil || patched.PlatformModelID != record.ID || patched.Payer != nil || !patched.ModelAvailable {
		t.Fatalf("updated platform lab employee: %+v, %v", patched, err)
	}
}
