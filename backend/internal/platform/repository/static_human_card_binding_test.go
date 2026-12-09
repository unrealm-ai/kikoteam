package repository

import (
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

func TestCurrentCardBindingForHumanTransitions(t *testing.T) {
	t.Run("handoff", func(t *testing.T) {
		st, _, workspace, actor, agent, trigger, credential := triggerFixture(t)
		ctx := t.Context()
		var profile string
		if err := st.DB.QueryRowContext(ctx, "SELECT model_profile_id FROM platform_agents WHERE id=$1", agent).Scan(&profile); err != nil {
			t.Fatal(err)
		}
		receiver, err := (&service.AgentService{Store: NewAgentStore(st.DB)}).Create(ctx, workspace, actor, service.AgentCreate{Name: "交接收件人", ModelProfileID: profile})
		if err != nil {
			t.Fatal(err)
		}
		card, err := signedTrigger(t, st, trigger, credential, manager.TriggerCommand{
			Version: 1, EventID: "current-handoff", Action: "create_task", Description: "核对本任务",
		})
		if err != nil {
			t.Fatal(err)
		}
		other, err := signedTrigger(t, st, trigger, credential, manager.TriggerCommand{
			Version: 1, EventID: "other-handoff", Action: "create_task", Description: "不相关的任务",
		})
		if err != nil {
			t.Fatal(err)
		}
		active, _ := startHistoryTestTask(t, st, workspace, card.SessionID, card.InputID)
		scope := manager.HumanRuntimeScope{Identity: active.DelegationIdentity, InputID: active.InputID}
		if _, err := st.CardHandoffTool(ctx, scope, "card_handoff_candidates", manager.WorkArguments{TaskID: other.TaskID}); err == nil {
			t.Fatal("task could list candidates for a different card")
		}
		candidates, err := st.CardHandoffTool(ctx, scope, "card_handoff_candidates", manager.WorkArguments{})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, candidate := range candidates.(map[string]any)["items"].([]map[string]string) {
			found = found || candidate["id"] == receiver.ID
		}
		if !found {
			t.Fatalf("expected recipient for the bound card: %v", candidates)
		}
		args := manager.WorkArguments{TargetEmployeeID: receiver.ID, Summary: "已核对原始数据", OperationID: "handoff-canonical"}
		bad := args
		bad.TaskID = other.TaskID
		if _, err = st.CardHandoffTool(ctx, scope, "card_handoff_prepare", bad); err == nil {
			t.Fatal("task could hand off another card")
		}
		first, err := st.CardHandoffTool(ctx, scope, "card_handoff_prepare", args)
		if err != nil {
			t.Fatal(err)
		}
		receipt := first.(map[string]string)
		if receipt["task_id"] != card.TaskID || receipt["id"] == "" {
			t.Fatalf("handoff bound to the wrong card: %v", receipt)
		}
		replayed, err := st.CardHandoffTool(ctx, scope, "card_handoff_prepare", args)
		if err != nil || replayed.(map[string]string)["id"] != receipt["id"] {
			t.Fatalf("same implicit card did not replay: %v %v", replayed, err)
		}
	})
	t.Run("confirmation-replacement", func(t *testing.T) {
		st, _, workspace, actor, agent, trigger, credential := triggerFixture(t)
		ctx := t.Context()
		rules, err := st.HumanRecipients(ctx, workspace, actor, agent, &manager.HumanRecipients{Version: 1, Recipients: []manager.HumanRecipient{{
			Ref: service.SelectionRef{Provider: "web", Kind: "user", WorkspaceID: workspace, AgentID: agent, ExternalID: actor}, Scope: "复核", IsDefault: true,
		}}})
		if err != nil {
			t.Fatal(err)
		}
		card, err := signedTrigger(t, st, trigger, credential, manager.TriggerCommand{
			Version: 1, EventID: "current-review", Action: "create_task", Description: "核对本任务",
		})
		if err != nil {
			t.Fatal(err)
		}
		other, err := signedTrigger(t, st, trigger, credential, manager.TriggerCommand{
			Version: 1, EventID: "other-review", Action: "create_task", Description: "不相关的任务",
		})
		if err != nil {
			t.Fatal(err)
		}
		active, _ := startHistoryTestTask(t, st, workspace, card.SessionID, card.InputID)
		scope := manager.HumanRuntimeScope{Identity: active.DelegationIdentity, InputID: active.InputID}
		approval := true
		question := manager.HumanQuestion{
			CandidateID: rules.Recipients[0].ID, RulesVersion: rules.Version, DecisionRequired: &approval,
			Goal: "是否提交？", Background: "已核对", KnownFacts: []manager.HumanFact{}, ProposedAction: "提交报表",
			ImpactScope: "测试报表", IfNotConfirmed: "不提交",
		}
		raw, err := st.HumanTaskTool(ctx, scope, "request", "", &question)
		if err != nil {
			t.Fatal(err)
		}
		old := raw.(manager.HumanRequest)
		reviewExec(t, st.DB, `UPDATE manager_human_requests SET state='pending',fenced_at=now() WHERE id=$1`, old.ID)
		question.TaskID = ""
		question.Goal = "是否提交修订版？"
		bad := question
		bad.TaskID = other.TaskID
		if _, err = st.ReplaceCardConfirmation(ctx, scope, old.ID, old.Version, &bad); err == nil {
			t.Fatal("task could replace a confirmation for another card")
		}
		newRaw, err := st.ReplaceCardConfirmation(ctx, scope, old.ID, old.Version, &question)
		if err != nil {
			t.Fatal(err)
		}
		next := newRaw.(manager.HumanRequest)
		if next.Question.TaskID != card.TaskID || next.ID == old.ID {
			t.Fatalf("replacement did not bind trusted execution card: %+v", next)
		}
		question.TaskID = ""
		replayed, err := st.ReplaceCardConfirmation(ctx, scope, old.ID, old.Version, &question)
		if err != nil || replayed.(manager.HumanRequest).ID != next.ID {
			t.Fatalf("same implicit card did not replay: %v %v", replayed, err)
		}
	})
}
