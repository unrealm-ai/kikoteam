package repository

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	workmcp "github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/workitems"
	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/integration/skillasset"
	modelproxy "github.com/unrealm-ai/kikoteam/backend/internal/platform/modelproxy/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestTaskCardCrossEmployeeHandoff(t *testing.T) {
	for _, source := range []string{"chat", "codex", "pi-to-local-codex", "pi-to-workspace-codex", "pi-to-official-codex", "api-codex-handoff-blocked", "pi-handoff-blocked", "local-codex-handoff-blocked", "channel", "background", "trigger", "trigger-control", "chat-control", "attachment-control", "awaiting-files", "migration-137"} {
		t.Run(source, func(t *testing.T) { testTaskCardCrossEmployeeHandoff(t, source) })
	}
}

func testTaskCardCrossEmployeeHandoff(t *testing.T, source string) {
	trigger := strings.HasPrefix(source, "trigger")
	var store *managerrepo.Store
	var m *manager.Service
	var workspace, owner, first string
	var channelBinding, channelInbox string
	var binding manager.Trigger
	var credential manager.TriggerCredential
	upgrade := source == "migration-137"
	if trigger {
		store, m, workspace, owner, first, binding, credential = triggerFixture(t)
	} else if source == "channel" {
		_, m, store, workspace, owner, first, channelBinding = channelManagerFixture(t)
	} else {
		through := ""
		if upgrade {
			through = "000137_task_card_control_input.sql"
		}
		_, m, _, workspace, owner, first, _ = managerFixtureThrough(t, through)
		store = m.Store.(*managerrepo.Store)
	}
	db := store.DB
	ctx := t.Context()
	if upgrade {
		// Install the current tool admission helper in isolation; it refers
		// only to tables already present in the old schema. 138–140 can still
		// exercise upgrading the real pre-existing handoff record.
		applyTestMigrations(t, ctx, db, "000141_runtime_wake.sql", "000142_terminal_turn_gate.sql")
		// The current recipient picker reads this independent platform switch.
		// It does not change the older handoff schema under test.
		applyTestMigrations(t, ctx, db, "000152_employee_owned_harness.sql", "000154_chat_admission.sql")
		// Readiness for calls setting up the 137 fixture uses its historical
		// epoch rule. Install the production helper, and all its dependencies,
		// only after the pending record has been created under that schema.
		reviewExec(t, db, `CREATE FUNCTION manager_execution_epoch_matches(input_id uuid, legacy_epoch bigint)
 RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT a.enabled AND i.admission_epoch=$2 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 JOIN platform_agents a ON a.id=s.agent_id WHERE i.id=$1;
 $$`)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var profile string
	check(db.QueryRow(`SELECT model_profile_id FROM platform_agents WHERE id=$1`, first).Scan(&profile))
	agents := &service.AgentService{Store: NewAgentStore(db)}
	receiver := service.AgentCreate{Name: "复核员工 B", ModelProfileID: profile}
	workspaceAPI := source == "pi-to-workspace-codex" || source == "api-codex-handoff-blocked"
	officialAPI := source == "pi-to-official-codex"
	if workspaceAPI {
		models := &service.ModelService{Store: NewModelStore(db), Secret: []byte(strings.Repeat("x", 40)), Prober: modelProbeStub{},
			NormalizeEndpoint: func(_, endpoint string) (string, error) { return endpoint, nil }}
		cfg := configForTest()
		cfg.Name, cfg.Protocol = "Workspace CX handoff", "openai_responses"
		receipt, err := models.Test(ctx, workspace, owner, service.ModelTestRequest{ModelConfig: cfg})
		check(err)
		saved, err := models.Save(ctx, workspace, owner, "", service.ModelSaveRequest{ModelConfig: cfg, TestReceipt: receipt.Receipt})
		check(err)
		receiver.ModelProfileID, receiver.Harness = saved.ID, "codex"
	}
	if officialAPI {
		receiver.Harness, receiver.PlatformModelID, receiver.ModelProfileID = "codex", service.NewID(), ""
		secrets := modelproxy.Secrets{Root: []byte(strings.Repeat("m", 40))}
		agents.Store = &AgentStore{DB: db, EnsureKey: secrets.EnsureKey}
		reviewExec(t, db, `INSERT INTO platform_proxy_models(id,name,protocol,base_url,upstream_model_id,input_price_units,output_price_units,enabled,validated,updated_by)
 VALUES($1,'Official CX handoff','openai_responses','https://models.example.test/v1','mock',1,1,true,true,$2)`, receiver.PlatformModelID, owner)
	}
	if source == "codex" || source == "pi-to-local-codex" || source == "local-codex-handoff-blocked" {
		models := &service.ModelService{Store: NewModelStore(db), Secret: []byte(strings.Repeat("x", 40)), LocalCodex: localCodexFixture{}}
		cfg := service.ModelConfig{Protocol: service.LocalCodexProtocol, ModelID: "gpt-test-sol", Name: "CX handoff model"}
		receipt, err := models.Test(ctx, workspace, owner, service.ModelTestRequest{ModelConfig: cfg})
		check(err)
		saved, err := models.Save(ctx, workspace, owner, "", service.ModelSaveRequest{ModelConfig: cfg, TestReceipt: receipt.Receipt})
		check(err)
		receiver.ModelProfileID = saved.ID
		if source == "codex" {
			a, err := agents.Create(ctx, workspace, owner, service.AgentCreate{Name: "发起员工 CX A", ModelProfileID: saved.ID})
			check(err)
			first = a.ID
		}
	}
	b, err := agents.Create(ctx, workspace, owner, receiver)
	check(err)
	c, err := agents.Create(ctx, workspace, owner, service.AgentCreate{Name: "交付员工 C", ModelProfileID: profile})
	check(err)
	var originChat, originSession, input, originConversation, originSpace, noticeConversation string
	var card struct {
		ID string `json:"task_id"`
	}
	const requirement = "核对原始报表"
	if trigger {
		key := "handoff-original-space"
		receipt, err := signedTrigger(t, store, binding, credential, manager.TriggerCommand{
			Version: 1, EventID: "handoff-1", Action: "create_task", Description: requirement, BusinessKey: &key,
		})
		check(err)
		originSession, input, originSpace, card.ID = receipt.SessionID, receipt.InputID, receipt.TaskSpaceID, receipt.TaskID
		group := manager.NewID()
		noticeConversation = manager.NewID()
		reviewExec(t, db, `INSERT INTO platform_web_groups(id,workspace_id,title,created_by) VALUES($1,$2,'handoff notice group',$3)`, group, workspace, owner)
		reviewExec(t, db, `INSERT INTO platform_web_group_members(group_id,workspace_id,user_id,role,status) VALUES($1,$2,$3,'owner','active')`, group, workspace, owner)
		reviewExec(t, db, `INSERT INTO platform_web_group_agents(group_id,workspace_id,agent_id,status) VALUES($1,$2,$3,'active')`, group, workspace, first)
		reviewExec(t, db, `INSERT INTO manager_conversations(id,workspace_id,agent_id,created_by,web_group_id,web_group_epoch,web_group_agent_epoch) VALUES($1,$2,$3,$4,$5,1,1)`, noticeConversation, workspace, first, owner, group)
		reviewExec(t, db, `INSERT INTO manager_sessions(id,workspace_id,agent_id,conversation_id,created_by,mode,configuration) VALUES($1,$2,$3,$4,$5,'chat','{}')`, manager.NewID(), workspace, first, noticeConversation, owner)
		raw := json.RawMessage(`[{"conversation_id":"` + noticeConversation + `"}]`)
		tx, err := db.BeginTx(ctx, nil)
		check(err)
		defer func() { _ = tx.Rollback() }()
		check(managerrepo.ValidateTriggerTargetsTx(ctx, tx, workspace, owner, first, raw))
		check(managerrepo.SnapshotTriggerNotificationsTx(ctx, tx, binding.ID, card.ID, binding.Version, raw))
		check(tx.Commit())
	} else if source == "channel" {
		incoming := inboundFixture(channelBinding, "channel-handoff", "handoff-sender")
		incoming.Text = requirement
		receipt, err := store.ReceiveChannel(ctx, incoming)
		check(err)
		channelInbox = receipt.ID
		check(store.ProcessChannelInbox(ctx, m))
		check(db.QueryRow(`SELECT i.id,i.session_id,n.conversation_id FROM manager_inputs i JOIN manager_channel_inbox n ON n.input_id=i.id WHERE n.id=$1`, receipt.ID).Scan(&input, &originSession, &originConversation))
		originChat = originSession
	} else {
		conv, err := m.ResolveWebConversation(ctx, workspace, owner, first)
		check(err)
		chat, _, err := m.CreateSession(ctx, workspace, owner, "handoff-chat", manager.CreateSession{ConversationID: conv.ID, Mode: "chat", Input: &struct {
			Text string `json:"text"`
		}{Text: requirement}})
		check(err)
		originChat, originSession, input, originConversation = chat.ID, chat.ID, *chat.InitialInputID, conv.ID
	}
	id, turn := startHistoryTestTask(t, store, workspace, originSession, input)
	var otherCard struct {
		ID string `json:"task_id"`
	}
	if source == "codex" {
		value, err := store.WorkTool(ctx, manager.WorkScope{Identity: id.DelegationIdentity, InputID: input}, "create_task",
			manager.WorkArguments{RequestKey: "independent-card", Title: "另一张任务卡", Goal: "同轮检查另一张任务卡"})
		check(err)
		check(json.Unmarshal(value.(json.RawMessage), &otherCard))
	}
	if !trigger {
		value, err := store.WorkTool(ctx, manager.WorkScope{Identity: id.DelegationIdentity, InputID: input}, "create_task", manager.WorkArguments{RequestKey: "same-card", Title: "核对报表", Goal: requirement})
		check(err)
		check(json.Unmarshal(value.(json.RawMessage), &card))
		if source == "background" || source == "attachment-control" {
			scope, err := store.DelegationSource(ctx, id.DelegationIdentity)
			check(err)
			d := manager.Delegation{Manager: m, Store: store}
			receipt, err := d.CallModel(ctx, scope, "start_sub_session", manager.DelegationArgs{TaskID: card.ID, Instruction: requirement})
			check(err)
			originSession = receipt.(map[string]any)["sub_session_id"].(string)
			check(db.QueryRow(`SELECT initial_input_id::text FROM manager_sessions WHERE id=$1`, originSession).Scan(&input))
			reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now() WHERE id=$1`, turn)
			reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=(SELECT input_id FROM manager_turns WHERE id=$1)`, turn)
			reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, originChat)
			id, turn = startHistoryTestTask(t, store, workspace, originSession, input)
		}
	}
	if source == "attachment-control" {
		original := manager.NewID()
		u, _, err := m.SubmitInput(ctx, workspace, owner, originChat, "chat-attachment-control", "补上附件")
		check(err)
		payload := `[{"id":"` + original + `","name":"report.csv","status":"ready"}]`
		reviewExec(t, db, `UPDATE manager_inputs SET attachments=$2::jsonb WHERE id=$1`, u.ID, payload)
		var assignment, engine string
		check(db.QueryRow(`SELECT assignment_id,engine_id FROM manager_sessions WHERE id=$1`, originChat).Scan(&assignment, &engine))
		newTurn := manager.NewID()
		reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,2,$5,1,'running')`, newTurn, workspace, originChat, u.ID, assignment)
		reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, u.ID, newTurn)
		reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1`, originChat, newTurn)
		scope := manager.WorkScope{Identity: manager.DelegationIdentity{SessionID: originChat, EngineID: engine, AssignmentID: assignment, Generation: 1}, InputID: u.ID}
		if _, err = store.WorkTool(ctx, scope, "supplement_card", manager.WorkArguments{TaskID: card.ID, AttachmentIDs: []string{manager.NewID()}}); err == nil {
			t.Fatal("accepted ungranted attachment")
		}
		out, err := store.WorkTool(ctx, scope, "supplement_card", manager.WorkArguments{TaskID: card.ID, AttachmentIDs: []string{original}})
		check(err)
		var target, requirementAfter, attachments string
		check(db.QueryRow(`SELECT i.session_id,e.requirements,i.attachments::text FROM manager_inputs i JOIN manager_task_card_inputs b ON b.input_id=i.id JOIN manager_task_card_editions e ON e.task_id=b.task_id AND e.edition=b.edition WHERE i.id=$1`, out.(map[string]any)["input_id"]).Scan(&target, &requirementAfter, &attachments))
		if target != originSession || requirementAfter != requirement || !strings.Contains(attachments, original) {
			t.Fatalf("attachment-only supplement misrouted: %s %s %s", target, requirementAfter, attachments)
		}
		return
	}
	if source == "awaiting-files" {
		reviewExec(t, db, `UPDATE manager_task_card_editions SET state='awaiting_files' WHERE task_id=$1`, card.ID)
	}
	withFiles := source == "chat" || source == "codex" || source == "pi-to-local-codex" || source == "background" || source == "trigger"
	var selected []string
	var sourceFile string
	project := func(session string) string {
		t.Helper()
		var leaf string
		check(db.QueryRow(`SELECT CASE WHEN conversation_id IS NULL THEN 'session-'||id::text ELSE 'conv-'||conversation_id::text END FROM manager_sessions WHERE id=$1`, session).Scan(&leaf))
		return filepath.Join(store.RuntimeRoot, "workspaces", workspace, "projects", leaf)
	}
	if withFiles {
		store.RuntimeRoot = t.TempDir()
		store.WorkAssets, err = skillasset.NewStore(ctx, skillasset.Config{LocalRoot: t.TempDir()})
		check(err)
		dir := project(originSession)
		check(os.MkdirAll(dir, 0700))
		sourceFile = filepath.Join(dir, "selected.csv")
		check(os.WriteFile(sourceFile, []byte("original snapshot"), 0600))
		check(os.WriteFile(filepath.Join(dir, "private.txt"), []byte("not selected"), 0600))
		check(os.Symlink("private.txt", filepath.Join(dir, "alias.txt")))
		selected = []string{"selected.csv"}
	}
	idTurnForFiles := turn
	handoff := func(scope manager.HumanRuntimeScope, turn, destination, facts string, files []string) (string, string, string) {
		t.Helper()
		var mode string
		check(db.QueryRow("SELECT mode FROM manager_sessions WHERE id=$1", scope.Identity.SessionID).Scan(&mode))
		var senderHarness string
		check(db.QueryRow("SELECT COALESCE(configuration->>'harness','pi') FROM manager_sessions WHERE id=$1", scope.Identity.SessionID).Scan(&senderHarness))
		if senderHarness == "codex" {
			scope.CardBoundaryProfile = mode
		}
		selector := card.ID
		if mode == "task" {
			selector = "" // the task declaration cannot take a card selector
		}
		out, err := store.CardHandoffTool(ctx, scope, "card_handoff_candidates", manager.WorkArguments{TaskID: selector})
		check(err)
		candidates := out.(map[string]any)["items"].([]map[string]string)
		found := false
		for _, candidate := range candidates {
			found = found || candidate["id"] == destination
		}
		if !found {
			t.Fatalf("receiver missing: %v", candidates)
		}
		args := manager.WorkArguments{TaskID: selector, TargetEmployeeID: destination, Summary: facts, OperationID: "handoff-current-turn", FilePaths: files}
		if len(files) != 0 && turn == idTurnForFiles {
			for _, forbidden := range [][]string{{"../private.txt"}, {"alias.txt"}, {"missing.csv"}, {"selected.csv", "selected.csv"}} {
				bad := args
				bad.FilePaths = forbidden
				if _, e := store.CardHandoffTool(ctx, scope, "card_handoff_prepare", bad); e == nil {
					t.Fatalf("accepted invalid file selection: %v", forbidden)
				}
			}
		}
		if upgrade && turn == idTurnForFiles {
			// Preserve the pending intent across 138 and the Web comment upgrade.
			legacyID := manager.NewID()
			reviewExec(t, db, `INSERT INTO manager_task_card_handoffs(id,task_id,edition,source_session_id,source_turn_id,source_input_id,
 authority_input_id,source_agent_id,target_agent_id,target_epoch,source_stop_revision,operation_id,facts)
 SELECT $1,k.id,k.card_edition,s.id,$2,$3,$3,s.agent_id,target.id,target.admission_epoch,s.stop_revision,$4,$5
 FROM manager_tasks k JOIN manager_sessions s ON s.id=$6 JOIN platform_agents target ON target.id=$7 WHERE k.id=$8`,
				legacyID, turn, scope.InputID, args.OperationID, facts, scope.Identity.SessionID, destination, card.ID)
			// Fixture setup had loaded the Bash wrappers for current Go
			// queries. Restore the historical wrappers before exercising
			// migration 140, then replay the real migrations in order.
			for _, name := range []string{"000148_process_completion_receipt_queue.sql", "000147_bash_process_completions.sql"} {
				sqlFile, e := os.ReadFile(filepath.Join("../../../../event-hub/database/postgres/migrations", name))
				check(e)
				_, down, ok := strings.Cut(string(sqlFile), "-- +goose Down")
				if !ok {
					t.Fatalf("missing historical down migration: %s", name)
				}
				reviewExec(t, db, down)
			}
			applyTestMigrations(t, ctx, db, "000137_task_card_control_input.sql", "000140_task_card_web_comments.sql")
			applyTestMigrations(t, ctx, db, "000142_terminal_turn_gate.sql", "000148_process_completion_receipt_queue.sql")
			reviewExec(t, db, "DROP FUNCTION manager_execution_epoch_matches(uuid,bigint)")
			applyTestMigrations(t, ctx, db, "000154_chat_admission.sql", "000158_task_execution_admission.sql")
			out = map[string]string{"id": legacyID, "task_id": card.ID}
		} else {
			out, err = store.CardHandoffTool(ctx, scope, "card_handoff_prepare", args)
			check(err)
		}
		receipt := out.(map[string]string)
		out, err = store.CardHandoffTool(ctx, scope, "card_handoff_prepare", args)
		check(err)
		if receipt["task_id"] != card.ID || receipt["id"] != out.(map[string]string)["id"] {
			t.Fatal("expected idempotent same-card handoff")
		}
		if source == "codex" {
			if _, e := store.HumanTaskTool(ctx, scope, "request", "", &manager.HumanQuestion{TaskID: selector}); e == nil {
				t.Fatal("same-turn confirmation incorrectly accepted during handoff")
			} else {
				var business *manager.Error
				if !errors.As(e, &business) || business.Code != "work_boundary_conflict" {
					t.Fatalf("wrong confirmation rejection during handoff: %v", e)
				}
			}
		}
		if len(files) != 0 && turn == idTurnForFiles {
			changed := args
			changed.FilePaths = []string{"private.txt"}
			if _, e := store.CardHandoffTool(ctx, scope, "card_handoff_prepare", changed); e == nil {
				t.Fatal("retry accepted a different file selection")
			}
			check(os.WriteFile(sourceFile, []byte("modified after prepare"), 0600))
		}
		_, err = store.WorkTool(ctx, manager.WorkScope{Identity: scope.Identity, InputID: scope.InputID}, "finish_task",
			manager.WorkArguments{TaskID: card.ID, Result: "过时的执行轮"})
		var denied *manager.Error
		if !errors.As(err, &denied) || denied.Code != "card_handoff_pending" {
			t.Fatalf("durable receipt did not block old owner on this card: %v", err)
		}
		if _, err := store.WorkTool(ctx, manager.WorkScope{Identity: scope.Identity, InputID: scope.InputID}, "get_card", manager.WorkArguments{TaskID: card.ID}); err != nil {
			t.Fatalf("card-scoped read closed with the old write window: %v", err)
		}
		_, err = store.UpdateTaskProgress(ctx, manager.WorkScope{Identity: scope.Identity, InputID: scope.InputID}, manager.ProgressUpdate{TaskID: card.ID, BaseVersion: "0", Summary: "原经办继续写入"})
		if !errors.As(err, &denied) || denied.Code != "card_handoff_pending" {
			t.Fatalf("old handler was able to write progress during handoff: %v", err)
		}
		if source == "codex" && scope.Identity.SessionID == originSession {
			if _, err := store.UpdateTaskProgress(ctx, manager.WorkScope{Identity: scope.Identity, InputID: scope.InputID},
				manager.ProgressUpdate{TaskID: otherCard.ID, BaseVersion: "0", Summary: "继续推进另一张卡"}); err != nil {
				t.Fatalf("Manager rejected the independently authorized card while handoff was preparing: %v", err)
			}
		}

		check(store.ReconcileCardHandoffs(ctx))
		var waiting bool
		check(db.QueryRow(`SELECT state='preparing' AND destination_session_id IS NULL FROM manager_task_card_handoffs WHERE id=$1`, receipt["id"]).Scan(&waiting))
		if !waiting {
			t.Fatal("handoff started before the old turn settled")
		}
		reviewExec(t, db, `UPDATE manager_turns SET status='interrupted',finished_at=now(),error='{"code":"awaiting_work_commit"}' WHERE id=$1`, turn)
		reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, scope.InputID)
		reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL WHERE id=$1`, scope.Identity.SessionID)
		reviewExec(t, db, `UPDATE manager_task_card_handoffs SET state='safe',fenced_at=now() WHERE id=$1`, receipt["id"])
		if channelInbox != "" && scope.Identity.SessionID == originChat {
			check(store.MaterializeChannelReplies(ctx))
			var count int
			check(db.QueryRow(`SELECT count(*) FROM manager_channel_deliveries WHERE inbox_id=$1 AND kind='reply'`, channelInbox).Scan(&count))
			if count != 0 {
				t.Fatal("channel emitted a reply before the handoff committed")
			}
		}
		check(store.ReconcileCardHandoffs(ctx))
		if channelInbox != "" && scope.Identity.SessionID == originChat {
			check(store.MaterializeChannelReplies(ctx))
			check(store.MaterializeChannelReplies(ctx))
			var reply string
			check(db.QueryRow(`SELECT text FROM manager_channel_deliveries WHERE inbox_id=$1 AND kind='reply'`, channelInbox).Scan(&reply))
			if reply != "已完成交接，接手员工将继续处理。" {
				t.Fatalf("committed handoff gave the wrong channel reply: %q", reply)
			}
		}
		var session, next, brief string
		var admitted bool
		check(db.QueryRow(`SELECT COALESCE(h.destination_session_id::text,''),COALESCE(s.initial_input_id::text,''),COALESCE(i.text,h.state||':'||COALESCE(h.error_code,'')),COALESCE(manager_input_admission_allowed(i.id),false)
 FROM manager_task_card_handoffs h LEFT JOIN manager_sessions s ON s.id=h.destination_session_id LEFT JOIN manager_inputs i ON i.id=s.initial_input_id WHERE h.id=$1`, receipt["id"]).Scan(&session, &next, &brief, &admitted))
		if !admitted || session == "" || !strings.Contains(brief, facts) || strings.Contains(brief, `"requirements":`) {
			t.Fatalf("wrong dispatch: %s (%v)", brief, admitted)
		}
		var fileID string
		if len(files) != 0 {
			check(db.QueryRow(`SELECT id FROM manager_task_card_handoff_files WHERE handoff_id=$1`, receipt["id"]).Scan(&fileID))
			if !strings.Contains(brief, fileID) || !strings.Contains(brief, "file_materialize") || strings.Contains(brief, "private.txt") {
				t.Fatalf("incorrect attachment grant in recipient prompt: %s", brief)
			}
		}
		return session, next, fileID
	}
	sourceScope := manager.HumanRuntimeScope{Identity: id.DelegationIdentity, InputID: input}
	if workspaceAPI || officialAPI {
		var originHarness string
		check(db.QueryRow(`SELECT configuration->>'harness' FROM manager_sessions WHERE id=$1`, originSession).Scan(&originHarness))
		if originHarness != "pi" {
			t.Fatalf("expected Pi as sender, got %q", originHarness)
		}
		setAvailable := func(enabled bool) {
			if workspaceAPI {
				reviewExec(t, db, `UPDATE platform_model_profiles SET enabled=$2 WHERE id=$1`, receiver.ModelProfileID, enabled)
			} else {
				reviewExec(t, db, `UPDATE platform_proxy_models SET enabled=$2 WHERE id=$1`, receiver.PlatformModelID, enabled)
			}
		}
		setAvailable(false)
		out, err := store.CardHandoffTool(ctx, sourceScope, "card_handoff_candidates", manager.WorkArguments{TaskID: card.ID})
		check(err)
		for _, item := range out.(map[string]any)["items"].([]map[string]string) {
			if item["id"] == b.ID {
				t.Fatal("recipient with disabled Responses configuration was listed")
			}
		}
		_, err = store.CardHandoffTool(ctx, sourceScope, "card_handoff_prepare", manager.WorkArguments{
			TaskID: card.ID, TargetEmployeeID: b.ID, Summary: "Receiver unavailable", OperationID: "disabled-model",
		})
		var denied *manager.Error
		if !errors.As(err, &denied) || denied.Code != "card_handoff_unavailable" {
			t.Fatalf("disabled Responses receiver was not rejected: %v", err)
		}
		setAvailable(true)
	}
	second, next, toB := handoff(sourceScope, turn, b.ID, "A 已核对三个原始字段", selected)
	if workspaceAPI || officialAPI {
		var actual struct {
			Agent, Task string
			Config      manager.Configuration
		}
		var raw []byte
		check(db.QueryRow(`SELECT agent_id,task_id,configuration FROM manager_sessions WHERE id=$1`, second).Scan(&actual.Agent, &actual.Task, &raw))
		check(json.Unmarshal(raw, &actual.Config))
		if actual.Agent != b.ID || actual.Task != card.ID || actual.Config.Harness != "codex" ||
			actual.Config.Protocol != "openai_responses" || actual.Config.PlatformModelID != receiver.PlatformModelID ||
			actual.Config.ModelProfileID != receiver.ModelProfileID {
			t.Fatalf("recipient did not keep the same card and configured API CX engine: %+v", actual)
		}
	}
	if strings.HasSuffix(source, "-handoff-blocked") {
		// Complete the assignee's failed attempt through the same durable
		// turn facts the worker records. Do not change the delivery edition.
		_, failed := startHistoryTestTask(t, store, workspace, second, next)
		code, reason := "execution_failed", "handoff_execution_failed"
		if source == "api-codex-handoff-blocked" {
			code, reason = "configuration_unusable", "handoff_runtime_unavailable"
		}
		if source == "local-codex-handoff-blocked" {
			code, reason = "task_card_mcp_unavailable", "handoff_task_cards_unavailable"
			reviewExec(t, db, `UPDATE manager_task_card_editions SET state='awaiting_files' WHERE task_id=$1`, card.ID)
		}
		reviewExec(t, db, `UPDATE manager_turns SET status='failed',error=jsonb_build_object('code',$2::text),finished_at=now() WHERE id=$1`, failed, code)
		reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, next)
		reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=NULL,background_process_count=0 WHERE id=$1`, second)

		detail, err := m.GetTask(ctx, workspace, owner, card.ID)
		check(err)
		if detail.TaskID != card.ID || detail.Agent.ID != b.ID || detail.SessionID != second || detail.Execution.State != "blocked" ||
			detail.Execution.BlockReason == nil || *detail.Execution.BlockReason != reason || detail.Card.State == "delivered" {
			t.Fatalf("failed handoff lost the card or its blocker: %+v", detail.Task)
		}
		counts, err := store.TaskCounts(ctx, workspace, owner, manager.TaskFilter{Q: card.ID, CardsOnly: true})
		check(err)
		if counts["blocked"] != 1 {
			t.Fatalf("card list does not count the blocker: %v", counts)
		}
		_, err = m.AddWebCardComment(ctx, workspace, owner, card.ID, "retry-assignee", "配置已恢复，请继续核对")
		check(err)
		retry, err := m.GetTask(ctx, workspace, owner, card.ID)
		check(err)
		if retry.Agent.ID != b.ID || retry.SessionID != second || retry.Execution.State != "queued" {
			t.Fatalf("retry must clear the presentation blocker on the same recipient: %+v", retry.Task)
		}
		return
	}
	if source == "trigger-control" {
		comment, err := m.AddWebCardComment(ctx, workspace, owner, card.ID, "web-trigger-handoff", "补充 Web 核对事实")
		check(err)
		var webTarget string
		var webAllowed bool
		check(db.QueryRow(`SELECT i.session_id,manager_input_admission_allowed(i.id) FROM manager_task_card_comments c JOIN manager_inputs i ON i.id=c.queued_input_id WHERE c.id=$1`, comment.ID).Scan(&webTarget, &webAllowed))
		if !webAllowed || webTarget != second {
			t.Fatalf("trigger card Web comment did not reach B: %s %v", webTarget, webAllowed)
		}
		supplement, err := signedTrigger(t, store, binding, credential, manager.TriggerCommand{Version: 1, EventID: "handoff-supplement", Action: "supplement_task", TaskID: card.ID, Description: "补充核对昨天的报表"})
		check(err)
		var session, requirements string
		var allowed bool
		check(db.QueryRow(`SELECT i.session_id,manager_input_admission_allowed(i.id),e.requirements FROM manager_inputs i JOIN manager_task_card_inputs r ON r.input_id=i.id JOIN manager_task_card_editions e ON e.task_id=r.task_id AND e.edition=r.edition WHERE i.id=$1`, supplement.InputID).Scan(&session, &allowed, &requirements))
		if session != second || !allowed || !strings.Contains(requirements, "补充核对昨天的报表") {
			t.Fatalf("supplement not routed to B: %q %v %q", session, allowed, requirements)
		}
		_, err = signedTrigger(t, store, binding, credential, manager.TriggerCommand{Version: 1, EventID: "handoff-cancel", Action: "cancel_task", TaskID: card.ID})
		check(err)
		assertUnifiedControlStopped(t, store, card.ID, originSession, second)
		reviewExec(t, db, `UPDATE manager_sessions SET applied_stop_revision=stop_revision,background_process_count=0,block_reason=NULL,active_turn_id=NULL WHERE id=$1`, second)
		controls, err := m.WebCardComments(ctx, workspace, owner, card.ID)
		check(err)
		if controls.RestartEdition == 0 {
			t.Fatalf("trigger card did not become restartable: %+v", controls)
		}
		receipt, err := m.AddWebCardComment(ctx, workspace, owner, card.ID, "web-restart-trigger", "重新核对昨天的数据", controls.RestartEdition)
		check(err)
		check(db.QueryRow(`SELECT i.session_id,manager_input_admission_allowed(i.id) FROM manager_task_card_comments c JOIN manager_inputs i ON i.id=c.queued_input_id WHERE c.id=$1`, receipt.ID).Scan(&webTarget, &webAllowed))
		if !webAllowed || webTarget != second {
			t.Fatalf("trigger card restart did not reach B: %s %t", webTarget, webAllowed)
		}
		check(store.DecideCard(ctx, workspace, owner, card.ID, controls.RestartEdition+1, "stopped"))
		assertUnifiedControlStopped(t, store, card.ID, originSession, second)
		return
	}
	if source == "chat-control" {
		u, _, err := m.SubmitInput(ctx, workspace, owner, originChat, "chat-control", "补充核对昨天的报表")
		check(err)
		newTurn := manager.NewID()
		reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status) VALUES($1,$2,$3,$4,2,$5,1,'running')`, newTurn, workspace, originChat, u.ID, id.AssignmentID)
		reviewExec(t, db, `UPDATE manager_inputs SET status='started',turn_id=$2 WHERE id=$1`, u.ID, newTurn)
		reviewExec(t, db, `UPDATE manager_sessions SET active_turn_id=$2 WHERE id=$1`, originChat, newTurn)
		uid := id
		scope := manager.WorkScope{Identity: uid.DelegationIdentity, InputID: u.ID}
		out, err := store.WorkTool(ctx, scope, "get_card", manager.WorkArguments{TaskID: card.ID})
		check(err)
		var v struct {
			Employee string `json:"current_employee_id"`
		}
		check(json.Unmarshal(out.(json.RawMessage), &v))
		if v.Employee != b.ID {
			t.Fatalf("query current employee: %q", v.Employee)
		}
		out, err = store.WorkTool(ctx, scope, "supplement_card", manager.WorkArguments{TaskID: card.ID, Goal: "补充核对昨天的报表"})
		check(err)
		var session string
		var allowed bool
		check(db.QueryRow(`SELECT session_id,manager_input_admission_allowed(id) FROM manager_inputs WHERE id=$1`, out.(map[string]any)["input_id"]).Scan(&session, &allowed))
		if session != second || !allowed {
			t.Fatalf("supplement not routed to B: %q %v", session, allowed)
		}
		_, err = store.WorkTool(ctx, scope, "stop_card", manager.WorkArguments{TaskID: card.ID})
		check(err)
		assertUnifiedControlStopped(t, store, card.ID, originSession, second)
		return
	}
	if channelInbox != "" {
		return // The remaining collaboration assertions use authenticated Web inputs.
	}
	if !trigger {
		independent, _, err := m.SubmitInput(ctx, workspace, owner, originChat, "chat-still-open", "另一件不相关的事")
		check(err)
		if independent.ID == "" {
			t.Fatal("main chat did not accept another input")
		}
	}
	bid, bturn := startHistoryTestTask(t, store, workspace, second, next)
	bScope := manager.WorkScope{Identity: bid.DelegationIdentity, InputID: next}
	if _, err := store.WorkTool(ctx, bScope, "get_card", manager.WorkArguments{}); err != nil {
		t.Fatalf("recipient cannot get own card: %v", err)
	}
	if _, err := store.WorkTool(ctx, bScope, "get_card", manager.WorkArguments{TaskID: manager.NewID()}); err == nil {
		t.Fatal("recipient can query arbitrary card")
	}
	current, err := store.UpdateTaskProgress(ctx, bScope, manager.ProgressUpdate{BaseVersion: "0", Summary: "已核对接手材料"})
	check(err)
	if !current.TaskCardBound || current.PlanVersion != "1" {
		t.Fatalf("implicit task progress missed the current card: %+v", current)
	}
	for _, op := range []string{"supplement_card", "stop_card"} {
		if _, err := store.WorkTool(ctx, bScope, op, manager.WorkArguments{TaskID: card.ID, Goal: "not authorized"}); err == nil {
			t.Fatalf("worker can invoke %s", op)
		}
	}
	mux := http.NewServeMux()
	secret := strings.Repeat("m", 40)
	check(workmcp.Register(mux, store, secret))
	readFile := func(scope manager.WorkScope, fileID, session string) string {
		t.Helper()
		token, err := manager.SignWorkTool(secret, "mcp-task-cards", scope.InputID, scope.Identity)
		check(err)
		req := httptest.NewRequest(http.MethodPost, "/mcp/work-items/task-cards?profile=task", strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"file_materialize","arguments":{"file":{"kind":"handoff_file","id":"`+fileID+`"}}}}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set(manager.WorkInputHeader, scope.InputID)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var res struct {
			Result struct {
				IsError    bool                  `json:"isError"`
				Structured struct{ Path string } `json:"structuredContent"`
			} `json:"result"`
		}
		check(json.Unmarshal(rec.Body.Bytes(), &res))
		file := res.Result.Structured.Path
		if rec.Code != http.StatusOK || res.Result.IsError || file == "" {
			t.Fatalf("did not materialize attachment via MCP: %d %s", rec.Code, rec.Body.String())
		}
		data, err := os.ReadFile(filepath.Join(project(session), filepath.FromSlash(file)))
		check(err)
		if string(data) != "original snapshot" {
			t.Fatalf("did not receive frozen attachment: %q", data)
		}
		if _, err := os.Stat(filepath.Join(project(session), "private.txt")); !os.IsNotExist(err) {
			t.Fatalf("unselected file visible in recipient project: %v", err)
		}
		return file
	}
	var forward []string
	if withFiles {
		receipt, err := store.WorkTool(ctx, bScope, "get_card", manager.WorkArguments{TaskID: card.ID})
		check(err)
		if !strings.Contains(string(receipt.(json.RawMessage)), toB) {
			t.Fatal("recipient could not recover selected attachment from its card")
		}
		file := readFile(bScope, toB, second)
		// Exercise both explicit forwarding and a text-only handoff from B.
		if source != "background" {
			forward = []string{file}
		}
	}
	third, last, toC := handoff(manager.HumanRuntimeScope{Identity: bid.DelegationIdentity, InputID: next}, bturn, c.ID, "B 已对照原始编号", forward)
	if source == "codex" {
		var sourceEngine, secondEngine, thirdEngine string
		for id, engine := range map[string]*string{originSession: &sourceEngine, second: &secondEngine, third: &thirdEngine} {
			check(db.QueryRow(`SELECT configuration->>'harness' FROM manager_sessions WHERE id=$1`, id).Scan(engine))
		}
		if sourceEngine != "codex" || secondEngine != "codex" || thirdEngine != "pi" {
			t.Fatalf("handoff changed configured engines: %s → %s → %s", sourceEngine, secondEngine, thirdEngine)
		}
	}
	if source == "background" {
		comment, err := m.AddWebCardComment(ctx, workspace, owner, card.ID, "after-handoff", "查一下第二张表")
		check(err)
		var target string
		var allowed bool
		check(db.QueryRow(`SELECT i.session_id,manager_input_admission_allowed(i.id) FROM manager_task_card_comments c JOIN manager_inputs i ON i.id=c.queued_input_id WHERE c.id=$1`, comment.ID).Scan(&target, &allowed))
		if target != third || !allowed {
			t.Fatalf("web comment after handoff: %s %v", target, allowed)
		}
	}

	var firstConversation, firstSpace, secondConversation, secondSpace, thirdConversation, thirdSpace string
	var sourceConversation, sourceSpace, designatedSpace string
	readScope := func(session string, conversation, space *string) {
		t.Helper()
		check(db.QueryRow(`SELECT COALESCE(conversation_id::text,''),COALESCE(task_space_id::text,'') FROM manager_sessions WHERE id=$1`, session).Scan(conversation, space))
	}
	readScope(originSession, &firstConversation, &firstSpace)
	readScope(second, &secondConversation, &secondSpace)
	readScope(third, &thirdConversation, &thirdSpace)
	check(db.QueryRow(`SELECT COALESCE(conversation_id::text,''),COALESCE(task_space_id::text,''),COALESCE(handoff_task_space_id::text,'') FROM manager_tasks WHERE id=$1`, card.ID).Scan(&sourceConversation, &sourceSpace, &designatedSpace))
	if firstConversation != originConversation || firstSpace != originSpace || sourceConversation != originConversation || sourceSpace != originSpace {
		t.Fatalf("source conversation changed: A=(%q,%q) card=(%q,%q)", firstConversation, firstSpace, sourceConversation, sourceSpace)
	}
	expectedReceiverSpace := designatedSpace
	if trigger {
		if designatedSpace != "" {
			t.Fatalf("trigger did not need a dedicated handoff space: %q", designatedSpace)
		}
		expectedReceiverSpace = originSpace
	}
	if expectedReceiverSpace == "" || secondSpace != expectedReceiverSpace || thirdSpace != expectedReceiverSpace || secondConversation != "" || thirdConversation != "" {
		t.Fatalf("handoff did not group B/C in the card's dedicated space: B=(%q,%q) C=(%q,%q) designated=%q", secondConversation, secondSpace, thirdConversation, thirdSpace, designatedSpace)
	}
	var stale bool
	check(db.QueryRow(`SELECT manager_input_actor_allowed($1)`, next).Scan(&stale))
	if stale {
		t.Fatal("old worker retains authorization")
	}
	cid, finalTurn := startHistoryTestTask(t, store, workspace, third, last)
	if withFiles {
		cScope := manager.WorkScope{Identity: cid.DelegationIdentity, InputID: last}
		if _, err := store.WorkTool(ctx, cScope, "read_task_artifact", manager.WorkArguments{TaskID: card.ID, FileID: toB}); err == nil {
			t.Fatal("C inherited B's attachment grant")
		}
		receipt, err := store.WorkTool(ctx, cScope, "get_card", manager.WorkArguments{TaskID: card.ID})
		check(err)
		info := string(receipt.(json.RawMessage))
		if strings.Contains(info, toB) {
			t.Fatal("C card receipt disclosed the previous grant")
		}
		var outputs int
		check(db.QueryRow(`SELECT count(*) FROM manager_task_card_artifacts WHERE task_id=$1`, card.ID).Scan(&outputs))
		if outputs != 0 {
			t.Fatal("handoff attachments counted as task deliverables")
		}
		if toC != "" {
			if !strings.Contains(info, toC) {
				t.Fatal("C card receipt missing its own grant")
			}
			readFile(cScope, toC, third)
		} else {
			var message string
			check(db.QueryRow(`SELECT text FROM manager_inputs WHERE id=$1`, last).Scan(&message))
			if strings.Contains(message, "handoff_attachments") {
				t.Fatal("text-only handoff inherited attachment")
			}
		}
	}
	if _, err := store.TaskSpaceHistoryTasks(ctx, cid, manager.TaskFilter{Limit: 10}); err == nil {
		t.Fatal("handoff assignment unexpectedly grants generic space history")
	}
	cfg, _, err := store.HarnessConfig(ctx, cid.EngineID, cid.SessionID, cid.AssignmentID, cid.Generation, last)
	check(err)
	if cfg.TaskID != card.ID || cfg.AgentID != c.ID || !cfg.CardEnabled {
		t.Fatalf("wrong recipient harness: %+v", cfg)
	}
	var handoffInput string
	check(db.QueryRow(`SELECT text FROM manager_inputs WHERE id=$1`, last).Scan(&handoffInput))
	if strings.Contains(handoffInput, `"requirements":`) || !strings.Contains(handoffInput, `"handoff_facts":`) {
		t.Fatalf("the handoff input must carry facts but not another requirements field: %s", handoffInput)
	}
	projected, err := m.GetTask(ctx, workspace, owner, card.ID)
	check(err)
	cReceipt, err := store.WorkTool(ctx, manager.WorkScope{Identity: cid.DelegationIdentity, InputID: last}, "get_card", manager.WorkArguments{TaskID: card.ID})
	check(err)
	for _, raw := range []json.RawMessage{json.RawMessage(cfg.CardContext), cReceipt.(json.RawMessage)} {
		var spec map[string]json.RawMessage
		check(json.Unmarshal(raw, &spec))
		var visibleRequirements string
		check(json.Unmarshal(spec["requirements"], &visibleRequirements))
		if !strings.Contains(visibleRequirements, requirement) {
			t.Fatalf("handoff lost original requirements: %s", visibleRequirements)
		}
		if trigger {
			if string(spec["task_space_id"]) != `"`+originSpace+`"` {
				t.Fatalf("trigger lost business Space: %s", spec["task_space_id"])
			}
		} else if _, exists := spec["task_space_id"]; exists {
			t.Fatal("model was given internal handoff Space")
		}
	}
	if trigger {
		if projected.TaskSpaceID == nil || *projected.TaskSpaceID != originSpace || projected.Source.Kind != "trigger" {
			t.Fatal("trigger task Web projection lost its origin")
		}
		page, err := m.ListTasks(ctx, workspace, owner, "", manager.TaskFilter{TaskSpace: originSpace, CardsOnly: true})
		check(err)
		if len(page.Items) != 1 || page.Items[0].TaskID != card.ID {
			t.Fatal("related card filter did not use business Space")
		}
	} else if projected.TaskSpaceID != nil {
		t.Fatal("Web task detail exposed internal handoff grouping")
	}
	cActive := manager.WorkScope{Identity: cid.DelegationIdentity, InputID: last}
	if withFiles {
		check(os.MkdirAll(project(third), 0700))
		check(os.WriteFile(filepath.Join(project(third), "finished.txt"), []byte("done"), 0600))
		published, err := store.WorkTool(ctx, cActive, "artifact_publish", manager.WorkArguments{Path: "finished.txt"})
		check(err)
		var attached bool
		check(db.QueryRow(`SELECT EXISTS(SELECT 1 FROM manager_task_card_artifacts WHERE task_id=$1 AND artifact_id=$2)`, card.ID, published.(manager.Artifact).ID).Scan(&attached))
		if !attached {
			t.Fatal("implicit task artifact was not attached to the current card")
		}
	}
	_, err = store.WorkTool(ctx, cActive, "finish_task", manager.WorkArguments{Result: "已按原要求核对完毕"})
	check(err)
	var cards, active, work int
	check(db.QueryRow(`SELECT (SELECT count(*) FROM manager_tasks WHERE card_title IS NOT NULL),
 (SELECT count(*) FROM manager_sessions WHERE task_id=$1 AND card_released_at IS NULL),(SELECT count(*) FROM manager_work_items)`, card.ID).Scan(&cards, &active, &work))
	wantCards := 1
	if otherCard.ID != "" {
		wantCards++
	}
	if cards != wantCards || active != 1 || work != 0 {
		t.Fatal(cards, active, work)
	}
	if _, err := store.Session(ctx, workspace, owner, third); err != nil {
		t.Fatalf("original authorized user lost the handoff execution: %v", err)
	}
	if trigger {
		endNoticeExecution(t, db, last)
		check(store.MaterializeTriggerNotifications(ctx))
		var status, content string
		check(db.QueryRow(`SELECT status,text FROM manager_trigger_notifications WHERE source_input_id=$1 AND conversation_id=$2`, last, noticeConversation).Scan(&status, &content))
		if status != "sent" || !strings.Contains(content, "public result") {
			t.Fatalf("wrong trigger handoff notice: %s %q", status, content)
		}
		var live bool
		reviewExec(t, db, "UPDATE manager_triggers SET version=version+1 WHERE id=$1", binding.ID)
		check(db.QueryRow("SELECT manager_input_admission_allowed($1)", last).Scan(&live))
		if !live {
			t.Fatal("ordinary trigger edit invalidated the already accepted recipient")
		}
		reviewExec(t, db, "UPDATE manager_triggers SET enabled=false WHERE id=$1", binding.ID)
		reviewExec(t, db, "UPDATE manager_triggers SET enabled=true WHERE id=$1", binding.ID)
		check(db.QueryRow("SELECT manager_input_admission_allowed($1)", last).Scan(&live))
		if live {
			t.Fatal("recipient retained trigger task rights after explicit trigger disable")
		}
	} else {
		reviewExec(t, db, `UPDATE manager_turns SET status='completed',finished_at=now(),result_summary='核对完毕' WHERE id=$1`, finalTurn)
		reviewExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, last)
		report, err := store.ReportTaskResult(ctx, manager.TaskResult{TurnID: finalTurn})
		check(err)
		var reportSession string
		if report.TargetInputID == nil {
			t.Fatalf("no report received by originating chat: %+v", report)
		}
		check(db.QueryRow(`SELECT session_id::text FROM manager_inputs WHERE id=$1`, *report.TargetInputID).Scan(&reportSession))
		if reportSession != originChat {
			t.Fatalf("handoff result reached %q instead of originating chat %q", reportSession, originChat)
		}
	}
	detail, err := store.Task(ctx, workspace, owner, card.ID)
	check(err)
	if detail.TaskID != card.ID || detail.Agent.ID != c.ID || detail.Card == nil || detail.Card.State != "delivered" {
		t.Fatalf("wrong original task card: %+v", detail)
	}
}

func assertUnifiedControlStopped(t *testing.T, store *managerrepo.Store, task, origin, current string) {
	t.Helper()
	var state string
	var originRevision, currentRevision int
	err := store.DB.QueryRow(`SELECT e.state,a.stop_revision,b.stop_revision FROM manager_tasks k JOIN manager_task_card_editions e ON e.task_id=k.id AND e.edition=k.card_edition JOIN manager_sessions a ON a.id=$2 JOIN manager_sessions b ON b.id=$3 WHERE k.id=$1`, task, origin, current).Scan(&state, &originRevision, &currentRevision)
	if err != nil || state != "stopped" || originRevision != 0 || currentRevision == 0 {
		t.Fatalf("stop target state=%s A=%d B=%d: %v", state, originRevision, currentRevision, err)
	}
}
