package repository

import "testing"

func TestSteeringConfinedToConfirmationOnlyScope(t *testing.T) {
	db, store, source := triggerFixture(t)
	ctx := t.Context()
	triggerInsert(t, db, fixtureID(20), 1, true, "user")
	panel, err := store.Claim(ctx, source, fixtureID(30))
	if err != nil || panel == nil {
		t.Fatal(panel, err)
	}
	binding, principal, conv, session, assignment := fixtureID(42), fixtureID(43), fixtureID(44), fixtureID(45), fixtureID(46)
	claimExec(t, db, `INSERT INTO platform_channel_bindings(id,workspace_id,agent_id,provider,connection_generation,rules_version,config_revision,enabled,app_id,external_tenant_id,bot_open_id,credential_ciphertext,trigger,history,access)
 VALUES($1,$2,$3,'feishu',1,1,1,true,'steering-app','tenant','bot',''::bytea,'{}','{}','{"mode":"allowlist","allow_ids":[],"deny_ids":["recipient"]}')`, binding, source.WorkspaceID, source.AgentID)
	claimExec(t, db, `INSERT INTO manager_channel_principals(id,workspace_id,binding_id,provider,external_tenant_id,external_user_id)
 VALUES($1,$2,$3,'feishu','tenant','recipient')`, principal, source.WorkspaceID, binding)
	claimExec(t, db, `INSERT INTO platform_channel_directory_state(binding_id,identity_epoch,connection_generation,external_tenant_id,full_snapshot,expires_at)
 VALUES($1,1,1,'tenant',true,now()+interval '10 minutes')`, binding)
	claimExec(t, db, `INSERT INTO platform_channel_directory_users(binding_id,user_id,display_name,status,department_ids,memberships_known)
 VALUES($1,'recipient','Fixture recipient','active','[]',false)`, binding)
	claimExec(t, db, `INSERT INTO manager_conversations(id,workspace_id,agent_id,channel_created_by,channel_binding_id,external_chat_id,channel_tenant_id,channel_chat_type)
 VALUES($1,$2,$3,$4,$5,'direct-recipient','tenant','direct')`, conv, source.WorkspaceID, source.AgentID, principal, binding)
	claimExec(t, db, `INSERT INTO manager_sessions(id,workspace_id,agent_id,conversation_id,channel_created_by,mode,configuration,engine_id,assignment_id,generation,last_input_seq)
 VALUES($1,$2,$3,$4,$5,'chat','{}',$6,$7,1,10)`, session, source.WorkspaceID, source.AgentID, conv, principal, store.EngineID, assignment)
	claimExec(t, db, `INSERT INTO platform_agent_human_recipients(agent_id,version,recipients)
 VALUES($1,1,jsonb_build_array(jsonb_build_object('id','assigned','ref',jsonb_build_object(
 'kind','user','workspace_id',$2::text,'agent_id',$1::uuid::text,'provider','feishu','binding_id',$3::text,'tenant_id','tenant',
 'external_id','recipient','identity_epoch','1','connection_generation','1','identity_namespace','open_id'))))`, source.AgentID, source.WorkspaceID, binding)
	claimExec(t, db, `INSERT INTO manager_human_requests(id,workspace_id,agent_id,session_id,turn_id,input_id,authority_input_id,recipient,rules_version,question,stop_revision,fenced_at,state)
 SELECT $1,$2,agent_id,$3,$4,$5,$5,recipients->0->'ref',1,'{"recipient_id":"assigned"}',0,now(),'pending' FROM platform_agent_human_recipients WHERE agent_id=$6`,
		fixtureID(47), source.WorkspaceID, source.SessionID, panel.ID, panel.Input.ID, source.AgentID)
	create := func(n int, seq int, restricted bool) string {
		t.Helper()
		id, inbox := fixtureID(n), fixtureID(n+10)
		claimExec(t, db, `INSERT INTO manager_inputs(id,workspace_id,session_id,channel_principal_id,channel_generation,admission_epoch,seq,text,source_kind,delivery_mode)
 VALUES($1,$2,$3,$4,1,1,$5,'restricted fixture','user','steer')`, id, source.WorkspaceID, session, principal, seq)
		claimExec(t, db, `INSERT INTO manager_channel_inbox(id,binding_id,connection_generation,config_revision,rules_version,provider_event_id,provider_message_id,fingerprint,principal_id,conversation_id,external_tenant_id,external_chat_id,chat_type,sender_id,text,message_type,status,input_id,message_metadata)
 VALUES($1,$2,1,1,1,$1::uuid::text,$1::uuid::text,'fixture',$3,$4,'tenant','direct-recipient','direct','recipient','fixture','text','accepted',$5,'{"sender_id_type":"open_id"}')`, inbox, binding, principal, conv, id)
		if restricted {
			claimExec(t, db, `INSERT INTO manager_human_chat_inputs(input_id,inbox_id) VALUES($1,$2)`, id, inbox)
		}
		return id
	}
	initial := create(50, 1, true)
	var restricted, ordinary bool
	if err = db.QueryRow(`SELECT manager_human_chat_input_allowed($1),manager_input_actor_allowed($1)`, initial).Scan(&restricted, &ordinary); err != nil || !restricted || ordinary {
		t.Fatalf("fixture must have confirmation permission only: %t %t %v", restricted, ordinary, err)
	}
	w, err := store.Refresh(ctx, Assignment{SessionID: session, AssignmentID: assignment, Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	root, err := store.Claim(ctx, w, fixtureID(67))
	if err != nil || root == nil || root.Input.ID != initial {
		t.Fatal(root, err)
	}
	sameScope := create(51, 2, true)
	create(52, 3, false)
	input, err := store.ClaimSteering(ctx, w, *root)
	if err != nil || input == nil || input.ID != sameScope {
		t.Fatalf("same restricted identity did not steer: %v %v", input, err)
	}
	if input, err = store.ClaimSteering(ctx, w, *root); err != nil || input != nil {
		t.Fatalf("ordinary input entered the confirmation-only context: %v %v", input, err)
	}
}
