package repository

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestWorkHandoffHistoryOrdersAndBoundsAuthorizedSummaries(t *testing.T) {
	f := newAmendmentConflictFixture(t)
	ctx := t.Context()
	var firstEmployee, profile string
	f.check(f.db.QueryRow(`SELECT a.target_agent_id,p.model_profile_id FROM manager_work_items w
 JOIN manager_work_assignments a ON a.id=w.current_assignment_id
 JOIN platform_agents p ON p.id=a.target_agent_id WHERE w.id=$1`, f.item).Scan(&firstEmployee, &profile))
	nextEmployee, err := (&service.AgentService{Store: NewAgentStore(f.db)}).Create(ctx, f.workspace, f.actor,
		service.AgentCreate{Name: "Second handoff employee", ModelProfileID: profile})
	f.check(err)
	for hop := 0; hop <= 10; hop++ {
		var session, input, target string
		var version int64
		f.check(f.db.QueryRow(`SELECT s.id,s.initial_input_id,a.target_agent_id,w.version
 FROM manager_work_items w JOIN manager_work_assignments a ON a.id=w.current_assignment_id
 JOIN manager_sessions s ON s.id=a.session_id WHERE w.id=$1`, f.item).Scan(&session, &input, &target, &version))
		if hop == 1 {
			// Legacy assignments can lack the boundary link while migration 73's
			// reconstructed events still identify the latest handoff.
			reviewExec(t, f.db, `UPDATE manager_work_assignments SET boundary_id=NULL WHERE session_id=$1`, session)
		}
		if hop == 10 {
			// An unrelated later event must not shift the currently authorized
			// assignment's boundary or make its own summary appear in history.
			reviewExec(t, f.db, `INSERT INTO manager_work_events(work_item_id,kind,summary) VALUES($1,'handoff','not preceding this assignment')`, f.item)
		}
		identity, turn := f.start(session, input, f.chat.EngineID)
		scope := manager.WorkScope{Identity: identity, InputID: input}
		item, err := f.store.WorkTool(ctx, scope, "get", manager.WorkArguments{})
		f.check(err)
		raw, err := json.Marshal(item)
		f.check(err)
		var result struct {
			Goal      string
			Criteria  string
			Summary   string
			History   []struct{ Kind, Summary string } `json:"handoff_history"`
			Truncated bool                             `json:"handoff_history_truncated"`
		}
		f.check(json.Unmarshal(raw, &result))
		if result.Goal != "Prelaunch checklist" || result.Criteria != "Check free disk space" || result.Summary != historySummary(hop) ||
			len(result.History) != min(hop, 8) || result.Truncated != (hop > 8) {
			t.Fatalf("hop %d: incorrect handoff view: %s", hop, raw)
		}
		for i, entry := range result.History {
			if entry.Kind != "handoff" || entry.Summary != historySummary(hop-len(result.History)+i) {
				t.Fatalf("hop %d: invalid order or summary: %v", hop, result.History)
			}
		}
		if strings.Contains(string(raw), `"files"`) {
			t.Fatal("historical summaries must not grant files", string(raw))
		}
		if hop == 10 {
			return
		}
		receiver := firstEmployee
		if target == firstEmployee {
			receiver = nextEmployee.ID
		}
		v, err := f.store.WorkTool(ctx, scope, "handoff", manager.WorkArguments{
			OperationID: fmt.Sprintf("history-hop-%d", hop+1), TargetEmployeeID: receiver,
			ExpectedVersion: version, Summary: historySummary(hop + 1),
		})
		f.check(err)
		b, err := json.Marshal(v)
		f.check(err)
		var receipt struct{ ID string }
		f.check(json.Unmarshal(b, &receipt))
		reviewFinishTurn(t, f.db, session, input, turn)
		reviewExec(t, f.db, `UPDATE manager_work_boundaries SET state='safe',fenced_at=now() WHERE id=$1`, receipt.ID)
		f.check(f.store.ReconcileWorkItems(ctx))
		if _, err := f.store.WorkTool(ctx, scope, "get", manager.WorkArguments{}); err == nil {
			t.Fatal("retired assignment still sees work history")
		}
	}
}

func historySummary(hop int) string {
	if hop == 0 {
		return "Prepare a checklist"
	}
	return fmt.Sprintf("Verified summary %d", hop)
}
