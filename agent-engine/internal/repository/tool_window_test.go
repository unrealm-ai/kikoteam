package repository

import (
	"errors"
	"testing"
)

func TestToolAdmissionClosesOnCommittedConfirmationWithoutWaitingForPi(t *testing.T) {
	db, store, work := triggerFixture(t)
	ctx := t.Context()
	root, id := fixtureID(20), fixtureID(31)
	triggerInsert(t, db, root, 1, true, "user")
	turn, err := store.Claim(ctx, work, id)
	if err != nil || turn == nil {
		t.Fatal(turn, err)
	}
	if err = store.ToolWindowOpen(ctx, work, turn.ID); err != nil {
		t.Fatalf("fresh turn must admit Runner tools: %v", err)
	}
	if err = store.ToolWindowOpen(ctx, work, fixtureID(99)); !errors.Is(err, ErrStale) {
		t.Fatalf("other turn admitted: %v", err)
	}
	claimExec(t, db, `INSERT INTO manager_human_requests(id,workspace_id,agent_id,session_id,turn_id,input_id,authority_input_id,recipient,rules_version,question,stop_revision,state)
 VALUES($1,$2,$3,$4,$5,$6,$6,'{}',1,'{}',0,'preparing')`, fixtureID(32), work.WorkspaceID, work.AgentID, work.SessionID, turn.ID, root)
	if err = store.ToolWindowOpen(ctx, work, turn.ID); !errors.Is(err, ErrStale) {
		t.Fatalf("post-intent call was admitted without a native fence: %v", err)
	}
}
