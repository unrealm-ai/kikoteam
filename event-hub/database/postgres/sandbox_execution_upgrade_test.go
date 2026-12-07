package postgres

import (
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/unrealm-ai/kikoteam/event-hub/internal/testpg"
)

func TestExecutionSandboxUpgradePinsTheOriginalTaskDirectory(t *testing.T) {
	_, db := testpg.New(t)
	conn, ctx := borrowed(t, db)
	old := fstest.MapFS{}
	files, err := fs.ReadDir(Files(), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name() >= "000136" {
			continue
		}
		data, e := fs.ReadFile(Files(), f.Name())
		if e != nil {
			t.Fatal(e)
		}
		old[f.Name()] = &fstest.MapFile{Data: data}
	}
	if err = Migrate(ctx, conn, old, quiet()); err != nil {
		t.Fatal(err)
	}
	_, err = conn.ExecContext(ctx, `DO $$ DECLARE w uuid:=gen_random_uuid(); u uuid:=gen_random_uuid(); a uuid:=gen_random_uuid(); b uuid:=gen_random_uuid();
 m uuid:=gen_random_uuid(); p uuid:=gen_random_uuid(); k uuid:=gen_random_uuid(); s uuid:=gen_random_uuid(); later uuid:=gen_random_uuid(); eng uuid:=gen_random_uuid();
 BEGIN
 INSERT INTO platform_accounts(id,email,name) VALUES(u,'sandbox-upgrade@example.test','Sandbox upgrade');
 INSERT INTO platform_workspaces(id,name) VALUES(w,'Sandbox upgrade');
 INSERT INTO platform_members(workspace_id,user_id,role) VALUES(w,u,'owner');
 INSERT INTO platform_model_profiles(id,workspace_id,name,protocol,base_url,model_id,version,has_key,validated,credential,credential_revision,vision_status,tested_at)
 VALUES(m,w,'test','openai_responses','https://example.invalid','test',1,false,true,''::bytea,1,'unknown',now());
 INSERT INTO platform_agents(id,workspace_id,name,model_profile_id,version,config_version,admission_epoch,usage_config,creator_account_id)
 VALUES(a,w,'old owner',m,1,1,1,'{"access":{"mode":"all","allow":[],"deny":[]}}',u),(b,w,'next owner',m,1,1,1,'{"access":{"mode":"all","allow":[],"deny":[]}}',u);
 INSERT INTO manager_task_spaces(id,workspace_id,created_by) VALUES(p,w,u);
 INSERT INTO manager_tasks(id,workspace_id,task_space_id,agent_id,card_title,card_goal) VALUES(k,w,p,a,'upgrade-old-card','preserve working files');
 INSERT INTO manager_sessions(id,workspace_id,agent_id,task_space_id,task_id,task_space_agent_epoch,created_by,mode,title,configuration,card_released_at,created_at)
 VALUES(s,w,a,p,k,1,u,'task','legacy A','{}',now(),now()-interval '1 second');
 INSERT INTO manager_sessions(id,workspace_id,agent_id,task_space_id,task_id,task_space_agent_epoch,created_by,mode,title,configuration)
 VALUES(later,w,a,p,k,1,u,'task','later same card','{}');
 INSERT INTO manager_engines(id,host_id,endpoint,capacity,accepting) VALUES(eng,'sandbox-upgrade','http://localhost:9000',4,false);
 INSERT INTO manager_conversation_sandboxes(id,workspace_id,task_id,manager_engine_id,host_id,state) VALUES(gen_random_uuid(),w,k,eng,'sandbox-upgrade','stopped');
 END $$;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, conn, Files(), quiet()); err != nil {
		t.Fatal(err)
	}
	var original, next, legacyDir bool
	err = conn.QueryRowContext(ctx, `SELECT (SELECT legacy_task_sandbox FROM manager_sessions WHERE title='legacy A'),
 (SELECT legacy_task_sandbox FROM manager_sessions WHERE title='later same card'),
 (SELECT s.title='legacy A' AND b.task_id=s.task_id FROM manager_conversation_sandboxes b JOIN manager_sessions s ON s.id=b.session_id)`).Scan(&original, &next, &legacyDir)
	if err != nil || !original || next || !legacyDir {
		t.Fatal(original, next, legacyDir, err)
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO manager_conversation_sandboxes(id,workspace_id,session_id,manager_engine_id,host_id)
 SELECT gen_random_uuid(),s.workspace_id,s.id,b.manager_engine_id,b.host_id FROM manager_sessions s CROSS JOIN manager_conversation_sandboxes b WHERE s.title='later same card'`)
	if err != nil {
		t.Fatal(err)
	}
	var total, split int
	err = conn.QueryRowContext(ctx, `SELECT count(*),count(DISTINCT session_id) FROM manager_conversation_sandboxes`).Scan(&total, &split)
	if err != nil || total != 2 || split != 2 {
		t.Fatal(total, split, err)
	}
}
