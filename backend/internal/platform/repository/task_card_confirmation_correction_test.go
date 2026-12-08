package repository

import (
	"os"
	"strings"
	"testing"

	managerrepo "github.com/unrealm-ai/kikoteam/backend/internal/manager/repository"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestLegacyHumanCorrectionKeepsCardAndCancelsContinuation(t *testing.T) {
	db, sessions, _, w, owner, agent, _ := managerFixture(t)
	ctx := t.Context()
	conv, err := sessions.ResolveWebConversation(ctx, w, owner, agent)
	if err != nil {
		t.Fatal(err)
	}
	seed := func(key string, card bool) (string, string, string) {
		t.Helper()
		task, _, err := sessions.CreateSession(ctx, w, owner, key, manager.CreateSession{ConversationID: conv.ID, Mode: "task", Input: &struct {
			Text string `json:"text"`
		}{Text: "测试确认清理"}})
		if err != nil {
			t.Fatal(err)
		}
		var input string
		if err = db.QueryRow(`SELECT initial_input_id FROM manager_sessions WHERE id=$1`, task.ID).Scan(&input); err != nil {
			t.Fatal(err)
		}
		turn, id := manager.NewID(), manager.NewID()
		reviewExec(t, db, `INSERT INTO manager_turns(id,workspace_id,session_id,input_id,turn_no,assignment_id,generation,status,finished_at)
 VALUES($1,$2,$3,$4,1,$5,1,'completed',now())`, turn, w, task.ID, input, manager.NewID())
		reviewExec(t, db, `INSERT INTO manager_human_requests(id,workspace_id,agent_id,session_id,turn_id,input_id,authority_input_id,recipient,question,rules_version,stop_revision,state,fenced_at)
 VALUES($1,$2,$3,$4,$5,$6,$6,'{}','{"question":"测试确认","answer_type":"decision"}',1,0,'pending',now())`, id, w, agent, task.ID, turn, input)
		if card {
			bindSeededHumanTestRequest(t, db, id)
		} else {
			reviewExec(t, db, `UPDATE manager_inputs SET source_kind='human_confirmation',delivery_mode='queue',trigger_agent_loop=true,human_request_id=$2 WHERE id=$1`, input, id)
			reviewExec(t, db, `UPDATE manager_sessions SET required_actions=jsonb_build_array(jsonb_build_object('type','human_confirmation','request_id',$2::text),jsonb_build_object('type','work_item','request_id','preserve')) WHERE id=$1`, task.ID, id)
		}
		return task.ID, input, id
	}
	session, input, old := seed("legacy-correction", false)
	_, _, keep := seed("preserve-card-confirmation", true)
	// Execute the SQL selected by psql's explicit apply branch in the isolated
	// fixture schema. This deliberately uses the operation file, not a copy.
	raw, err := os.ReadFile("../../../../event-hub/database/corrections/remove-legacy-human-confirmations.sql")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(raw), "\n\\if :apply\n")
	if len(parts) != 3 {
		t.Fatal("correction script structure changed")
	}
	pre := parts[0][strings.Index(parts[0], "BEGIN;"):]
	action := strings.Replace(parts[1], "\n\\endif\n", "\n", 1) + strings.SplitN(parts[2], "\n\\else\n", 2)[0]
	sql := pre + "\n" + action
	for range 2 {
		if _, err = db.ExecContext(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	var remain, preserved, ended, gate bool
	if err = db.QueryRow(`SELECT EXISTS(SELECT FROM manager_human_requests WHERE id=$1),
 EXISTS(SELECT FROM manager_human_requests WHERE id=$2 AND card_task_id IS NOT NULL),
 EXISTS(SELECT FROM manager_inputs WHERE id=$3 AND status='canceled' AND human_request_id IS NULL AND NOT trigger_agent_loop),
 EXISTS(SELECT FROM manager_sessions WHERE id=$4 AND required_actions=jsonb_build_array(jsonb_build_object('type','work_item','request_id','preserve')))`, old, keep, input, session).Scan(&remain, &preserved, &ended, &gate); err != nil || remain || !preserved || !ended || !gate {
		t.Fatal(remain, preserved, ended, gate, err)
	}
	store := sessions.Store.(*managerrepo.Store)
	if _, err = store.AnswerHumanRequest(ctx, w, owner, old, manager.HumanAnswer{Version: 1, Decision: "approve"}); err == nil {
		t.Fatal("legacy callback accepted after removal")
	}
}
