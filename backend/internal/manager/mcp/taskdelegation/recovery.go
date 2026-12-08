package taskdelegation

import (
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/mcp/toolrecovery"
	manager "github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type recoveryHint = toolrecovery.Hint

type recoveryCatalog struct {
	get, list string
	report    bool
}

var legacyRecoveryCatalog = recoveryCatalog{get: "task_delegation_get_session", list: "task_delegation_list_sessions"}

func (a toolAccess) recoveryCatalog() recoveryCatalog {
	switch {
	case a.report:
		return recoveryCatalog{report: true}
	case a.taskCards:
		return recoveryCatalog{get: "task_card_get", list: "task_card_list"}
	case !a.current:
		return legacyRecoveryCatalog
	default:
		return recoveryCatalog{}
	}
}

func failedToolResult(op, code, message string, args manager.DelegationArgs, err error, catalog recoveryCatalog) map[string]any {
	result := map[string]any{"error": map[string]string{"code": code, "message": message}}
	if op == "reply_attach_files" || op == "select_artifacts_for_delivery" {
		var failure *manager.ArtifactSelectionError
		switch {
		case errors.As(err, &failure) && len(failure.Candidates) > 0:
			result["artifact_candidates"] = failure.Candidates
			result["recovery"] = &recoveryHint{Action: "retry_or_reply_text", Outcome: "not_applied", Instructions: "只在交付目标明确时，把以下候选中完整的 artifact_id 填入 {kind: \"artifact\", id: ...} 重试一次。否则继续文字回复，不声称文件已发送。"}
		case code == "artifact_forbidden" || code == "invalid_artifact_selection" || code == "resource_not_found":
			result["recovery"] = &recoveryHint{Action: "reply_text", Instructions: "没有可用于本次纠错的产物。继续文字回复，不猜 ID，不声称文件已发送。"}
		case code == "dependency_unavailable":
			result["recovery"] = &recoveryHint{Action: "reply_text", Outcome: "unknown", Instructions: "本次产物选择结果未确认。不要盲目重试或声称文件已发送，继续说明可确认的文字结果。"}
		}
	} else if hint := recoveryForTask(op, code, args, err, catalog); hint != nil {
		result["recovery"] = hint
	}
	return result
}

func recoveryForTask(op, code string, args manager.DelegationArgs, err error, catalog recoveryCatalog) *recoveryHint {
	switch op {
	case "create_session", "create_todo", "create_scheduled_task":
		return recoveryForCreation(op, code, catalog)
	case "work_item_get_current", "work_item_amend_requirements":
		return recoveryForWorkItem(op, code)
	}
	if op == "send_task_detail_link" && catalog.report && (code == "resource_not_found" || code == "invalid_argument" || code == "dependency_unavailable") {
		return &recoveryHint{Action: "reply_text", Instructions: "照常回告可确认的业务结果。链接发送未确认，不重发，不声称已发送。"}
	}
	if op != "supplement_task" && op != "stop_session" && op != "supplement_todo" && op != "cancel_todo" && op != "start_todo" && op != "get_session" && op != "send_task_detail_link" {
		return nil
	}
	if code == "resource_not_found" && op == "get_session" && manager.ValidID(args.TaskID) && args.TurnID != "" {
		return catalog.queryTask(args, "", "所查任务或执行轮次不可用。先去掉 turn_id 和 cursor 查这条任务，再按最新轮次核对；不要猜轮次。")
	}
	if code == "resource_not_found" || (code == "invalid_argument" && !manager.ValidID(args.TaskID)) {
		tool := catalog.list
		if op == "supplement_todo" || op == "cancel_todo" || op == "start_todo" {
			tool = "task_card_todo_list"
		}
		if tool == "" {
			return &recoveryHint{Action: "clarify", Instructions: "当前不能定位对应任务，请澄清；不猜编号。"}
		}
		return &recoveryHint{Action: "query", Tool: tool,
			Instructions: "仅查当前对话的对应记录，用列表每项的 task_id；多个匹配请用户确认，不猜最近一条。"}
	}
	if code == "task_not_started" {
		var canceled manager.CanceledTodoError
		if errors.As(err, &canceled) {
			return &recoveryHint{Action: "stop", Outcome: "not_applied", Instructions: "这是已取消且未启动的待办，不要补充、启动或再次停止。"}
		}
		if op == "supplement_task" {
			return catalog.queryTask(args, "not_applied", "这是未启动待办。先读取最新正文、planning_state 和 planning_version；仍未启动且用户明确要求修改正文时，用 task_card_todo_update 提交合并后的完整说明。")
		}
		if op == "stop_session" {
			return catalog.queryTask(args, "not_applied", "没有运行中的任务。先核实待办状态；仅在用户明确要取消这条待办时使用 task_card_todo_cancel，不能把停止自动当成取消。")
		}
	}
	switch code {
	case "task_detail_report_task_mismatch", "task_detail_already_sent", "task_detail_delivery_pending":
		return &recoveryHint{Action: "reply_text", Instructions: "照常回告本轮业务结果，不要再次尝试或声称本轮发送了任务详情链接。"}
	case "version_conflict", "session_revision_conflict":
		if op == "supplement_todo" {
			return catalog.queryTask(args, "not_applied", "读取该待办的最新完整正文和 planning_version。若仍未启动且本次变更尚未写入、无冲突，重新合并用户的变更后尝试一次；不能只换版本号覆盖。仅补附件时省略 instruction。")
		}
		return catalog.queryTask(args, "not_applied", "先核对最新状态与回执。普通任务由 Manager 重新读取 input_revision；待办使用查询返回的 planning_version。只在原要求仍适用、未写入且无冲突时尝试一次，不改变请求内容。")
	case "already_started", "task_already_started_or_canceled":
		return catalog.queryTask(args, "not_applied", "先确认是已启动还是已取消。不要再次修改待办；如需对已启动任务采取不同操作，须确认用户确实授权该操作。")
	case "delegation_input_changed", "access_revoked", "session_archived", "user_authorization_required":
		return &recoveryHint{Action: "stop", Instructions: "不要重试、换会话或改用其他工具绕过。说明当前操作无法继续。"}
	case "dependency_unavailable":
		if op != "get_session" {
			return catalog.queryTask(args, "unknown", "写入结果未确认。先查当前任务状态或输入回执，不能确认未写入时不要重发或新建任务；看不到回执不代表未写入。")
		}
	}
	return nil
}

func (catalog recoveryCatalog) queryTask(args manager.DelegationArgs, outcome, instructions string) *recoveryHint {
	if catalog.get == "" {
		return &recoveryHint{Action: "reply_text", Outcome: outcome, Instructions: "当前无法核对该任务。如实说明，不猜状态、不重试。"}
	}
	hint := &recoveryHint{Action: "query", Outcome: outcome, Tool: catalog.get, Instructions: instructions}
	if manager.ValidID(args.TaskID) {
		hint.Arguments = map[string]string{"task_id": args.TaskID}
	}
	return hint
}

func recoveryForCreation(op, code string, catalog recoveryCatalog) *recoveryHint {
	switch code {
	case "dependency_unavailable", "outcome_unknown":
		tool := catalog.list
		switch op {
		case "create_todo":
			tool = "task_card_todo_list"
		case "create_scheduled_task":
			tool = "task_card_schedule_list"
		}
		if tool == "" {
			return &recoveryHint{Action: "reply_text", Outcome: "unknown", Instructions: "创建结果尚未确认，当前也无法核对。如实说明，不重发或另建任务。"}
		}
		return &recoveryHint{Action: "query", Outcome: "unknown", Tool: tool,
			Instructions: "创建结果尚未确认。先在当前会话核对与本次请求相符的记录；没有匹配不等于未受理，同名或相似记录也不能证明是本次操作。无法确认时如实说明，不重发或另建任务。"}
	case "invalid_argument", "missing_instruction":
		return &recoveryHint{Action: "clarify", Outcome: "not_applied",
			Instructions: "本次请求未受理。核对用户明确要求；关键信息不明确时先澄清，不自行补全或另建任务。"}
	}
	return deniedWriteRecovery(code)
}

func recoveryForWorkItem(op, code string) *recoveryHint {
	if hint := deniedWriteRecovery(code); hint != nil {
		return hint
	}
	switch code {
	case "dependency_unavailable", "outcome_unknown":
		if op == "work_item_get_current" {
			return &recoveryHint{Action: "reply_text", Instructions: "暂时查不到事项，不等于事项不存在。不要猜测状态、版本或继续提交变更。"}
		}
		return &recoveryHint{Action: "query", Outcome: "unknown", Tool: "work_item_get_current",
			Instructions: "事项补充结果尚未确认。只用本次提交前已核实的同一 task_id 查最新补充回执；查不到不等于未写入。不能确认时如实说明，不重发、不改走普通补充或新建任务。"}
	case "work_version_changed", "work_amendment_basis_invalid":
		if op != "work_item_amend_requirements" {
			return nil
		}
		return &recoveryHint{Action: "query", Outcome: "not_applied", Tool: "work_item_get_current",
			Instructions: "只用已经核实的同一 task_id 重读事项和当前版本。不要自动替换依据后重发；核对原要求是否仍适用，冲突时先澄清。"}
	case "resource_not_found", "invalid_argument", "invalid_work_arguments":
		return &recoveryHint{Action: "clarify", Instructions: "核对当前会话内用户指的是哪个事项。找不到或有多个匹配时先澄清，不猜目标、不改走其他写入。"}
	case "work_amendment_closed", "work_receiver_unavailable", "work_amendment_source_unavailable", "idempotency_conflict":
		return &recoveryHint{Action: "stop", Outcome: "not_applied", Instructions: "本次补充未受理，不重试，不改走普通补充或新建任务。说明当前阻塞。"}
	}
	return nil
}

func deniedWriteRecovery(code string) *recoveryHint {
	switch code {
	case "unauthenticated", "permission_denied", "delegation_target_not_allowed", "delegation_input_changed", "access_revoked", "session_archived", "user_authorization_required", "agent_forbidden", "workspace_forbidden":
		return &recoveryHint{Action: "stop", Outcome: "not_applied", Instructions: "当前输入无权执行此操作。说明无法继续，不重试、换目标或使用其他工具绕过。"}
	}
	return nil
}
