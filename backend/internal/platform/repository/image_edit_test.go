package repository

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/imagegen"
	proxyrepo "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/repository"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestExistingImageConfigUpgradesWithEditingOff(t *testing.T) {
	const before = "000120_email_code_send_cooldown.sql"
	db := workspaceTestDBThrough(t, before)
	ctx := t.Context()
	actor := service.NewID()
	insertWorkspaceAccount(t, db, actor, "operator@example.test")
	reviewExec(t, db, "UPDATE platform_accounts SET is_platform_admin=true WHERE id=$1", actor)
	catalog, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	previous, err := service.BuiltinCatalog()
	if err != nil {
		t.Fatal(err)
	}
	previous.Revision--
	for i, p := range previous.Plugins {
		if p.Key == imagegen.Key {
			previous.Plugins[i].Tools = p.Tools[:1]
			previous.Plugins[i].PublicTools = p.PublicTools[:1]
		}
	}
	assets := runtimeCapabilityServices(t, db).Skills.Assets
	if err = SyncCatalog(ctx, db, previous, assets); err != nil {
		t.Fatal(err)
	}
	plugin := service.CatalogID("plugin", imagegen.Key)
	reviewExec(t, db, `INSERT INTO platform_image_generation_config_versions(plugin_id,version,provider,base_url,upstream_model_id,credential_ciphertext,unit_price_units,supported_sizes,max_concurrent_generations,workspace_daily_image_limit,timeout_seconds,validated_at,created_by)
	VALUES($1,1,'openai_images','https://fixture.example/v1','existing',$2,7000000,'{"square":"1024x1024"}',8,100,120,now(),$3)`, plugin, []byte("fixture"), actor)
	reviewExec(t, db, "UPDATE platform_default_plugin_settings SET version=1,active_config_version=1,enabled=true WHERE plugin_id=$1", plugin)
	applyTestMigrations(t, ctx, db, before, "")
	if err = SyncCatalog(ctx, db, catalog, assets); err != nil {
		t.Fatal(err)
	}
	svc := imagegen.Service{Store: proxyrepo.Store{DB: db}}
	cfg, err := svc.Settings(ctx, actor)
	if err != nil || !cfg.Enabled || cfg.EditEnabled || cfg.EditValidatedAt != nil || cfg.Price != "7.000000" || cfg.Model != "existing" || cfg.ConfigVersion != 1 {
		t.Fatal("upgrading existing configuration", cfg.Model, cfg.Price, err)
	}
	if err = svc.Transaction(ctx, func(tx *sql.Tx) error {
		pins, e := defaultPluginPins(ctx, tx)
		if e != nil {
			return e
		}
		if len(pins) != 1 || len(pins[0].Tools) != 1 || pins[0].Tools[0].Name != "generate_image" {
			return errors.New("existing configuration acquired untested editing")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEditImageSourceGrantsAndPinnedReplay(t *testing.T) {
	t.Setenv("KIKO_TEST_IMAGE_EDIT_MODEL", "")
	ctx := t.Context()
	db, sessions, _, workspace, actor, agent, _ := managerFixture(t)
	store := sessions.Store.(*managerrepo.Store)
	store.RuntimeRoot = t.TempDir()
	sessions.ProjectRoot = store.RuntimeRoot
	store.SnapshotCapabilities = SnapshotCapabilities
	fixture := imageRuntimeFixture{edit: true}
	fixture.setup(t, db, runtimeCapabilityServices(t, db), store, http.NewServeMux(), &service.AuthService{Store: &AuthStore{DB: db}}, actor, "http://localhost")
	images := fixture.service
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	code := func(err error, want string) {
		t.Helper()
		var e *service.Error
		if !errors.As(err, &e) || e.Code != want {
			t.Fatalf("want %s, got %v", want, err)
		}
	}
	old, err := images.Settings(ctx, actor)
	must(err)
	protocol := "openai_images_b64_json"
	on := true
	p := imagegen.Patch{Version: &old.Version, Enabled: &on, EditEnabled: &on, BaseURL: &fixture.base, Provider: &protocol, Model: &fixture.model, APIKey: &fixture.key}
	test, err := images.Test(ctx, actor, p)
	must(err)
	p.Receipt = test.(map[string]any)["receipt"].(string)
	p.Operation = "edit"
	test, err = images.Test(ctx, actor, p)
	must(err)
	p.EditReceipt = test.(map[string]any)["receipt"].(string)
	cfg, err := images.Save(ctx, actor, p)
	must(err)
	agents := service.AgentService{Store: &AgentStore{DB: db, EnsureKey: images.Secrets.EnsureKey}}
	_, err = agents.BindPayer(ctx, workspace, actor, agent, 1)
	must(err)
	conv, err := sessions.ResolveWebConversation(ctx, workspace, actor, agent)
	must(err)
	raw := productPNG(t)
	ref, _, err := sessions.ReserveWebAttachment(ctx, workspace, actor, conv.ID, "product", "product.png", int64(len(raw)))
	must(err)
	task, _, err := sessions.CreateSession(ctx, workspace, actor, "direct-edit", manager.CreateSession{Mode: "task", ConversationID: conv.ID, AttachmentIDs: []string{ref.ID}, Input: &struct {
		Text string `json:"text"`
	}{recolorPrompt}})
	must(err)
	worker, _, input := activeImageWorker(t, store, workspace, task)
	harness, _, err := store.HarnessConfig(ctx, worker.EngineID, task.ID, worker.AssignmentID, worker.Generation, input)
	must(err)
	scope := imagegen.Scope{DelegationIdentity: worker, Input: input, Version: harness.Configuration.Capabilities.DefaultPlugins[0].VersionID}
	args := imagegen.EditArguments{Arguments: imagegen.Arguments{Prompt: recolorPrompt, Key: "green"}, Source: imagegen.Source{Kind: "attachment", ID: ref.ID}}
	_, err = images.Edit(ctx, scope, args)
	code(err, "attachment_pending")
	upload, err := sessions.BeginWebAttachment(ctx, workspace, actor, conv.ID, ref.ID)
	must(err)
	_, err = sessions.PublishWebAttachment(ctx, upload, ref.Name, int64(len(raw)), bytes.NewReader(raw))
	must(err)
	result, err := images.Edit(ctx, scope, args)
	must(err)
	if result.Operation != "edit" || result.Billing != "settled" {
		t.Fatal(result)
	}
	fixed, err := store.WorkAssets.GetWorkFile(ctx, workspace, fmt.Sprintf("%x", sha256.Sum256(raw)), int64(len(raw)))
	must(err)
	if !bytes.Equal(fixed, raw) {
		t.Fatal("archived source differs from admission")
	}
	actualPath := filepath.Join(store.RuntimeRoot, "workspaces", workspace, "projects", "conv-"+conv.ID, productPath)
	must(os.WriteFile(actualPath, []byte("replacement"), 0600))
	replay, err := images.Edit(ctx, scope, args)
	must(err)
	if replay.ID != result.ID {
		t.Fatal("replay did not reuse admitted version")
	}
	changed := args
	changed.Prompt = "different color"
	_, err = images.Edit(ctx, scope, changed)
	code(err, "idempotency_conflict")
	changed.Key = "new-version"
	_, err = images.Edit(ctx, scope, changed)
	code(err, "invalid_image_source")
	published, err := store.WorkTool(ctx, manager.WorkScope{Identity: worker, InputID: input}, "artifact_publish", manager.WorkArguments{Path: result.Path})
	must(err)
	args.Source = imagegen.Source{Kind: "artifact", ID: published.(manager.Artifact).ID}
	_, err = images.Edit(ctx, scope, args)
	code(err, "idempotency_conflict")
	args.Source.ID = manager.NewID()
	_, err = images.Edit(ctx, scope, args)
	code(err, "image_source_forbidden")
	off := false
	_, err = images.Save(ctx, actor, imagegen.Patch{Version: &cfg.Version, EditEnabled: &off})
	must(err)
	args.Source.ID = published.(manager.Artifact).ID
	args.Key = "disabled-edit"
	_, err = images.Edit(ctx, scope, args)
	code(err, "image_edit_disabled")
	reviewExec(t, db, "UPDATE manager_inputs SET attachments='[]' WHERE id=$1", input)
	args.Source = imagegen.Source{Kind: "attachment", ID: ref.ID}
	args.Key = "green"
	_, err = images.Edit(ctx, scope, args)
	code(err, "attachment_forbidden")
	if fixture.calls.Load() != 3 {
		t.Fatal("unexpected supplier dispatch", fixture.calls.Load())
	}
}
