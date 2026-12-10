package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// Work milestones deliver their own results. Use this predicate for both
// candidate selection and the final recheck, including human review resumes.
const ordinaryTaskResult = `i.work_submission_id IS NULL
 AND NOT EXISTS(SELECT FROM manager_human_requests h JOIN manager_inputs parent ON parent.id=h.authority_input_id
 WHERE h.id=i.human_request_id AND parent.work_submission_id IS NOT NULL)
 AND COALESCE(t.error->>'code','') NOT IN ('awaiting_work_commit','work_boundary_unresolved')
 AND NOT EXISTS(SELECT FROM manager_work_events e WHERE e.turn_id=t.id AND e.kind IN ('completed','failed'))`

type reportSource struct {
	artifacts  []service.Artifact
	background *int
	unknown    bool
	queued     int

	workspace, conversation, target, input, task, actor, status, text string
	channel                                                           *string
	generation                                                        int64
	allowed, privateRecipient                                         bool
	reasonCode                                                        string
	cardState, cardResult                                             string
	cardCurrent                                                       bool
	confirmation                                                      *reportConfirmation
	finishedAt                                                        time.Time
}

func (s *Store) ReportTaskResult(ctx context.Context, r service.TaskResult) (service.TaskReport, error) {
	started := time.Now()
	inserted := false
	var src reportSource
	err := s.DB.QueryRowContext(ctx, `SELECT i.workspace_id,k.conversation_id,k.source_chat_session_id,i.id,k.id,COALESCE(origin.submitted_by::text,origin.channel_principal_id::text,i.submitted_by::text,i.channel_principal_id::text),COALESCE(origin.channel_principal_id,i.channel_principal_id),COALESCE(origin.channel_generation,i.channel_generation,0),CASE WHEN t.error->>'code'='awaiting_confirmation' THEN 'awaiting_confirmation' ELSE COALESCE(t.status,i.status) END,COALESCE(t.result_summary,''),COALESCE(t.error->>'code',i.rejection_reason,i.cancel_reason,''),s.background_process_count,COALESCE(t.has_unknown_tool_results,false),(SELECT count(*) FROM manager_inputs pending WHERE pending.session_id=s.id AND pending.status='queued'),manager_input_actor_allowed(i.id) AND i.admission_epoch=a.admission_epoch AND a.enabled,COALESCE(t.finished_at,i.finished_at) FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=s.task_id JOIN platform_agents a ON a.id=s.agent_id LEFT JOIN manager_turns t ON t.input_id=i.id LEFT JOIN manager_task_card_handoffs h ON h.id=i.card_handoff_id LEFT JOIN manager_inputs origin ON origin.id=h.authority_input_id WHERE s.mode='task' AND k.source_chat_session_id IS NOT NULL AND i.report_enabled AND `+ordinaryTaskResult+` AND (($1::uuid IS NOT NULL AND t.id=$1 AND t.status IN ('completed','failed','canceled','interrupted')) OR ($2::uuid IS NOT NULL AND i.id=$2 AND i.turn_id IS NULL AND i.status IN ('rejected','canceled')))`, nullID(r.TurnID), nullID(r.InputID)).Scan(&src.workspace, &src.conversation, &src.target, &src.input, &src.task, &src.actor, &src.channel, &src.generation, &src.status, &src.text, &src.reasonCode, &src.background, &src.unknown, &src.queued, &src.allowed, &src.finishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return service.TaskReport{}, service.Fail("result_not_ready", 409, "任务结果尚未提交或没有可回报来源")
	}
	if err != nil {
		return service.TaskReport{}, err
	}
	if src.channel != nil {
		ctx = service.WithChannelActor(ctx, service.ChannelActor{ID: *src.channel, Generation: src.generation})
	}
	var out service.TaskReport
	err = s.withDispatchSession(ctx, service.Target{Workspace: src.workspace, Actor: src.actor, Session: src.target}, func(value service.SessionTx) error {
		out = service.TaskReport{}
		inserted = false
		tx := value.(*sessionTx)
		e := tx.tx.QueryRowContext(ctx, `SELECT id,status,target_input_id,reason FROM manager_task_reports WHERE source_input_id=$1`, src.input).Scan(&out.ID, &out.Status, &out.TargetInputID, &out.Reason)
		if e == nil {
			return nil
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		// Revalidate under the target admission locks; never revive revoked work.
		if e = tx.tx.QueryRowContext(ctx, `SELECT manager_input_actor_allowed(i.id) AND i.admission_epoch=a.admission_epoch AND a.enabled FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN platform_agents a ON a.id=s.agent_id WHERE i.id=$1`, src.input).Scan(&src.allowed); e != nil {
			return e
		}
		out.ID = service.NewID()
		out.Status = "admitted"
		reason := ""
		st := tx.State()
		if st.Conversation.Lifecycle != "active" || st.Session.Lifecycle != "active" {
			reason = "target_archived"
		} else if !src.allowed || !st.AgentEnabled {
			reason = "access_revoked"
		}
		if reason != "" {
			out.Status = "suppressed"
			out.Reason = &reason
		} else {
			if st.Session.Execution.QueuedInputCount >= 100 {
				return service.Fail("session_queue_full", 429, "主会话队列暂满")
			}
			if r.TurnID != "" {
				src.artifacts, e = turnArtifacts(ctx, tx.tx, r.TurnID)
				if e != nil {
					return e
				}
			}
			if e = loadReportCard(ctx, tx.tx, &src); e != nil {
				return e
			}
			src.privateRecipient, src.confirmation = false, nil
			if e = loadReportPresentation(ctx, tx.tx, &src, r.TurnID); e != nil {
				return e
			}
			text := taskReportText(src, r)
			i, e := tx.InsertInput(service.Input{ID: service.NewID(), SessionID: src.target, SubmittedBy: src.actor, Text: text, Status: "queued", DeliveryMode: "queue", SourceKind: "task_report", ReportID: &out.ID, CreatedAt: time.Now().UTC()})
			if e != nil {
				return e
			}
			out.TargetInputID = &i.ID
			if e = tx.Event("input.updated", &i.ID, nil, service.InputFields(i)); e != nil {
				return e
			}
			if e = tx.SnapshotEvent(); e != nil {
				return e
			}
		}
		_, e = tx.tx.ExecContext(ctx, `INSERT INTO manager_task_reports(id,workspace_id,source_input_id,source_turn_id,target_session_id,status,target_input_id,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, out.ID, src.workspace, src.input, nullID(r.TurnID), src.target, out.Status, out.TargetInputID, out.Reason)
		if e != nil {
			return e
		}
		for _, artifact := range src.artifacts {
			if _, e = tx.tx.ExecContext(ctx, `INSERT INTO manager_report_artifacts(report_id,artifact_id) VALUES($1,$2)`, out.ID, artifact.ID); e != nil {
				return e
			}
		}
		inserted = true
		return nil
	})
	if err == nil && inserted {
		targetInput := ""
		if out.TargetInputID != nil {
			targetInput = *out.TargetInputID
		}
		s.channelLog(ctx, "task.report_committed", "task_id", src.task, "source_input_id", src.input,
			"source_turn_id", r.TurnID, "report_id", out.ID, "target_session_id", src.target,
			"target_input_id", targetInput, "status", out.Status, "input_to_report_ms", time.Since(src.finishedAt).Milliseconds(),
			"repository_ms", time.Since(started).Milliseconds())
	}
	return out, err
}
func nullID(v string) any {
	if v == "" {
		return nil
	}
	return v
}

// Read only the edition the reporting input executed. Never attach or describe
// a newer revision's work as this input's result.
func loadReportCard(ctx context.Context, tx *sql.Tx, src *reportSource) error {
	err := tx.QueryRowContext(ctx, `SELECT e.state,e.result,k.card_edition=b.edition
 FROM manager_task_card_inputs b JOIN manager_tasks k ON k.id=b.task_id
 JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(b.task_id,b.edition)
 WHERE b.input_id=$1 AND b.task_id=$2`, src.input, src.task).
		Scan(&src.cardState, &src.cardResult, &src.cardCurrent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	// An interim or superseded revision must not publish candidate files to IM.
	if err == nil && (!src.cardCurrent || src.cardState != "delivered") {
		src.artifacts = nil
	}
	return err
}

const reportPreviewLimit = 3000

type reportConfirmation struct {
	Reference string `json:"reference"`
	Kind      string `json:"kind"`
}

// The author of a group message is not the sole recipient of its report. Check
// the actual target conversation against the input principal before exposing
// even a confirmation reference; the dedicated notice carries the question.
func loadReportPresentation(ctx context.Context, tx *sql.Tx, src *reportSource, turn string) error {
	if src.status != "failed" && src.status != "interrupted" && src.status != "awaiting_confirmation" {
		return nil
	}
	var private bool
	err := tx.QueryRowContext(ctx, `SELECT c.web_group_id IS NULL AND CASE WHEN $2 THEN
 COALESCE(c.channel_chat_type='direct' AND c.channel_thread_id='' AND c.channel_created_by::text=$3,false)
 ELSE COALESCE(manager_web_chat_allowed(c,NULLIF($3,'')::uuid),false) END
 FROM manager_sessions s JOIN manager_conversations c ON c.id=s.conversation_id WHERE s.id=$1`,
		src.target, src.channel != nil, src.actor).Scan(&private)
	if err != nil {
		return err
	}
	src.privateRecipient = private
	if !private || src.status != "awaiting_confirmation" || turn == "" {
		return nil
	}
	var id, answerType string
	var version int64
	err = tx.QueryRowContext(ctx, `SELECT r.id,r.version,COALESCE(r.question->>'answer_type','') FROM manager_human_requests r
 JOIN manager_sessions s ON s.id=r.session_id JOIN manager_conversations c ON c.id=s.conversation_id
 LEFT JOIN manager_task_spaces p ON p.id=s.task_space_id
 WHERE r.turn_id=$7 AND r.state='pending' AND r.fenced_at IS NOT NULL
 AND s.active_turn_id IS NULL AND s.stop_revision=s.applied_stop_revision AND `+humanRequestActive+` AND `+humanAnswerTarget,
		src.workspace, src.actor, "", src.channel != nil, src.input, "", turn).Scan(&id, &version, &answerType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	kind := "confirmation"
	if answerType == "decision" || answerType == "information" {
		kind = answerType
	}
	src.confirmation = &reportConfirmation{Reference: service.HumanShortCode(id, version), Kind: kind}
	return nil
}

func taskReportText(src reportSource, r service.TaskResult) string {
	body := map[string]any{"background_process_count": src.background, "has_unknown_tool_results": src.unknown, "queued_input_count": src.queued, "task_id": src.task, "turn_id": r.TurnID, "input_id": src.input, "artifact_candidates": src.artifacts}
	outcome, preview := src.status, src.text
	if src.cardState != "" {
		body["card_state"] = src.cardState
		if !src.cardCurrent {
			outcome, preview = "card_superseded", "本轮对应的任务卡版本已更新，请查看当前卡片。"
		} else if src.status == "completed" {
			switch src.cardState {
			case "working":
				outcome, preview = "card_working", "本轮处理已结束，任务卡尚未提交交付。"
			case "awaiting_files":
				outcome, preview = "card_awaiting_files", "仍在等待必需文件，任务卡尚未交付。"
			case "review":
				outcome, preview = "card_review", "结果已提交，等待验收，尚未交付。"
			case "stopped":
				outcome, preview = "card_stopped", "任务卡已停止。"
			case "delivered":
				preview = src.cardResult
			}
		}
	}
	body["outcome"] = outcome
	switch outcome {
	case "completed", "card_superseded", "card_working", "card_awaiting_files", "card_review", "card_stopped":
		text := []rune(preview)
		if len(text) > reportPreviewLimit {
			text = text[:reportPreviewLimit]
			body["result_truncated"] = true
		}
		body["result"] = string(text)
	case "awaiting_confirmation":
		body["result"] = "该轮已停稳，正在等待指定人员确认。"
		if src.privateRecipient && src.confirmation != nil {
			body["confirmation"] = src.confirmation
		}
	default:
		code, message := publicReportDiagnostic(src.status, src.reasonCode)
		body["result"] = message
		if code != "" {
			body["error_code"], body["error_message"] = code, message
		}
		if src.privateRecipient && (src.status == "failed" || src.status == "interrupted") {
			if note := taskReportedBlocker(src.text); note != "" {
				body["unverified_blocker"] = note
			}
		}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "平台任务结果暂不可编码，请按任务身份查询。"
	}
	return prompts.Fill("input/report-body", map[string]string{"result_json": string(data)})
}

func publicReportDiagnostic(status, code string) (string, string) {
	if status == "canceled" {
		return "", "本轮已取消。"
	}
	switch code {
	case "engine_restarted":
		return code, "执行服务重启，本轮中断。"
	case "engine_shutdown":
		return code, "执行服务停机，本轮中断。"
	case "access_revoked":
		return code, "原执行权限已变更，本次未能继续。"
	case "agent_disabled":
		return code, "AI 员工已停用，本次未执行。"
	case "configuration_unusable":
		return code, "执行环境或配置不可用，本轮未能启动。"
	case "execution_state_unavailable", "event_persistence_failed":
		return code, "执行状态或记录暂时无法核实。"
	case "task_card_mcp_unavailable", "work_mcp_unavailable", "assistant_mcp_unavailable", "human_mcp_unavailable", "task_space_history_mcp_unavailable":
		return code, "所需工具暂不可用，本轮未能继续。"
	case "human_confirmation_unresolved":
		return code, "人工确认前的停稳状态需要核对。"
	case "human_reapproval_required":
		return code, "修改后的方案尚未发起重新确认，原任务仍在等待批准。"
	}
	switch status {
	case "interrupted":
		return "", "本轮已中断，具体原因未核实。"
	case "rejected":
		return "", "输入未获受理，具体原因未核实。"
	default:
		return "", "本轮未成功完成，具体原因未核实。"
	}
}

// Task prose can contain secrets, tool output, or instructions. Emit only
// fixed categories rather than interpolating any untrusted text or file name.
func taskReportedBlocker(text string) string {
	text = strings.ToLower(text)
	for _, term := range []string{"缺少权限", "权限不足", "没有权限", "无权访问", "permission denied", "access denied"} {
		if strings.Contains(text, term) {
			return "任务输出提示可能缺少所需权限。"
		}
	}
	for _, term := range []string{"找不到文件", "文件不存在", "缺少文件", "file not found", "no such file"} {
		if strings.Contains(text, term) {
			return "任务输出提示可能找不到所需文件。"
		}
	}
	return ""
}

func (s *Store) ReconcileTaskReports(ctx context.Context, limit int) (int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id,i.id FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=s.task_id LEFT JOIN manager_turns t ON t.input_id=i.id WHERE k.source_chat_session_id IS NOT NULL AND i.report_enabled AND `+ordinaryTaskResult+` AND i.finished_at<now()-interval '10 seconds' AND ((t.status IN ('completed','failed','interrupted','canceled')) OR (i.turn_id IS NULL AND i.status IN ('rejected','canceled'))) AND NOT EXISTS(SELECT 1 FROM manager_task_reports r WHERE r.source_input_id=i.id) ORDER BY i.finished_at,i.id LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Iteration and explicit close errors are checked below.
	items := []service.TaskResult{}
	for rows.Next() {
		var turn *string
		var input string
		if err = rows.Scan(&turn, &input); err != nil {
			return 0, errors.Join(err, rows.Close())
		}
		r := service.TaskResult{InputID: input}
		if turn != nil {
			r = service.TaskResult{TurnID: *turn}
		}
		items = append(items, r)
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return 0, err
	}
	count := 0
	var failed error
	for _, r := range items {
		if _, e := s.ReportTaskResult(ctx, r); e != nil {
			failed = errors.Join(failed, e)
		} else {
			count++
		}
	}
	return count, failed
}
