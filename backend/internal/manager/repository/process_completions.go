package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

type processCompletionOrigin struct {
	session, workspace, conversation, input, status string
	card                                            cardBinding
}

// AcceptProcessCompletions acknowledges only durable admissions or permanent
// drops. A denied lease or database failure must never consume Runner events.
func (s *Store) AcceptProcessCompletions(ctx context.Context, session string, batch service.ProcessCompletionBatch) ([]string, error) {
	if err := batch.Validate(session); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // Commit decides success.
	var current string
	err = tx.QueryRowContext(ctx, `SELECT id FROM manager_sessions
 WHERE id=$1 AND engine_id=$2 AND assignment_id=$3 AND generation=$4 FOR UPDATE`, session, batch.EngineID, batch.AssignmentID, batch.Generation).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.Fail("stale_assignment", 409, "执行分配已变更")
	}
	if err != nil {
		return nil, err
	}
	acked := make([]string, 0, len(batch.Completions))
	for _, completion := range batch.Completions {
		ok, err := acceptProcessCompletion(ctx, tx, current, completion)
		if err != nil {
			return nil, err
		}
		if ok {
			acked = append(acked, completion.ProcessID)
		}
	}
	return acked, tx.Commit()
}

func acceptProcessCompletion(ctx context.Context, tx *sql.Tx, session string, c service.ProcessCompletion) (bool, error) {
	src := processCompletionOrigin{session: session}
	var known bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_process_completions WHERE session_id=$1 AND process_id=$2)`, session, c.ProcessID).Scan(&known)
	if err != nil || known {
		return known, err
	}
	err = tx.QueryRowContext(ctx, `SELECT s.workspace_id,COALESCE(s.conversation_id::text,''),i.id,t.status
 FROM manager_turns t JOIN manager_sessions s ON s.id=t.session_id JOIN manager_inputs i ON i.id=t.input_id
 JOIN platform_agents a ON a.id=s.agent_id
 LEFT JOIN manager_conversations co ON co.id=s.conversation_id LEFT JOIN manager_task_spaces p ON p.id=s.task_space_id
 WHERE t.id=$1 AND s.id=$2 AND s.lifecycle='active' AND s.card_released_at IS NULL AND COALESCE(co.lifecycle,p.lifecycle)='active'
 AND i.seq>s.stop_input_seq AND s.stop_revision=s.applied_stop_revision
 AND a.enabled AND a.admission_epoch=i.admission_epoch AND manager_input_actor_allowed(i.id)
 AND i.work_assignment_id IS NULL AND i.notification_id IS NULL AND NOT i.retired_legacy_work
 AND NOT EXISTS(SELECT FROM manager_human_requests h WHERE h.id=i.human_request_id AND h.state='revised')
 AND (s.mode='task' OR `+cardChatExecutionInput+`)`, c.OriginTurnID, session).Scan(&src.workspace, &src.conversation, &src.input, &src.status)
	if errors.Is(err, sql.ErrNoRows) {
		return true, discardProcessCompletion(ctx, tx, session, c) // Missing, revoked, or stopped origin.
	}
	if err != nil {
		return false, err
	}
	if src.status == "running" || src.status == "stopping" {
		return false, nil // The origin still has its ordinary reply/tools.
	}
	if src.status == "canceled" {
		return true, discardProcessCompletion(ctx, tx, session, c)
	}
	keep, wait, err := bindProcessCompletionCard(ctx, tx, &src)
	if err != nil || wait {
		return false, err
	}
	if !keep {
		return true, discardProcessCompletion(ctx, tx, session, c)
	}
	return true, queueProcessCompletion(ctx, tx, src, c)
}

// Remember a dropped receipt when its origin exists. If the response is lost
// while a channel grant is later restored, the old command must not wake.
func discardProcessCompletion(ctx context.Context, tx *sql.Tx, session string, c service.ProcessCompletion) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO manager_process_completions(workspace_id,session_id,process_id,origin_turn_id)
 SELECT t.workspace_id,t.session_id,$3,t.id FROM manager_turns t WHERE t.session_id=$1 AND t.id=$2`,
		session, c.OriginTurnID, c.ProcessID)
	return err
}

// Existing turn-to-card bindings are the only anchor. Ambiguous multi-card
// inputs are not reassigned to the latest card. Hold the original card lock
// until enqueue so handoff and confirmation decisions have one order.
func bindProcessCompletionCard(ctx context.Context, tx *sql.Tx, src *processCompletionOrigin) (keep, wait bool, err error) {
	var ambiguous bool
	err = tx.QueryRowContext(ctx, `WITH matched AS (
 SELECT b.task_id,b.edition FROM manager_task_card_inputs b JOIN manager_inputs i ON b.input_id=i.id
 JOIN manager_sessions s ON s.id=i.session_id
 WHERE i.id=$1 AND (COALESCE(s.task_id,i.focus_task_id) IS NULL OR b.task_id=COALESCE(s.task_id,i.focus_task_id))
 ), candidate AS (SELECT * FROM matched ORDER BY task_id LIMIT 1)
 SELECT COALESCE((SELECT task_id::text FROM candidate),''),COALESCE((SELECT edition FROM candidate),0),
 (SELECT count(*)>1 FROM matched) OR (NOT EXISTS(SELECT FROM candidate) AND
  EXISTS(SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=COALESCE(s.task_id,i.focus_task_id)
  WHERE i.id=$1 AND k.card_title IS NOT NULL))`, src.input).Scan(&src.card.ID, &src.card.Edition, &ambiguous)
	if err != nil || ambiguous {
		return false, false, err
	}
	if src.card.ID == "" {
		return true, false, nil
	}
	var current, valid bool
	err = tx.QueryRowContext(ctx, `SELECT k.card_edition=$2 AND ed.state IN ('working','awaiting_files','review'),
 COALESCE(ex.id,k.source_chat_session_id) IS NOT DISTINCT FROM $3::uuid
 FROM manager_tasks k JOIN manager_task_card_editions ed ON (ed.task_id,ed.edition)=(k.id,$2)
 LEFT JOIN manager_sessions ex ON ex.task_id=k.id AND ex.card_released_at IS NULL
 WHERE k.id=$1 FOR UPDATE OF k`, src.card.ID, src.card.Edition, src.session).Scan(&current, &valid)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil || !current || !valid {
		return false, false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_task_card_handoffs WHERE task_id=$1 AND state IN ('preparing','safe'))
 OR EXISTS(SELECT FROM manager_human_requests h WHERE h.card_task_id=$1 AND h.card_gate_released_at IS NULL
 AND (h.state IN ('preparing','pending','blocked','revised') OR (h.state='approved' AND EXISTS(
 SELECT FROM manager_inputs q WHERE q.id=h.resume_input_id AND q.status IN ('queued','started')))))`, src.card.ID).Scan(&wait)
	return true, wait, err
}

func queueProcessCompletion(ctx context.Context, tx *sql.Tx, src processCompletionOrigin, c service.ProcessCompletion) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO manager_process_completions(workspace_id,session_id,process_id,origin_turn_id,reply_origin_input_id)
 SELECT $1,$2,$3,$4,CASE WHEN s.mode='chat' AND `+ordinaryChatInput+` THEN i.id ELSE prev.reply_origin_input_id END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 LEFT JOIN manager_process_completions prev ON (prev.session_id,prev.process_id)=(i.session_id,i.process_completion_id)
 WHERE i.id=$5`, src.workspace, src.session, c.ProcessID, c.OriginTurnID, src.input)
	if err != nil {
		return err
	}
	var seq int64
	err = tx.QueryRowContext(ctx, "UPDATE manager_sessions SET last_input_seq=last_input_seq+1 WHERE id=$1 RETURNING last_input_seq", src.session).Scan(&seq)
	if err != nil {
		return err
	}
	id := service.NewID()
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,
 trigger_event_id,admission_epoch,web_group_member_epoch,delegated_from_input_id,card_handoff_id,seq,text,source_kind,delivery_mode,trigger_agent_loop,
 context_state,focus_task_id,process_completion_id)
 SELECT $2,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,trigger_event_id,admission_epoch,
 web_group_member_epoch,delegated_from_input_id,card_handoff_id,$3,$4,'system','queue',true,'pending',$5,$6 FROM manager_inputs WHERE id=$1`,
		src.input, id, seq, processCompletionPrompt(c), nullID(src.card.ID), c.ProcessID)
	if err != nil {
		return err
	}
	if src.card.ID != "" {
		if _, err = tx.ExecContext(ctx, "INSERT INTO manager_task_card_inputs(input_id,task_id,edition) VALUES($1,$2,$3)", id, src.card.ID, src.card.Edition); err != nil {
			return err
		}
	}
	st := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: src.workspace, Session: src.session, Conversation: src.conversation}}
	in, err := st.Input(id)
	if err != nil {
		return err
	}
	return st.Event("input.updated", &id, nil, service.InputFields(in))
}

func processCompletionPrompt(c service.ProcessCompletion) string {
	v := map[string]string{"process_id": c.ProcessID}
	outcome := map[string]string{"succeeded": "成功", "failed": "失败", "timed_out": "超时", "cancelled": "已取消"}[c.Outcome]
	if outcome == "" {
		return prompts.Fill("input/bash-completion-unknown", v)
	}
	v["outcome"], v["exit_code"] = outcome, ""
	if c.ExitCode != nil {
		v["exit_code"] = fmt.Sprintf("（退出码 %d）", *c.ExitCode)
	}
	return prompts.Fill("input/bash-completion", v)
}
