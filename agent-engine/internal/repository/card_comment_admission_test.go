package repository

import (
	"strings"
	"testing"
)

func TestClaimAppliesOnlyAdmittedWebCardComment(t *testing.T) {
	db, store, work := triggerFixture(t)
	ctx := t.Context()
	original, card, removed := fixtureID(71), fixtureID(72), fixtureID(73)
	badInput, goodInput := fixtureID(74), fixtureID(75)
	triggerInsert(t, db, original, 1, true, "user")
	claimExec(t, db, `UPDATE manager_inputs SET status='processed',finished_at=now() WHERE id=$1`, original)
	claimExec(t, db, `INSERT INTO manager_tasks(id,workspace_id,conversation_id,source_chat_session_id,source_chat_input_id,agent_id,card_title,planning_state)
 VALUES($1,$2,$3,$4,$5,$6,'review report','started')`, card, work.WorkspaceID, work.ConversationID, work.SessionID, original, work.AgentID)
	claimExec(t, db, `INSERT INTO manager_task_card_editions(task_id,edition,requirements) VALUES($1,1,'核对报表，不回滚')`, card)
	claimExec(t, db, `INSERT INTO platform_accounts(id,email,name) VALUES($1,'revoked@example.test','revoked maintainer')`, removed)
	claimExec(t, db, `INSERT INTO platform_members(workspace_id,user_id,role) VALUES($1,$2,'member')`, work.WorkspaceID, removed)
	claimExec(t, db, `INSERT INTO platform_agent_maintainers(workspace_id,agent_id,user_id,granted_by) VALUES($1,$2,$3,$4)`, work.WorkspaceID, work.AgentID, removed, fixtureID(2))
	add := func(input, comment, actor string, seq int, body string) {
		t.Helper()
		claimExec(t, db, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,admission_epoch,seq,text,trigger_agent_loop,source_kind,delivery_mode,focus_task_id,card_control_supplement)
 VALUES($1,$2,$3,$4,1,$5,$6,true,'system','queue',$7,true)`, input, work.WorkspaceID, work.SessionID, fixtureID(2), seq, body, card)
		claimExec(t, db, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition) VALUES($1,$2,1)`, input, card)
		claimExec(t, db, `INSERT INTO manager_task_card_comments(id,task_id,actor_id,request_key,body,queued_input_id,held_for_confirmation)
 VALUES($1,$2,$3,$4,$5,$6,false)`, comment, card, actor, input, body, input)
	}
	add(badInput, fixtureID(76), removed, 2, "旧维护者的未授权输入")
	add(goodInput, fixtureID(77), fixtureID(2), 3, "用周一的账单")
	claimExec(t, db, `DELETE FROM platform_agent_maintainers WHERE workspace_id=$1 AND agent_id=$2 AND user_id=$3`, work.WorkspaceID, work.AgentID, removed)
	var canComment, actorAllowed, canAdmit, restricted, goodAllowed bool
	if err := db.QueryRow(`SELECT manager_web_task_card_can_comment($1,$2),
 manager_input_actor_allowed($3),manager_input_admission_allowed($3),manager_human_chat_input_allowed($3),manager_input_admission_allowed($4)`, card, removed, badInput, goodInput).Scan(&canComment, &actorAllowed, &canAdmit, &restricted, &goodAllowed); err != nil {
		t.Fatal(err)
	}
	if canComment || actorAllowed || canAdmit || restricted || !goodAllowed {
		t.Fatalf("revoked actor policy: canComment=%t actorAllowed=%t canAdmit=%t restricted=%t goodAllowed=%t", canComment, actorAllowed, canAdmit, restricted, goodAllowed)
	}
	turn, err := store.Claim(ctx, work, fixtureID(78))
	if err != nil || turn == nil || turn.Input.ID != goodInput || strings.Contains(turn.Input.Text, "旧维护者") {
		t.Fatalf("claimed wrong input: %+v %v", turn, err)
	}
	var requirements, rejected string
	if err = db.QueryRow(`SELECT e.requirements,i.status FROM manager_task_card_editions e JOIN manager_inputs i ON i.id=$2 WHERE e.task_id=$1 AND e.edition=1`, card, badInput).Scan(&requirements, &rejected); err != nil {
		t.Fatal(err)
	}
	if requirements != "核对报表，不回滚\n用周一的账单" || rejected != "rejected" {
		t.Fatalf("wrong committed requirements or rejected status: %q %s", requirements, rejected)
	}
}
