package humanconfirmation

import (
	"maps"
	"regexp"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/toolrecovery"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

const (
	submitTool  = "task_card_confirmation_answer"
	receiptTool = "task_card_confirmation_receipt"
	listTool    = "task_card_confirmation_list"
)

var recoveryOperationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func inputOperation(args any) operationArgs {
	switch a := args.(type) {
	case answerArgs:
		return a.operationArgs
	case operationArgs:
		return a
	default:
		return operationArgs{}
	}
}

func failedHumanResult(op, code, message string, args any) map[string]any {
	result := map[string]any{"error": map[string]string{"code": code, "message": message}}
	if hint := humanRecovery(op, code, inputOperation(args)); hint != nil {
		result["recovery"] = hint
	}
	return result
}

func humanRecovery(op, code string, args operationArgs) *toolrecovery.Hint {
	switch code {
	case "human_tool_forbidden", "permission_denied", "access_revoked", "unauthenticated", "human_task_scope_changed":
		return &toolrecovery.Hint{Action: "stop", Instructions: "当前确认不能继续。说明原因，不重试、代答或通过其他工具绕过。"}
	}
	if op != submitTool && op != receiptTool {
		return nil
	}
	switch code {
	case "dependency_unavailable", "outcome_unknown":
		return unknownHumanRecovery(op, args)
	case "human_request_changed", "human_answer_conflict", "human_request_unavailable", "human_operation_conflict", "resource_not_found":
		hint := &toolrecovery.Hint{Action: "query", Tool: listTool,
			Instructions: "先查询当前用户可见的确认单及其版本和状态，再核对真实回复。找不到不表示该确认不存在；不要猜测或自动重提。"}
		if service.ValidID(args.RequestID) {
			hint.Arguments = map[string]string{"request_id": args.RequestID}
		}
		return hint
	case "human_request_ambiguous", "human_request_mismatch", "human_evidence_invalid", "human_clarification_invalid":
		return &toolrecovery.Hint{Action: "clarify",
			Instructions: "确认用户指哪一项以及实际答复内容；不要按顺序、最近记录或猜测提交。"}
	}
	return nil
}

func unknownHumanRecovery(op string, args operationArgs) *toolrecovery.Hint {
	hint := &toolrecovery.Hint{Action: "reply_text", Outcome: "unknown",
		Instructions: "仍无法确认这次答复是否已记录。无回执不等于未受理；如实说明，不重发、不换标识、不声称已续跑。"}
	if op == submitTool && service.ValidID(args.RequestID) && recoveryOperationID.MatchString(args.OperationID) {
		hint.Action, hint.Tool = "query", receiptTool
		hint.Arguments = map[string]string{"request_id": args.RequestID, "operation_id": args.OperationID}
		hint.Instructions = "用原确认单和本条消息内的原 operation_id 查回执；结果未知时不要重发、换标识或声称已续跑。"
	}
	return hint
}

// Existing receipt fields, including nextAction and continuation, remain
// authoritative. Only enrich the two observed unresolved receipt shapes.
func enrichHumanReceipt(op string, out any, args any) any {
	if op != submitTool && op != receiptTool {
		return out
	}
	receipt, ok := out.(map[string]any)
	if !ok {
		return out
	}
	var hint *toolrecovery.Hint
	switch receipt["state"] {
	case "unknown":
		hint = unknownHumanRecovery(receiptTool, operationArgs{})
	case "not_recorded":
		reason, _ := receipt["reason"].(string)
		hint = humanRecovery(submitTool, reason, inputOperation(args))
		if hint != nil {
			hint.Outcome = "not_applied"
		}
	}
	if hint == nil {
		return out
	}
	projected := maps.Clone(receipt)
	projected["recovery"] = hint
	return projected
}
