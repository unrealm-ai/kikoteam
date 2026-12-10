package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// Call with the originating card already locked. Do not wait for a worker
// holding its Session while it waits for the card. Roll back and retry instead.
func (s *Store) currentCardExecution(ctx context.Context, tx *sql.Tx, workspace, id string) (*sessionTx, error) {
	var session string
	err := tx.QueryRowContext(ctx, `SELECT id FROM manager_sessions WHERE workspace_id=$1 AND task_id=$2 AND card_released_at IS NULL AND lifecycle='active' FOR UPDATE NOWAIT`, workspace, id).Scan(&session)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "55P03" {
		return nil, service.Fail("card_busy", 409, "任务正在更新，请重试")
	}
	if err != nil {
		return nil, err
	}
	t := &sessionTx{ctx: ctx, tx: tx, store: s, target: service.Target{Workspace: workspace, Session: session}}
	return t, t.refresh()
}

func (t *sessionTx) CheckWebCardSessionControl(archive bool) error {
	if t.state.Session.TaskID == nil {
		return nil
	}
	var card bool
	err := t.tx.QueryRowContext(t.ctx, `SELECT EXISTS(SELECT FROM manager_tasks k JOIN manager_task_card_editions e ON e.task_id=k.id AND e.edition=k.card_edition
 WHERE k.id=$1 AND k.card_title IS NOT NULL AND (NOT $2 OR e.state NOT IN ('delivered','stopped')))`, *t.state.Session.TaskID, archive).Scan(&card)
	if err != nil {
		return err
	}
	if card {
		return service.Fail("task_card_control_required", 409, "请从任务卡补充、停止或开始新一轮")
	}
	return nil
}

func (s *Store) controlChatCard(ctx context.Context, tx *sql.Tx, src workSource, op string, arg service.WorkArguments) (any, error) {
	if src.role != "chat" || !service.ValidID(arg.TaskID) {
		return nil, service.Fail("work_tool_forbidden", 403, "只有获准主对话可以补充或停止任务卡")
	}
	var edition int
	var actor string
	var hasFocusedAsset bool
	err := tx.QueryRowContext(ctx, `SELECT k.card_edition,COALESCE(i.submitted_by,i.channel_principal_id), (i.focus_artifact_id IS NOT NULL AND i.focus_task_id IS NOT DISTINCT FROM k.id) FROM manager_tasks k JOIN manager_inputs i ON i.id=$3
 WHERE k.id=$1 AND k.source_chat_session_id=$2 AND k.card_title IS NOT NULL AND k.planning_state='started' AND i.source_kind='user'
 AND (i.focus_task_id IS NULL OR i.focus_task_id=k.id) AND `+channelCardOwner+` FOR UPDATE OF k`, arg.TaskID, src.session, src.input).Scan(&edition, &actor, &hasFocusedAsset)
	if err != nil {
		return nil, visibleError(err)
	}
	t, err := s.currentCardExecution(ctx, tx, src.workspace, arg.TaskID)
	if err != nil {
		return nil, err
	}
	if op == "stop_card" {
		return stopCurrentCard(ctx, tx, t, arg.TaskID, edition)
	}
	files, err := cardSupplementFiles(ctx, tx, src, t, actor, arg)
	if err != nil {
		return nil, err
	}
	if arg.Goal != "" && !cardHandoffText(arg.Goal, 65536) || arg.Goal == "" && len(files) == 0 && !cardDeliveryChanged(arg) {
		return nil, service.Fail("invalid_card", 400, "请填写本次变化、选择附件或修改交付要求")
	}
	replay, err := revisionReplay(ctx, tx, src, actor, arg)
	if err != nil {
		return nil, err
	}
	if replay {
		return readCardReceipt(ctx, tx, arg.TaskID)
	}
	out, err := applyCardInput(ctx, tx, t, arg.TaskID, edition, arg, files, false)
	if err != nil {
		return nil, err
	}
	if t != nil && !hasFocusedAsset {
		return out, nil
	}
	if t != nil {
		if receipt, ok := out.(map[string]any); ok {
			if input, ok := receipt["input_id"].(string); ok {
				// Preserve the exact version explicitly selected in Web chat
				// when the same employee continues this card in the background.
				// An isolated recipient must still get files via the handoff grant.
				_, err = tx.ExecContext(ctx, `UPDATE manager_inputs queued SET focus_artifact_id=source.focus_artifact_id
 FROM manager_inputs source JOIN manager_sessions chat ON chat.id=source.session_id
 JOIN manager_sessions worker ON worker.conversation_id=chat.conversation_id
   AND worker.workspace_id=chat.workspace_id AND worker.agent_id=chat.agent_id AND NOT worker.card_handoff_execution
 WHERE source.id=$1 AND source.session_id=$2 AND source.source_kind='user' AND source.focus_task_id=$3
 AND queued.id=$4 AND queued.session_id=worker.id AND queued.focus_task_id=$3
 AND EXISTS(SELECT FROM manager_task_card_artifacts f WHERE f.task_id=$3 AND f.artifact_id=source.focus_artifact_id)`, src.input, src.session, arg.TaskID, input)
			}
		}
		return out, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition)
 SELECT $1,id,card_edition FROM manager_tasks WHERE id=$2
 ON CONFLICT (input_id,task_id) DO UPDATE SET edition=EXCLUDED.edition`, src.input, arg.TaskID)
	return out, err
}

// Stop readiness is scoped to the current card. Inline cards never stop their shared
// conversation; only a turn actually bound to this edition can delay a restart.
func cardStopSettled(ctx context.Context, tx *sql.Tx, id string, edition int) (bool, error) {
	var settled bool
	err := tx.QueryRowContext(ctx, `SELECT CASE
 WHEN ex.id IS NOT NULL THEN ex.lifecycle='active' AND ex.applied_stop_revision=ex.stop_revision
   AND ex.active_turn_id IS NULL AND ex.background_process_count=0 AND ex.block_reason IS NULL
   AND NOT COALESCE((SELECT z.has_unknown_tool_results FROM manager_turns z WHERE z.session_id=ex.id ORDER BY z.turn_no DESC LIMIT 1),false)
 WHEN EXISTS(SELECT FROM manager_sessions prior WHERE prior.task_id=k.id) THEN false
 ELSE EXISTS(SELECT FROM manager_sessions origin JOIN manager_conversations c ON c.id=origin.conversation_id
  WHERE origin.id=k.source_chat_session_id AND origin.lifecycle='active' AND c.lifecycle='active'
   AND origin.applied_stop_revision=origin.stop_revision AND NOT EXISTS(
   SELECT FROM manager_turns z JOIN manager_task_card_inputs b ON b.input_id=z.input_id
   WHERE z.id=origin.active_turn_id AND b.task_id=k.id AND b.edition=$2))
 END FROM manager_tasks k LEFT JOIN manager_sessions ex ON ex.task_id=k.id AND ex.card_released_at IS NULL WHERE k.id=$1`, id, edition).Scan(&settled)
	return settled, err
}

func applyCardInput(ctx context.Context, tx *sql.Tx, t *sessionTx, id string, edition int, arg service.WorkArguments, files []service.Attachment, deferWebComment bool) (any, error) {
	if arg.RestartEdition == 0 {
		return supplementCurrentCard(ctx, tx, t, id, edition, arg, "", files, deferWebComment)
	}
	if arg.RestartEdition != edition || arg.Goal == "" || arg.PreserveConfirmation {
		return nil, cardConflict()
	}
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM manager_task_card_editions WHERE task_id=$1 AND edition=$2`, id, edition).Scan(&state); err != nil {
		return nil, err
	}
	if state != "stopped" {
		return nil, cardConflict()
	}
	settled, err := cardStopSettled(ctx, tx, id, edition)
	if err != nil {
		return nil, err
	}
	if !settled {
		return nil, service.Fail("task_continue_unavailable", 409, "任务尚未停稳，或还需核对上轮执行结果")
	}
	next := arg
	if deferWebComment {
		next.Goal = ""
	}
	edition, err = startCardEdition(ctx, tx, id, edition, next, false)
	if err != nil {
		return nil, err
	}
	if err = cardVersion(ctx, tx, cardBinding{id, edition}); err != nil {
		return nil, err
	}
	if t == nil {
		return map[string]any{"task_id": id, "edition": edition, "status": "recorded", "recorded": true}, nil
	}
	input, err := queueCardSupplement(t, id, edition, arg.Goal, "", files, cardDeliveryChanged(arg))
	if err != nil {
		return nil, err
	}
	return map[string]any{"task_id": id, "edition": edition, "status": "queued", "recorded": true, "input_id": input}, nil
}

func stopCurrentCard(ctx context.Context, tx *sql.Tx, t *sessionTx, id string, edition int) (any, error) {
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM manager_task_card_editions WHERE task_id=$1 AND edition=$2`, id, edition).Scan(&state); err != nil {
		return nil, err
	}
	if state != "stopped" {
		if state != "working" && state != "awaiting_files" && state != "review" {
			return nil, cardConflict()
		}
		if err := cancelPendingCardHandoff(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := invalidateCardConfirmation(ctx, tx, id); err != nil {
			return nil, err
		}
		if t != nil {
			// Mark the same card below; stop only this execution and its queued inputs.
			t.target.StopExecutionOnly = true
			if err := cancelTriggerSession(t, "card_stopped"); err != nil {
				return nil, err
			}
			if err := t.SnapshotEvent(); err != nil {
				return nil, err
			}
		}
		if t == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE manager_inputs i SET status='canceled',cancel_reason='card_stopped',finished_at=now()
              FROM manager_task_card_inputs b WHERE b.input_id=i.id AND b.task_id=$1 AND b.edition=$2
              AND i.status='queued' AND i.card_control_supplement AND i.focus_task_id=$1`, id, edition); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE manager_task_card_editions SET state='stopped' WHERE task_id=$1 AND edition=$2`, id, edition); err != nil {
			return nil, err
		}
		if err := cardVersion(ctx, tx, cardBinding{id, edition}); err != nil {
			return nil, err
		}
	}
	settled, err := cardStopSettled(ctx, tx, id, edition)
	if err != nil {
		return nil, err
	}
	status := "stopped"
	if !settled {
		status = "stopping"
	}
	return map[string]any{"task_id": id, "status": status}, nil
}

func cancelPendingCardHandoff(ctx context.Context, tx *sql.Tx, id string) error {
	var pending string
	err := tx.QueryRowContext(ctx, `SELECT id FROM manager_task_card_handoffs WHERE task_id=$1 AND state IN ('preparing','safe') FOR UPDATE NOWAIT`, id).Scan(&pending)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "55P03" {
		return service.Fail("card_busy", 409, "任务正在交接，请重试停止")
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE manager_task_card_handoffs SET state='cancelled',error_code='card_stopped' WHERE id=$1`, pending)
	return err
}
func invalidateCardConfirmation(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE manager_human_requests SET card_gate_released_at=now(),
 state=CASE WHEN state IN ('approved','revised') THEN state ELSE 'cancelled' END
 WHERE card_task_id=$1 AND card_gate_released_at IS NULL AND state IN ('preparing','pending','blocked','revised','approved')`, id)
	return err
}

func supplementCurrentCard(ctx context.Context, tx *sql.Tx, t *sessionTx, id string, edition int, arg service.WorkArguments, event string, files []service.Attachment, deferWebComment bool) (any, error) {
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM manager_task_card_editions WHERE task_id=$1 AND edition=$2`, id, edition).Scan(&state); err != nil {
		return nil, err
	}
	if state == "stopped" {
		return nil, cardConflict()
	}
	if err := ensureCardNoPendingHandoff(ctx, tx, id); err != nil {
		return nil, err
	}
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_human_requests r
 WHERE r.card_task_id=$1 AND r.card_gate_released_at IS NULL AND
 (r.state IN ('preparing','pending','blocked','revised') OR (r.state='approved' AND
 EXISTS(SELECT FROM manager_inputs i WHERE i.id=r.resume_input_id AND i.status IN ('queued','started')))))`, id).Scan(&pending); err != nil {
		return nil, err
	}
	deliveryChanged := cardDeliveryChanged(arg)
	if pending && (!arg.PreserveConfirmation || len(files) > 0 || deliveryChanged) {
		// Do not create unrestricted work while a previous action still requires
		// approval. Reapproval-only continuation needs a separate trusted input.
		return nil, service.Fail("task_confirmation_scope_changed", 409, "任务有未结束的确认，无法直接修改确认范围；请先停止原任务或处理确认")
	}
	held := pending
	if held {
		if _, err := tx.ExecContext(ctx, `UPDATE manager_task_card_editions SET requirements=requirements||chr(10)||$3 WHERE task_id=$1 AND edition=$2`, id, edition, arg.Goal); err != nil {
			return nil, err
		}
	} else {
		var err error
		next := arg
		if deferWebComment {
			// The Web input is re-authorized at admission. Do not make its
			// content effective before it reaches an authorized turn.
			next.Goal = ""
		}
		if !deferWebComment && (arg.Goal != "" || len(files) > 0 || arg.Deliverables != nil) {
			// Do not let a previous in-flight generation satisfy the changed brief.
			next.NewEdition = state == "awaiting_files"
			if state == "working" {
				if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM platform_video_generations
 WHERE card_task_id=$1 AND card_edition=$2 AND status IN ('queued','in_progress','submitting','saving','pending_review'))`, id, edition).Scan(&next.NewEdition); err != nil {
					return nil, err
				}
			}
		}
		edition, err = startCardEdition(ctx, tx, id, edition, next, false)
		if err != nil {
			return nil, err
		}
	}
	if err := cardVersion(ctx, tx, cardBinding{id, edition}); err != nil {
		return nil, err
	}
	receipt := map[string]any{"task_id": id, "edition": edition, "recorded": true, "status": "recorded", "waiting_confirmation": held}
	if t == nil || held {
		return receipt, nil
	}
	input, err := queueCardSupplement(t, id, edition, arg.Goal, event, files, deliveryChanged)
	if err != nil {
		return nil, err
	}
	receipt["input_id"] = input
	receipt["status"] = "queued"
	return receipt, nil
}

func cardDeliveryChanged(arg service.WorkArguments) bool {
	return arg.Deliverables != nil || arg.NeedsAcceptance
}

func appendCardRequirements(previous, change string) string {
	if previous == "" {
		return change
	}
	if change == "" || change == previous {
		return previous
	}
	return previous + "\n" + change
}

func ensureCardNoPendingHandoff(ctx context.Context, tx *sql.Tx, id string) error {
	var pending bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_task_card_handoffs WHERE task_id=$1 AND state IN ('preparing','safe'))`, id).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return service.Fail("card_handoff_pending", 409, "任务正在交接，请稍后重试")
	}
	return nil
}

func queueCardSupplement(t *sessionTx, id string, edition int, message, event string, files []service.Attachment, deliveryChanged bool) (string, error) {
	ctx, tx := t.ctx, t.tx
	if err := t.checkDeveloperMode(t.state.Session.Configuration.Protocol); err != nil {
		return "", err
	}
	if t.state.Session.Execution.QueuedInputCount >= 100 {
		return "", service.Fail("session_queue_full", 429, "待执行输入达到上限")
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, `UPDATE manager_sessions SET last_input_seq=last_input_seq+1 WHERE id=$1 RETURNING last_input_seq`, t.target.Session).Scan(&seq); err != nil {
		return "", err
	}
	input := service.NewID()
	text := prompts.Fill("input/task-card-control-supplement", map[string]string{"changes": strings.TrimSpace(message)})
	if message == "" {
		if deliveryChanged {
			text = prompts.Text("input/task-card-control-delivery")
		} else {
			text = prompts.Text("input/task-card-control-attachments")
		}
	}
	if files == nil {
		files = []service.Attachment{}
	}
	attachments, err := json.Marshal(files)
	if err != nil {
		return "", err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,trigger_event_id,card_handoff_id,admission_epoch,seq,text,source_kind,delivery_mode,trigger_agent_loop,focus_task_id,card_control_supplement,report_enabled,attachments)
 SELECT $2,i.workspace_id,i.session_id,i.submitted_by,i.channel_principal_id,i.channel_generation,COALESCE(CASE WHEN i.card_handoff_id IS NULL THEN NULLIF($6,'')::uuid END,i.trigger_event_id),i.card_handoff_id,i.admission_epoch,$3,$4,'system','queue',true,$5,true,i.report_enabled,$7
 FROM manager_sessions s JOIN manager_inputs i ON i.id=s.initial_input_id WHERE s.id=$1 AND s.task_id=$5 AND s.card_released_at IS NULL AND s.stop_revision=s.applied_stop_revision AND manager_runtime_input_actor_allowed(i.id) AND manager_execution_epoch_matches(i.id,(SELECT admission_epoch FROM platform_agents WHERE id=s.agent_id))`, t.target.Session, input, seq, text, id, event, attachments)
	if err != nil {
		return "", err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return "", cardConflict()
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition) VALUES($1,$2,$3)`, input, id, edition); err != nil {
		return "", err
	}
	return input, workInputEvent(t, input)
}

func cardSupplementFiles(ctx context.Context, tx *sql.Tx, src workSource, t *sessionTx, actor string, arg service.WorkArguments) ([]service.Attachment, error) {
	if len(arg.AttachmentIDs)+len(arg.AttachmentPaths) == 0 {
		return nil, nil
	}
	if len(arg.AttachmentIDs)+len(arg.AttachmentPaths) > 32 {
		return nil, service.Fail("invalid_argument", 400, "补充附件最多 32 项")
	}
	if t == nil {
		return nil, service.Fail("card_attachment_transfer_unsupported", 409, "附件补充需要同一对话的后台执行；主聊可直接使用原消息附件")
	}
	var shared bool
	var principal *string
	var gen int64
	if err := tx.QueryRowContext(ctx, `SELECT a.conversation_id IS NOT NULL AND a.conversation_id=b.conversation_id AND a.agent_id=b.agent_id AND NOT b.card_handoff_execution,i.channel_principal_id,COALESCE(i.channel_generation,0)
 FROM manager_sessions a JOIN manager_inputs i ON i.session_id=a.id JOIN manager_sessions b ON b.id=$3 WHERE a.id=$1 AND i.id=$2`, src.session, src.input, t.target.Session).Scan(&shared, &principal, &gen); err != nil {
		return nil, err
	}
	if !shared {
		return nil, service.Fail("card_attachment_transfer_unsupported", 409, "不能把原对话附件自动传给隔离的接手员工")
	}
	if principal != nil {
		ctx = service.WithChannelActor(ctx, service.ChannelActor{ID: *principal, Generation: gen})
	}
	copyTx := *t
	copyTx.ctx = ctx
	copyTx.target.Actor = actor
	copyTx.target.Source = &service.DelegationIdentity{SessionID: src.session}
	copyTx.target.SourceInputID = src.input
	seen := map[string]bool{}
	for _, id := range arg.AttachmentIDs {
		_, ordinal, ok := service.SplitInputAttachmentID(id)
		if !ok || seen[id] || (ordinal >= 0 && principal == nil) {
			return nil, service.Fail("invalid_argument", 400, "附件引用无效或重复")
		}
		seen[id] = true
	}
	files, err := copyTx.ResolveTaskAttachmentIDs(arg.AttachmentIDs)
	if err != nil {
		return nil, err
	}
	for _, path := range arg.AttachmentPaths {
		if seen[path] {
			return nil, service.Fail("invalid_argument", 400, "附件路径重复")
		}
		seen[path] = true
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT ref.value FROM manager_inputs i CROSS JOIN LATERAL jsonb_array_elements(i.attachments) ref
   WHERE i.session_id=$1 AND i.source_kind='user' AND i.trigger_agent_loop AND i.status NOT IN ('canceled','rejected')
   AND (($4 AND i.channel_principal_id=$2 AND i.channel_generation=$5) OR (NOT $4 AND i.submitted_by=$2 AND i.channel_principal_id IS NULL))
   AND ref.value->>'path'=$3 AND COALESCE(ref.value->>'id','')=''
   ORDER BY i.seq DESC LIMIT 1`, src.session, actor, path, principal != nil, gen).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, service.Fail("permission_denied", 403, "附件路径未获授权")
		}
		if err != nil {
			return nil, err
		}
		var f service.Attachment
		if err = json.Unmarshal(raw, &f); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}
