package repository

import (
	"encoding/json"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestPackageScopeMigrationPreservesGrantsAndSession(t *testing.T) {
	const before = "000117_platform_timezone.sql"
	db, models, w, owner := modelFixtureThrough(t, before)
	ctx := t.Context()
	model := saveTestModel(t, models, w, owner)
	// Seed the 117 schema directly: current employee creation also writes
	// Xiaohongshu package bindings, which are only introduced in migration 122.
	employee, id := service.NewID(), service.NewID()
	usage, err := json.Marshal(service.InitialAgentUsage())
	if err != nil {
		t.Fatal(err)
	}
	reviewExec(t, db, `INSERT INTO platform_agents(id,workspace_id,name,model_profile_id,enabled,version,config_version,admission_epoch,creator_account_id,usage_config)
 VALUES($1,$2,'Fixture',$3,true,1,1,1,$4,$5)`, employee, w, model.ID, owner, usage)
	reviewExec(t, db, `INSERT INTO platform_agent_versions(workspace_id,agent_id,version,name,role,avatar,instruction,model_profile_id)
 SELECT workspace_id,id,config_version,name,role,avatar,instruction,model_profile_id FROM platform_agents WHERE id=$1`, employee)
	kept, denied, sender := service.NewID(), service.NewID(), service.NewID()
	reviewExec(t, db, `INSERT INTO platform_capability_packages(id,workspace_id,agent_id,name,description,enabled,version,scope,trigger_scope,work_scope,conversation_scope)
 VALUES($1,$2,$3,'Default','',false,1,'{"mode":"inherit_with_blacklist"}',jsonb_build_object('mode','allowlist','allow_trigger_ids',jsonb_build_array($4::text,$5::text),'deny_trigger_ids',jsonb_build_array($5::text)),NULL,NULL)`, id, w, employee, kept, denied)
	reviewExec(t, db, `INSERT INTO platform_capability_package_versions(workspace_id,package_id,version,snapshot)
 SELECT workspace_id,id,version,to_jsonb(p) FROM platform_capability_packages p WHERE id=$1`, id)
	blocked := service.NewID()
	reviewExec(t, db, `INSERT INTO platform_capability_packages(id,workspace_id,agent_id,name,description,enabled,version,scope,trigger_scope,work_scope)
 VALUES($1,$2,$3,'Restricted','',true,1,'{"mode":"allowlist"}','{"mode":"all","allow_trigger_ids":[],"deny_trigger_ids":[]}',NULL)`, blocked, w, employee)
	reviewExec(t, db, `INSERT INTO platform_capability_package_versions(workspace_id,package_id,version,snapshot)
 SELECT workspace_id,id,version,to_jsonb(p) FROM platform_capability_packages p WHERE id=$1`, blocked)
	m := &manager.Service{Store: &managerrepo.Store{DB: db}}
	chat, err := m.ResolveWebConversation(ctx, w, owner, employee)
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := m.CreateSession(ctx, w, owner, "", manager.CreateSession{ConversationID: chat.ID, Mode: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	reviewExec(t, db, `UPDATE manager_sessions SET configuration=configuration||jsonb_build_object('capabilities',jsonb_build_object('packages',(
 SELECT jsonb_agg(snapshot) FROM platform_capability_package_versions WHERE package_id IN($2,$3)))) WHERE id=$1`, session.ID, id, blocked)
	applyTestMigrations(t, ctx, db, before, "000118_explicit_package_scopes.sql")
	var modes []byte
	if err = db.QueryRow(`SELECT jsonb_object_agg(id,work_scope->>'mode') FROM platform_capability_packages WHERE agent_id=$1`, employee).Scan(&modes); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	if err = json.Unmarshal(modes, &values); err != nil || values[id] != "inherit" || values[blocked] != "allowlist" {
		t.Fatal(values, err)
	}
	var allowed, rejected bool
	if err = db.QueryRow(`SELECT
 manager_work_package_allows((SELECT snapshot FROM platform_capability_package_versions WHERE package_id=$1),$3),
 manager_work_package_allows((SELECT snapshot FROM platform_capability_package_versions WHERE package_id=$2),$3)`, id, blocked, sender).Scan(&allowed, &rejected); err != nil || allowed || rejected {
		t.Fatal(allowed, rejected, err)
	}
	var configuration []byte
	if err = db.QueryRow(`SELECT configuration FROM manager_sessions WHERE id=$1`, session.ID).Scan(&configuration); err != nil {
		t.Fatal(err)
	}
	var cfg manager.Configuration
	if err = json.Unmarshal(configuration, &cfg); err != nil || cfg.Capabilities == nil || len(cfg.Capabilities.Packages) != 2 {
		t.Fatal(err)
	}
	for _, p := range cfg.Capabilities.Packages {
		if p.WorkScope == nil || p.WorkScope.Mode != values[p.ID] {
			t.Fatal(p)
		}
		if p.ID == id {
			p.Enabled = true
			if !service.PackageAllowsTrigger(p, kept) || service.PackageAllowsTrigger(p, denied) || len(p.TriggerScope.DenyTriggerIDs) != 0 {
				t.Fatal(p.TriggerScope)
			}
		}
	}
}
