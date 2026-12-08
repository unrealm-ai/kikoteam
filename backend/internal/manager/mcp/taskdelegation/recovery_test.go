package taskdelegation

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func TestDelegationRecoveryUsesScopedReadBeforeWrite(t *testing.T) {
	const id = "123e4567-e89b-42d3-a456-426614174000"
	args := manager.DelegationArgs{TaskID: id}
	for _, tc := range []struct {
		op, code, action, tool, outcome, hintText string
	}{
		{"get_session", "resource_not_found", "query", "task_delegation_list_sessions", "", "列表每项的 task_id"},
		{"supplement_task", "task_not_started", "query", "task_delegation_get_session", "not_applied", "task_card_todo_update"},
		{"stop_session", "task_not_started", "query", "task_delegation_get_session", "not_applied", "不能把停止自动当成取消"},
		{"supplement_todo", "version_conflict", "query", "task_delegation_get_session", "not_applied", "planning_version"},
		{"supplement_task", "dependency_unavailable", "query", "task_delegation_get_session", "unknown", "不要重发"},
		{"stop_session", "dependency_unavailable", "query", "task_delegation_get_session", "unknown", "看不到回执不代表未写入"},
		{"cancel_todo", "already_started", "query", "task_delegation_get_session", "not_applied", "须确认用户确实授权"},
		{"stop_session", "access_revoked", "stop", "", "", "不要重试"},
	} {
		t.Run(tc.op+"/"+tc.code, func(t *testing.T) {
			hint := recoveryForTask(tc.op, tc.code, args, nil, legacyRecoveryCatalog)
			if hint == nil || hint.Action != tc.action || hint.Tool != tc.tool || hint.Outcome != tc.outcome || !strings.Contains(hint.Instructions, tc.hintText) {
				t.Fatalf("unexpected recovery: %#v", hint)
			}
			if hint.Tool == "task_delegation_get_session" && hint.Arguments["task_id"] != id {
				t.Fatal("expected exact lookup arguments")
			}
			if hint.Tool != "task_delegation_get_session" && len(hint.Arguments) != 0 {
				t.Fatal("unexpected arguments")
			}
		})
	}
}

func TestCanceledTodoRecoveryPreservesErrorAndDoesNotSuggestMutation(t *testing.T) {
	var err error = manager.CanceledTodoError{}
	var original *manager.Error
	if !errors.As(err, &original) || original.Code != "task_not_started" || original.Status != 409 {
		t.Fatalf("unexpected compatibility error: %v", err)
	}
	for _, op := range []string{"supplement_task", "stop_session"} {
		hint := recoveryForTask(op, original.Code, manager.DelegationArgs{}, err, legacyRecoveryCatalog)
		if hint == nil || hint.Action != "stop" || hint.Tool != "" {
			t.Fatalf("unexpected canceled todo recovery: %#v", hint)
		}
	}
}

func TestDelegationRecoveryOmitsUntrustedValuesAndUnrelatedTools(t *testing.T) {
	for _, op := range []string{"select_artifacts_for_delivery", "create_session", "create_todo"} {
		if hint := recoveryForTask(op, "resource_not_found", manager.DelegationArgs{}, nil, legacyRecoveryCatalog); hint != nil {
			t.Fatalf("%s: scope creep: %#v", op, hint)
		}
	}
	hint := recoveryForTask("supplement_task", "invalid_argument", manager.DelegationArgs{TaskID: "private-fake-id"}, nil, legacyRecoveryCatalog)
	payload, err := json.Marshal(hint)
	if err != nil || hint == nil || strings.Contains(string(payload), "private-fake-id") || hint.Tool != "task_delegation_list_sessions" {
		t.Fatalf("unexpected payload: %s, %v", payload, err)
	}
}

func TestArtifactRecoveryProjectsOnlyCurrentCandidates(t *testing.T) {
	const id = "123e4567-e89b-42d3-a456-426614174000"
	args := manager.DelegationArgs{ArtifactIDs: []string{"fake-or-foreign"}}
	failure := &manager.ArtifactSelectionError{
		Err:        manager.Fail("artifact_forbidden", 403, "产物不属于这次回复的候选清单"),
		Candidates: []manager.ArtifactSelectionCandidate{{ID: id, Name: "test.pdf"}},
	}
	got := failedToolResult("select_artifacts_for_delivery", "artifact_forbidden", failure.Error(), args, failure, legacyRecoveryCatalog)
	b, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(b), `"artifact_id":"`+id+`"`) ||
		!strings.Contains(string(b), `"action":"retry_or_reply_text"`) || strings.Contains(string(b), "fake-or-foreign") {
		t.Fatalf("unexpected artifact recovery: %s (%v)", b, err)
	}
	got = failedToolResult("select_artifacts_for_delivery", "dependency_unavailable", "unavailable", args, errors.New("database unavailable"), legacyRecoveryCatalog)
	if _, exists := got["artifact_candidates"]; exists || got["recovery"].(*recoveryHint).Outcome != "unknown" {
		t.Fatalf("operational error is not a safe candidate response: %#v", got)
	}
}

func TestMissingSpecificTurnRecoversWithTaskOnly(t *testing.T) {
	const id = "123e4567-e89b-42d3-a456-426614174000"
	hint := recoveryForTask("get_session", "resource_not_found", manager.DelegationArgs{TaskID: id, TurnID: id, Cursor: "old"}, nil, legacyRecoveryCatalog)
	if hint == nil || hint.Tool != "task_delegation_get_session" || len(hint.Arguments) != 1 || hint.Arguments["task_id"] != id {
		t.Fatalf("unexpected recovery: %#v", hint)
	}
}

func TestCreateAndWorkItemRecoveryNeverSuggestsAnotherWrite(t *testing.T) {
	for _, tc := range []struct {
		op, code, action, tool, outcome, text string
	}{
		{"create_session", "dependency_unavailable", "query", "task_delegation_list_sessions", "unknown", "没有匹配不等于未受理"},
		{"create_todo", "dependency_unavailable", "query", "task_card_todo_list", "unknown", "不重发"},
		{"create_scheduled_task", "dependency_unavailable", "query", "task_card_schedule_list", "unknown", "不重发"},
		{"create_session", "invalid_argument", "clarify", "", "not_applied", "关键信息不明确时先澄清"},
		{"create_session", "delegation_target_not_allowed", "stop", "", "not_applied", "不重试"},
		{"work_item_amend_requirements", "dependency_unavailable", "query", "work_item_get_current", "unknown", "已核实的同一 task_id"},
		{"work_item_amend_requirements", "work_version_changed", "query", "work_item_get_current", "not_applied", "不要自动替换"},
		{"work_item_amend_requirements", "work_amendment_closed", "stop", "", "not_applied", "不重试"},
		{"work_item_get_current", "resource_not_found", "clarify", "", "", "不猜目标"},
	} {
		t.Run(tc.op+"/"+tc.code, func(t *testing.T) {
			result := failedToolResult(tc.op, tc.code, "original message", manager.DelegationArgs{TaskID: "unverified-marker"}, nil, legacyRecoveryCatalog)
			hint, ok := result["recovery"].(*recoveryHint)
			if !ok || hint.Action != tc.action || hint.Outcome != tc.outcome || hint.Tool != tc.tool ||
				!strings.Contains(hint.Instructions, tc.text) || len(hint.Arguments) != 0 {
				t.Fatalf("unexpected recovery: %#v", result)
			}
			if original := result["error"].(map[string]string); original["code"] != tc.code || original["message"] != "original message" {
				t.Fatalf("error was replaced: %#v", result)
			}
		})
	}
}

func TestCurrentRecoveryDoesNotSuggestHiddenOrWrongResourceTools(t *testing.T) {
	const id = "123e4567-e89b-42d3-a456-426614174000"
	cards := toolAccess{chatAudience: chatAudience{current: true, taskCards: true}}.recoveryCatalog()
	noCards := toolAccess{chatAudience: chatAudience{current: true}}.recoveryCatalog()
	report := toolAccess{report: true, chatAudience: chatAudience{current: true, taskCards: true}}.recoveryCatalog()
	for _, tc := range []struct {
		name, op, code, action, tool string
		catalog                      recoveryCatalog
		carryTaskID                  bool
	}{
		{"ordinary card get", "send_task_detail_link", "dependency_unavailable", "query", "task_card_get", cards, true},
		{"ordinary card list", "send_task_detail_link", "resource_not_found", "query", "task_card_list", cards, false},
		{"todo before update", "supplement_todo", "version_conflict", "query", "task_card_get", cards, true},
		{"todo not in view", "start_todo", "resource_not_found", "query", "task_card_todo_list", cards, false},
		{"todo create unknown", "create_todo", "outcome_unknown", "query", "task_card_todo_list", cards, false},
		{"schedule create unknown", "create_scheduled_task", "outcome_unknown", "query", "task_card_schedule_list", cards, false},
		{"report link unknown", "send_task_detail_link", "dependency_unavailable", "reply_text", "", report, false},
		{"legacy lookup not exposed", "supplement_todo", "version_conflict", "reply_text", "", noCards, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hint := recoveryForTask(tc.op, tc.code, manager.DelegationArgs{TaskID: id}, nil, tc.catalog)
			if hint == nil || hint.Action != tc.action || hint.Tool != tc.tool {
				t.Fatalf("unexpected recovery: %#v", hint)
			}
			if got := hint.Arguments["task_id"]; tc.carryTaskID && got != id || !tc.carryTaskID && len(hint.Arguments) != 0 {
				t.Fatalf("unexpected recovery scope: %#v", hint.Arguments)
			}
		})
	}
}
