package repository

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
	"github.com/unrealm-ai/kikoteam/contracts/prompts"
)

// The workspace task card is authorized independently of conversations, raw turns and files.
const webCardAdmin = `EXISTS(SELECT FROM platform_accounts v WHERE v.id=$2 AND v.is_platform_admin AND v.mcp_workspace_id IS NULL)`
const webCardAccess = `(manager_web_task_card_can_comment(k.id,$2) OR (` + webCardAdmin + `) OR
 (k.planning_state<>'started' AND (platform_can_manage_agent(k.workspace_id,k.agent_id,$2) OR EXISTS(SELECT FROM manager_inputs original JOIN platform_members m ON m.workspace_id=k.workspace_id AND m.user_id=original.submitted_by AND m.status='active'
 WHERE original.id=k.source_chat_input_id AND original.session_id=k.source_chat_session_id AND original.submitted_by=$2 AND original.source_kind='user' AND original.channel_principal_id IS NULL))))`

// Web card actions use this same immutable-origin authority, not Session access.
func (s *Store) stopWebTaskCard(ctx context.Context, w, actor, id string, expected int) error {
	if !webCardsScope(ctx, true) {
		return service.Fail("card_comment_forbidden", 403, "此入口仅供 Web 账号使用")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var edition int
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT k.card_edition,manager_web_task_card_can_comment(k.id,$2) FROM manager_tasks k
  WHERE k.workspace_id=$1 AND k.id=$3 AND k.card_title IS NOT NULL AND `+webCardAccess+` FOR UPDATE OF k`, w, actor, id).Scan(&edition, &allowed)
	if err != nil {
		return visibleError(err)
	}
	if !allowed {
		return service.Fail("card_comment_forbidden", 403, "没有任务卡操作权限")
	}
	if expected != edition {
		return cardConflict()
	}
	t, err := s.currentCardExecution(ctx, tx, w, id)
	if err != nil {
		return err
	}
	if _, err = stopCurrentCard(ctx, tx, t, id, edition); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) WebCardComments(ctx context.Context, w, actor, id string) (service.WebCardComments, error) {
	out := service.WebCardComments{Items: []service.WebCardComment{}}
	if !webCardsScope(ctx, true) {
		return out, service.Fail("card_comment_forbidden", 403, "此入口仅供 Web 账号使用")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	var allowed bool
	var state string
	var edition int
	err = tx.QueryRowContext(ctx, `SELECT manager_web_task_card_can_comment(k.id,$2),e.state,e.edition,
 (`+webCardAdmin+`) AND NOT manager_web_task_card_can_comment(k.id,$2)
 FROM manager_tasks k JOIN manager_task_card_editions e ON e.task_id=k.id AND e.edition=k.card_edition
 WHERE k.workspace_id=$1 AND k.id=$3 AND k.card_title IS NOT NULL AND `+webCardAccess, w, actor, id).Scan(&allowed, &state, &edition, &out.AdminRead)
	if err != nil {
		return out, visibleError(err)
	}
	out.CanComment = allowed && state != "delivered" && state != "stopped"
	out.CanStop = allowed && (state == "working" || state == "awaiting_files" || state == "review")
	if allowed && state == "stopped" {
		settled, e := cardStopSettled(ctx, tx, id, edition)
		if e != nil {
			return out, e
		}
		if settled {
			out.RestartEdition = edition
		}
		out.StopPending = !settled
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.id, COALESCE(NULLIF(a.name,''),'工作区成员'),c.body,c.created_at,
 CASE WHEN c.held_for_confirmation THEN 'waiting_confirmation' WHEN i.status IN ('rejected','canceled') THEN 'not_delivered' ELSE 'submitted' END
 FROM manager_task_card_comments c JOIN platform_accounts a ON a.id=c.actor_id
 LEFT JOIN manager_inputs i ON i.id=c.queued_input_id WHERE c.task_id=$1 ORDER BY c.created_at DESC,c.id DESC LIMIT 100`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var v service.WebCardComment
		if err = rows.Scan(&v.ID, &v.Author, &v.Text, &v.CreatedAt, &v.Status); err != nil {
			return out, err
		}
		out.Items = append(out.Items, v)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) AddWebCardComment(ctx context.Context, w, actor, id, key, body string, restart int) (service.WebCardCommentReceipt, error) {
	var v service.WebCardCommentReceipt
	if !webCardsScope(ctx, true) {
		return v, service.Fail("card_comment_forbidden", 403, "此入口仅供 Web 账号使用")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer func() { _ = tx.Rollback() }()
	var edition int
	var state, origin string
	var everBackground bool
	err = tx.QueryRowContext(ctx, `SELECT k.card_edition,e.state,COALESCE(k.source_chat_session_id::text,''),
 EXISTS(SELECT FROM manager_sessions prior WHERE prior.task_id=k.id)
 FROM manager_tasks k JOIN manager_task_card_editions e ON e.task_id=k.id AND e.edition=k.card_edition
 WHERE k.workspace_id=$1 AND k.id=$3 AND k.card_title IS NOT NULL AND `+webCardAccess+` FOR UPDATE OF k`, w, actor, id).Scan(&edition, &state, &origin, &everBackground)
	if err != nil {
		return v, visibleError(err)
	}
	var allowed bool
	if err = tx.QueryRowContext(ctx, `SELECT manager_web_task_card_can_comment($1,$2)`, id, actor).Scan(&allowed); err != nil {
		return v, err
	}
	if !allowed {
		return v, service.Fail("card_comment_forbidden", 403, "没有评论权限")
	}
	if restart > 0 {
		key = "restart:" + strconv.Itoa(restart) + ":" + key
	}
	var previous string
	err = tx.QueryRowContext(ctx, `SELECT id,body,held_for_confirmation FROM manager_task_card_comments WHERE task_id=$1 AND actor_id=$2 AND request_key=$3`, id, actor, key).Scan(&v.ID, &previous, &v.WaitingConfirmation)
	if err == nil {
		if previous != body {
			return v, service.Fail("idempotency_conflict", 409, "请求标识已用于其他评论")
		}
		return v, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return v, err
	}
	if state == "delivered" || (state == "stopped") != (restart > 0) {
		return v, cardConflict()
	}
	if err = ensureCardNoPendingHandoff(ctx, tx, id); err != nil {
		return v, err
	}
	current, err := s.currentCardExecution(ctx, tx, w, id)
	if err != nil {
		return v, err
	}
	if current == nil && (origin == "" || everBackground) {
		return v, cardConflict()
	}
	// A web comment records the submitting account independently of the existing
	// execution authority. Neither a platform role nor the comment extends tool permissions.
	out, err := applyCardInput(ctx, tx, current, id, edition, service.WorkArguments{Goal: body, PreserveConfirmation: restart == 0, RestartEdition: restart}, nil, true)
	if err != nil {
		return v, err
	}
	receipt := out.(map[string]any)
	v.WaitingConfirmation, _ = receipt["waiting_confirmation"].(bool)
	input, _ := receipt["input_id"].(string)
	if current == nil && !v.WaitingConfirmation {
		input, err = s.queueInlineWebCardComment(ctx, tx, w, id, origin, body)
		if err != nil {
			return v, err
		}
	}
	v.ID = service.NewID()
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_task_card_comments(id,task_id,actor_id,request_key,body,queued_input_id,held_for_confirmation)
 VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7)`, v.ID, id, actor, key, body, input, v.WaitingConfirmation)
	if err != nil {
		return v, err
	}
	return v, tx.Commit()
}

func (s *Store) queueInlineWebCardComment(ctx context.Context, tx *sql.Tx, w, id, origin, body string) (string, error) {
	var locked string
	err := tx.QueryRowContext(ctx, `SELECT s.id FROM manager_sessions s JOIN manager_conversations c ON c.id=s.conversation_id
 WHERE s.id=$1 AND s.workspace_id=$2 AND s.mode='chat' AND s.lifecycle='active' AND c.lifecycle='active'
 AND s.applied_stop_revision=s.stop_revision FOR UPDATE OF s NOWAIT`, origin, w).Scan(&locked)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", cardConflict()
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "55P03" {
			return "", service.Fail("card_busy", 409, "对话正在更新，请重试")
		}
		return "", err
	}
	t := &sessionTx{ctx: ctx, tx: tx, store: s, target: service.Target{Workspace: w, Session: origin}}
	if err = t.refresh(); err != nil {
		return "", err
	}
	if err := t.checkDeveloperMode(t.state.Session.Configuration.Protocol); err != nil {
		return "", err
	}
	if t.state.Session.Execution.QueuedInputCount >= 100 {
		return "", service.Fail("session_queue_full", 429, "待执行输入达到上限")
	}
	input := service.NewID()
	text := prompts.Fill("input/task-card-control-supplement", map[string]string{"changes": body})
	result, err := tx.ExecContext(ctx, `WITH seq AS (UPDATE manager_sessions SET last_input_seq=last_input_seq+1 WHERE id=$1 RETURNING last_input_seq)
 INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,admission_epoch,seq,text,source_kind,delivery_mode,trigger_agent_loop,focus_task_id,card_control_supplement,attachments)
 SELECT $2,i.workspace_id,i.session_id,i.submitted_by,i.channel_principal_id,i.channel_generation,i.admission_epoch,seq.last_input_seq,$4,'system','queue',true,k.id,true,'[]'
 FROM manager_tasks k JOIN manager_inputs i ON i.id=k.source_chat_input_id JOIN platform_agents a ON a.id=k.agent_id CROSS JOIN seq
 WHERE k.id=$3 AND i.session_id=$1 AND a.enabled AND a.admission_epoch=i.admission_epoch AND manager_input_actor_allowed(i.id)`, origin, input, id, text)
	if err != nil {
		return "", err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return "", cardConflict()
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO manager_task_card_inputs(input_id,task_id,edition) SELECT $1,id,card_edition FROM manager_tasks WHERE id=$2`, input, id); err != nil {
		return "", err
	}
	return input, workInputEvent(t, input)
}

// Shared facts never open the source conversation or the current employee's
// raw execution, artifacts, unrelated work links, or existing command actions.
func webCardFacts(v service.Task) service.Task {
	v.CardFactsOnly = true
	v.SessionID = ""
	v.ConversationID = ""
	if v.Source.Kind != "trigger" {
		v.TaskSpaceID = nil
	}
	v.WorkItemID = nil
	v.Source = service.TaskSource{Kind: v.Source.Kind}
	v.LatestInput = nil
	v.LatestTurn = nil
	v.VideoGenerationStatus = nil
	v.AcceptsInput = false
	v.InputBlockReason = nil
	v.Execution = service.Execution{State: v.Execution.State, RequiredActions: []service.RequiredAction{}}
	v.Actions = map[string]service.TaskAction{"rename": {}, "stop": {}, "archive": {}, "supplement": {}}
	v.Card.Files = []service.CardArtifact{}
	v.Card.SupportingMaterials = nil
	return v
}

func webCardsScope(ctx context.Context, enabled bool) bool {
	if !enabled {
		return false
	}
	if _, ok := service.ChannelActorFrom(ctx); ok {
		return false
	}
	if _, ok := service.WebGroupExecutionFrom(ctx); ok {
		return false
	}
	_, machine := platform.WorkspaceMCPFrom(ctx)
	return !machine
}
