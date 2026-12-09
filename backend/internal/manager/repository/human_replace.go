package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func replacedHumanConflict() error {
	return service.Fail("human_replace_conflict", 409, "确认单已处理、已替换或版本已变化，请重新查任务卡")
}

// The previous turn has already settled. Replace the business approval on the
// same continuation; do not start or stop either the old execution or the chat.
func (s *Store) ReplaceCardConfirmation(ctx context.Context, scope service.HumanRuntimeScope, oldID string, version int64, question *service.HumanQuestion) (any, error) {
	if !service.ValidID(oldID) || version < 1 || question == nil || question.TaskID != "" && !service.ValidID(question.TaskID) || question.DecisionRequired == nil {
		return nil, service.Fail("invalid_human_replacement", 400, "需要任务卡、旧确认单及版本、完整的新确认问题")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	scope, err = lockRuntimeActor(ctx, tx, scope, runtimeActorQuery+` AND ((s.mode='chat' AND manager_ordinary_chat_input(i.id)) OR
 (s.mode='task' AND s.task_id IS NOT NULL AND s.card_released_at IS NULL))`)
	if err != nil {
		return nil, err
	}
	if err = ensureExplicitCardTool(ctx, tx, scope.Turn); err != nil {
		return nil, err
	}
	if scope.CorrectionRequestID != "" {
		return nil, replacedHumanConflict()
	}
	if scope.Mode == "task" {
		taskID, err := currentCardTaskID(ctx, tx, scope.Identity.SessionID)
		if err != nil {
			return nil, err
		}
		if taskID == "" || question.TaskID != "" && question.TaskID != taskID {
			return nil, replacedHumanConflict()
		}
		question.TaskID = taskID
	}
	if !service.ValidID(question.TaskID) {
		return nil, service.Fail("invalid_human_replacement", 400, "需要任务卡 ID")
	}
	card, err := lockReplaceCard(ctx, tx, scope, question.TaskID)
	if err != nil {
		return nil, err
	}
	old, err := lockPreviousHumanRequest(ctx, tx, scope.Workspace, oldID, version, card)
	if err != nil {
		return nil, err
	}
	// Replacing content does not reassign the confirmation. Never accept a
	// recipient from the calling model, especially after a cross-employee handoff.
	question.CandidateID, question.RecipientID = old.Question.RecipientID, old.Question.RecipientID
	question.QuestionScope, question.RulesVersion = old.Question.QuestionScope, old.Question.RulesVersion
	if err = question.Validate(); err != nil {
		return nil, err
	}
	if err = question.ValidateNewMode(); err != nil {
		return nil, err
	}
	existing, err := scanHumanRequest(tx.QueryRowContext(ctx, `SELECT id,version,state,question,fenced_at IS NOT NULL
 FROM manager_human_requests WHERE replaces_request_id=$1 AND replacement_input_id=$2`, oldID, scope.InputID))
	if err == nil {
		if reflect.DeepEqual(existing.Question, *question) {
			return existing, nil
		}
		return nil, replacedHumanConflict()
	}
	if !isMissing(err) {
		return nil, err
	}
	if old.State != "pending" || !old.Fenced {
		return nil, replacedHumanConflict()
	}
	out, err := commitConfirmationReplacement(ctx, tx, scope, oldID, card, question)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// Same origin authorization as supplement/stop; task turns can only act on
// their own current execution. Lock that session before the card as answers do.
func lockReplaceCard(ctx context.Context, tx *sql.Tx, scope service.HumanRuntimeScope, id string) (cardBinding, error) {
	var b cardBinding
	b.ID = id
	var oldSession string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(ex.id,k.source_chat_session_id) FROM manager_tasks k
 JOIN manager_inputs i ON i.id=$3 AND i.session_id=$2
 LEFT JOIN manager_sessions ex ON ex.task_id=k.id AND ex.card_released_at IS NULL
 WHERE k.id=$1 AND k.workspace_id=$4 AND k.card_title IS NOT NULL AND k.planning_state='started'
 AND (i.focus_task_id IS NULL OR i.focus_task_id=k.id)
 AND (($5='chat' AND k.source_chat_session_id=$2 AND i.source_kind='user' AND `+channelCardOwner+`)
 OR ($5='task' AND ex.id=$2 AND EXISTS(SELECT FROM manager_task_card_inputs active WHERE active.input_id=i.id AND active.task_id=k.id AND active.edition=k.card_edition)))`,
		id, scope.Identity.SessionID, scope.InputID, scope.Workspace, scope.Mode).Scan(&oldSession)
	if err != nil {
		return b, visibleError(err)
	}
	if oldSession != scope.Identity.SessionID {
		var locked string
		err = tx.QueryRowContext(ctx, `SELECT id FROM manager_sessions WHERE id=$1 AND lifecycle='active' AND card_released_at IS NULL FOR UPDATE NOWAIT`, oldSession).Scan(&locked)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "55P03" {
			return b, service.Fail("card_busy", 409, "任务正在更新，请重试")
		}
		if err != nil {
			return b, visibleError(err)
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT k.card_edition FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
 WHERE k.id=$1 AND e.state IN ('working','awaiting_files') AND $2=COALESCE(
 (SELECT id FROM manager_sessions WHERE task_id=k.id AND card_released_at IS NULL),k.source_chat_session_id)
 FOR UPDATE OF k`, id, oldSession).Scan(&b.Edition)
	return b, visibleError(err)
}

func lockPreviousHumanRequest(ctx context.Context, tx *sql.Tx, workspace, id string, version int64, b cardBinding) (service.HumanRequest, error) {
	prev, err := scanHumanRequest(tx.QueryRowContext(ctx, `SELECT r.id,r.version,r.state,r.question,r.fenced_at IS NOT NULL
 FROM manager_human_requests r WHERE r.id=$1 AND r.version=$2 AND r.workspace_id=$3 AND r.card_task_id=$4 AND r.card_edition=$5
 FOR UPDATE OF r`, id, version, workspace, b.ID, b.Edition))
	if isMissing(err) {
		return prev, replacedHumanConflict()
	}
	return prev, err
}

func commitConfirmationReplacement(ctx context.Context, tx *sql.Tx, scope service.HumanRuntimeScope, oldID string, card cardBinding, q *service.HumanQuestion) (service.HumanRequest, error) {
	var out service.HumanRequest
	encoded, err := json.Marshal(q)
	if err != nil {
		return out, err
	}
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT s.applied_stop_revision=s.stop_revision AND (`+humanRequestActive+`)
 AND (r.continuation_context IS NULL OR r.continuation_context->'source'=manager_human_continuation_context(r,s,NULL)->'source')
 AND (`+humanRecipientStillConfigured+`) AND manager_human_recipient_name(r.workspace_id,r.agent_id,r.recipient,false) IS NOT NULL
 FROM manager_human_requests r JOIN manager_sessions s ON s.id=r.session_id
 LEFT JOIN manager_conversations c ON c.id=s.conversation_id LEFT JOIN manager_task_spaces p ON p.id=s.task_space_id
 WHERE r.id=$1 AND r.state='pending' AND r.fenced_at IS NOT NULL AND r.answer IS NULL`, oldID).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !active {
		return out, replacedHumanConflict()
	}
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_human_requests SET state='cancelled',card_gate_released_at=now() WHERE id=$1`, oldID); err != nil {
		return out, err
	}
	out, err = scanHumanRequest(tx.QueryRowContext(ctx, `INSERT INTO manager_human_requests
 (id,workspace_id,agent_id,session_id,turn_id,input_id,authority_input_id,recipient,rules_version,question,stop_revision,
  card_task_id,card_edition,state,fenced_at,proactive_notice_enabled,replaces_request_id,replacement_input_id)
 SELECT $2,workspace_id,agent_id,session_id,turn_id,input_id,authority_input_id,recipient,rules_version,$3,stop_revision,
  card_task_id,card_edition,'pending',now(),true,id,$4 FROM manager_human_requests WHERE id=$1
 RETURNING id,version,state,question,fenced_at IS NOT NULL`, oldID, service.NewID(), encoded, scope.InputID))
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE manager_human_requests r SET continuation_context=manager_human_continuation_context(r,s,NULL)
 FROM manager_sessions s WHERE r.id=$1 AND r.session_id=s.id`, out.ID); err != nil {
		return out, err
	}
	return out, cardVersion(ctx, tx, card)
}
