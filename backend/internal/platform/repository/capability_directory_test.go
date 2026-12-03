package repository

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestCapabilityDirectoryPostgres(t *testing.T) {
	db, models, workspace, owner := modelFixture(t)
	ctx := t.Context()
	model := saveTestModel(t, models, workspace, owner)
	agent, err := (&service.AgentService{Store: NewAgentStore(db)}).Create(ctx, workspace, owner, service.AgentCreate{Name: "Directory", ModelProfileID: model.ID})
	if err != nil {
		t.Fatal(err)
	}
	runtime := runtimeCapabilityServices(t, db)
	v1 := publishRuntimeDirectory(t, ctx, runtime.Skills, workspace, owner, service.Skill{}, "original")
	plugin, err := runtime.Plugins.Create(ctx, workspace, owner, service.PluginCreate{Name: "Fixture orders", Endpoint: "https://example.test/mcp", AuthType: "none"})
	if err != nil {
		t.Fatal(err)
	}
	directoryPack := service.PackageCreate{
		Name:    "Orders",
		Skills:  []service.PackageSkill{{SkillID: v1.ID, VersionID: v1.CurrentVersion.ID}},
		Plugins: []service.PackagePlugin{{PluginID: plugin.ID, VersionID: plugin.VersionID}},
	}
	pack, err := runtime.Packages.Create(ctx, workspace, owner, agent.ID, directoryPack)
	if err != nil {
		t.Fatal(err)
	}
	_ = publishRuntimeDirectory(t, ctx, runtime.Skills, workspace, owner, v1, "new")
	read := func() service.CapabilityDirectory {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback() //nolint:errcheck // Best effort after commit.
		dir, err := ReadCapabilityDirectory(ctx, tx, workspace, owner, agent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	unconfirmed := read()
	if len(unconfirmed.Entries) != 1 || unconfirmed.Entries[0].Key != v1.CurrentVersion.ID || len(unconfirmed.Unverified) != 1 {
		t.Fatalf("fixed skill metadata or unknown plugin lost: %+v", unconfirmed)
	}
	testDirectoryPluginCache(t, db, workspace, agent.ID, plugin, read)
	disabled := false
	if _, err := runtime.Packages.Update(ctx, workspace, owner, agent.ID, pack.ID, service.PackagePatch{Version: pack.Version, Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if dir := read(); len(dir.Entries) != 0 || len(dir.Unverified) != 0 {
		t.Fatalf("disabled package remained visible: %+v", dir)
	}
}

func testDirectoryPluginCache(t *testing.T, db *sql.DB, workspace, employee string, plugin service.Plugin, read func() service.CapabilityDirectory) {
	t.Helper()
	account := service.NewID()
	reviewExec(t, db, `DELETE FROM platform_plugin_connections WHERE workspace_id=$1 AND plugin_id=$2`, workspace, plugin.ID)
	reviewExec(t, db, `INSERT INTO platform_plugin_connections
(id,workspace_id,agent_id,plugin_id,plugin_version_id,name,version,enabled,validated,tools,credential,validated_at,auth_method)
VALUES($1,$2,platform_plugin_connection_owner($2,$3,$4),$4,$5,'Fixture connection',1,true,true,
'[{"name":"lookup_order","description":"查订单","input_schema":{"private_schema":"fixture"}}]'::jsonb,'fixture'::bytea,now(),'none')`,
		account, workspace, employee, plugin.ID, plugin.VersionID)
	verified := read()
	raw, err := json.Marshal(verified.Entries)
	if err != nil || len(verified.Entries) != 2 || len(verified.Unverified) != 0 ||
		!strings.Contains(string(raw), "lookup_order") || strings.Contains(string(raw), "private_schema") {
		t.Fatalf("bad cached projection: %s / %+v / %v", raw, verified.Unverified, err)
	}
	reviewExec(t, db, `UPDATE platform_plugin_connections SET expires_at=now()-interval '1 second' WHERE id=$1`, account)
	if expired := read(); len(expired.Entries) != 1 || len(expired.Unverified) != 1 {
		t.Fatalf("expired catalog still exposed: %+v", expired)
	}
	reviewExec(t, db, `UPDATE platform_plugin_connections SET enabled=false WHERE id=$1`, account)
	if revoked := read(); len(revoked.Entries) != 1 || len(revoked.Unverified) != 0 {
		t.Fatalf("revoked connection affected the directory: %+v", revoked)
	}
}
