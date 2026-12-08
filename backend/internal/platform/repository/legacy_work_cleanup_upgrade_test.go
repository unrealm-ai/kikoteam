package repository

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestLegacyWorkCleanupUpgradePreservesOrdinaryTasksAndCardConfirmations(t *testing.T) {
	const before = "000134_task_card_handoffs.sql"
	db, models, w, owner := modelFixtureThrough(t, before)
	ctx := t.Context()
	model := saveTestModel(t, models, w, owner)
	employees := &service.AgentService{Store: NewAgentStore(db)}
	a, err := employees.Create(ctx, w, owner, service.AgentCreate{Name: "Old employee", ModelProfileID: model.ID})
	if err != nil {
		t.Fatal(err)
	}
	b, err := employees.Create(ctx, w, owner, service.AgentCreate{Name: "Old assignee", ModelProfileID: model.ID})
	if err != nil {
		t.Fatal(err)
	}
	store := &managerrepo.Store{DB: db}
	s := &manager.Service{Store: store, CursorSecret: []byte(strings.Repeat("s", 32))}
	conv, err := s.ResolveWebConversation(ctx, w, owner, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	newTask := func(key string) (manager.Session, string, string) {
		t.Helper()
		task, _, err := s.CreateSession(ctx, w, owner, key, manager.CreateSession{ConversationID: conv.ID, Mode: "task",
			Input: &struct {
				Text string `json:"text"`
			}{Text: key}})
		if err != nil {
			t.Fatal(err)
		}
		var input string
		if err = db.QueryRowContext(ctx, "SELECT initial_input_id FROM manager_sessions WHERE id=$1", task.ID).Scan(&input); err != nil {
			t.Fatal(err)
		}
		turn := manager.NewID()
		reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status,finished_at)
 VALUES($1,$2,$3,$4,1,$5,1,'completed',now())`, turn, w, task.ID, input, manager.NewID())
		return task, input, turn
	}
	root, origin, rootTurn := newTask("old-work-root")
	ordinary, ordinaryInput, _ := newTask("old-ordinary-background-task")
	card, cardInput, cardTurn := newTask("current-card-confirmation")
	space, legacyItem, handoff, assignee, assigneeTask, assignment, assignmentInput := manager.NewID(), manager.NewID(), manager.NewID(), manager.NewID(), manager.NewID(), manager.NewID(), manager.NewID()
	reviewExec(t, db, `INSERT INTO manager_task_spaces(id,workspace_id,business_key,created_by)VALUES($1,$2,'legacy-work-test',$3)`, space, w, owner)
	reviewExec(t, db, `INSERT INTO manager_tasks(id,workspace_id,agent_id,task_space_id)VALUES($1,$2,$3,$4)`, assigneeTask, w, b.ID, space)
	reviewExec(t, db, `INSERT INTO manager_sessions(id,workspace_id,agent_id,task_id,task_space_id,task_space_agent_epoch,created_by,mode,title,configuration,last_input_seq)
 VALUES($1,$2,$3,$4,$5,1,$6,'task','Legacy execution','{}',1)`, assignee, w, b.ID, assigneeTask, space, owner)
	reviewExec(t, db, `INSERT INTO manager_work_items(id,workspace_id,root_session_id,root_turn_id,authority_input_id,root_stop_revision,task_space_id,title,goal,criteria,status)
 VALUES($1,$2,$3,$4,$5,0,$6,'Legacy item','Old work','Old criteria','working')`, legacyItem, w, root.ID, rootTurn, origin, space)
	reviewExec(t, db, `INSERT INTO manager_work_boundaries(id,session_id,turn_id,input_id,stop_revision,operation_id,kind,work_item_id,payload,state,fenced_at)
 VALUES($1,$2,$3,$4,0,'old-handoff','handoff',$5,'{}','committed',now())`, handoff, root.ID, rootTurn, origin, legacyItem)
	reviewExec(t, db, `INSERT INTO manager_work_assignments(id,work_item_id,source_agent_id,target_agent_id,session_id,summary,boundary_id)
 VALUES($1,$2,$3,$4,$5,'old assignment',$6)`, assignment, legacyItem, a.ID, b.ID, assignee, handoff)
	reviewExec(t, db, `INSERT INTO manager_inputs(id,workspace_id,session_id,work_assignment_id,admission_epoch,seq,text,delivery_mode,source_kind)
 VALUES($1,$2,$3,$4,1,1,'Unprocessed legacy handoff','queue','work_item_assignment')`, assignmentInput, w, assignee, assignment)
	reviewExec(t, db, `UPDATE manager_sessions SET initial_input_id=$2 WHERE id=$1`, assignee, assignmentInput)
	reviewExec(t, db, `UPDATE manager_work_items SET current_assignment_id=$2 WHERE id=$1`, legacyItem, assignment)
	reviewExec(t, db, `INSERT INTO manager_work_events(work_item_id,kind)VALUES($1,'handoff')`, legacyItem)

	oldConfirmation, preservedCardConfirmation := manager.NewID(), manager.NewID()
	newConfirmation := func(id, session, turn, input string) {
		t.Helper()
		reviewExec(t, db, `INSERT INTO manager_human_requests(id,workspace_id,agent_id,session_id,turn_id,input_id,authority_input_id,recipient,question,rules_version,stop_revision,state,fenced_at)
 VALUES($1,$2,$3,$4,$5,$6,$6,'{}','{"question":"Test","answer_type":"decision"}',1,0,'pending',now())`, id, w, a.ID, session, turn, input)
	}
	newConfirmation(oldConfirmation, root.ID, rootTurn, origin)
	newConfirmation(preservedCardConfirmation, card.ID, cardTurn, cardInput)
	bindSeededHumanTestRequest(t, db, preservedCardConfirmation)
	reviewExec(t, db, `UPDATE manager_sessions SET required_actions=jsonb_build_array(
 jsonb_build_object('type','work_item','request_id',$2::text),jsonb_build_object('type','human_confirmation','request_id',$3::text))
 WHERE id=$1`, root.ID, handoff, oldConfirmation)
	reviewExec(t, db, `UPDATE manager_inputs SET source_kind='human_confirmation',human_request_id=$2,delivery_mode='queue' WHERE id=$1`, origin, oldConfirmation)

	sqlText := readLegacyCleanupMigration(t)
	reviewExec(t, db, `UPDATE manager_turns SET has_unknown_tool_results=true WHERE id=$1`, rootTurn)
	if err = runLegacyCleanupMigration(ctx, db, sqlText); err == nil || !strings.Contains(err.Error(), "has not settled") {
		t.Fatalf("unknown external work must block cleanup: %v", err)
	}
	var items, confirmations int
	if err = db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM manager_work_items),(SELECT count(*) FROM manager_human_requests)`).Scan(&items, &confirmations); err != nil || items != 1 || confirmations != 2 {
		t.Fatalf("blocked migration did not preserve history: work=%d confirmations=%d %v", items, confirmations, err)
	}
	reviewExec(t, db, `UPDATE manager_turns SET has_unknown_tool_results=false WHERE id=$1`, rootTurn)
	for range 2 {
		if err = runLegacyCleanupMigration(ctx, db, sqlText); err != nil {
			t.Fatal(err)
		}
	}
	var workGone, confirmed, oldContinues, rootHistory, retired bool
	err = db.QueryRowContext(ctx, `SELECT
 (NOT EXISTS(SELECT FROM manager_work_items) AND NOT EXISTS(SELECT FROM manager_work_assignments)
  AND NOT EXISTS(SELECT FROM manager_work_boundaries) AND NOT EXISTS(SELECT FROM manager_work_events)),
 (EXISTS(SELECT FROM manager_human_requests WHERE id=$1 AND card_task_id IS NOT NULL)
  AND NOT EXISTS(SELECT FROM manager_human_requests WHERE id=$2)),
 EXISTS(SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=$3 AND s.id=$4
  AND s.lifecycle='active' AND i.trigger_agent_loop AND i.status='queued' AND manager_input_admission_allowed(i.id)),
 EXISTS(SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_turns t ON t.input_id=i.id
  WHERE i.id=$5 AND t.id=$6 AND s.lifecycle='active' AND s.required_actions='[]' AND NOT i.trigger_agent_loop
   AND i.status='canceled' AND i.human_request_id IS NULL),
 EXISTS(SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=$7
  AND s.lifecycle='archived' AND i.retired_legacy_work AND i.work_assignment_id IS NULL
  AND NOT i.trigger_agent_loop AND NOT i.report_enabled AND i.status='canceled')`,
		preservedCardConfirmation, oldConfirmation, ordinaryInput, ordinary.ID, origin, rootTurn, assignmentInput).
		Scan(&workGone, &confirmed, &oldContinues, &rootHistory, &retired)
	if err != nil || !workGone || !confirmed || !oldContinues || !rootHistory || !retired {
		t.Fatalf("cleanup mismatch: workGone=%v confirmed=%v ordinary=%v rootHistory=%v retired=%v %v", workGone, confirmed, oldContinues, rootHistory, retired, err)
	}
}

func readLegacyCleanupMigration(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../../event-hub/database/postgres/migrations/000135_legacy_work_cleanup.sql")
	if err != nil {
		t.Fatal(err)
	}
	return strings.SplitN(string(raw), "-- +goose Down", 2)[0]
}

func runLegacyCleanupMigration(ctx context.Context, db *sql.DB, text string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, text); err != nil {
		return err
	}
	return tx.Commit()
}
