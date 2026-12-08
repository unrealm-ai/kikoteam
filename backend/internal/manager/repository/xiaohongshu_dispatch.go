package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

const xiaohongshuActorQuery = runtimeActorQuery + ` AND (s.mode='task' OR manager_ordinary_chat_input(i.id))`

func (s *Store) ProposeXiaohongshu(ctx context.Context, scope service.HumanRuntimeScope, binding, action, review string, payload json.RawMessage) (out service.XiaohongshuProposal, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback() //nolint:errcheck // Commit handles success.
	scope, err = lockRuntimeActor(ctx, tx, scope, xiaohongshuActorQuery)
	if err != nil {
		return out, err
	}
	if err = ensureTurnToolCallsOpen(ctx, tx, scope.Turn); err != nil {
		return out, err
	}
	reviewHash := sha256.Sum256([]byte(review))
	err = tx.QueryRowContext(ctx, `INSERT INTO manager_xiaohongshu_dispatches AS d(id,workspace_id,agent_id,session_id,input_id,turn_id,binding_id,action,review,payload,review_hash)
	SELECT $1,$2,$3,$4,$5,$6,b.id,$8,$9,$10,$11 FROM platform_xiaohongshu_employee_bindings b
	WHERE b.workspace_id=$2 AND b.agent_id=$3 AND b.id=$7
	ON CONFLICT (turn_id,binding_id,action,review_hash) DO UPDATE SET review=EXCLUDED.review WHERE d.payload=EXCLUDED.payload AND d.review=EXCLUDED.review
	RETURNING id,review,status`,
		service.NewID(), scope.Workspace, scope.Agent, scope.Identity.SessionID, scope.InputID, scope.Turn, binding, action, review, payload, reviewHash[:]).
		Scan(&out.ID, &out.Review, &out.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return out, xiaohongshuDispatchError()
	}
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) ClaimXiaohongshu(ctx context.Context, scope service.HumanRuntimeScope, proposal, action string, allowedBindings []string) (out service.XiaohongshuDispatch, claimed bool, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, false, err
	}
	defer tx.Rollback() //nolint:errcheck // Commit handles success.
	scope, err = lockRuntimeActor(ctx, tx, scope, xiaohongshuActorQuery)
	if err != nil {
		return out, false, err
	}
	if err = ensureTurnToolCallsOpen(ctx, tx, scope.Turn); err != nil {
		return out, false, err
	}
	if len(allowedBindings) == 0 {
		return out, false, xiaohongshuDispatchError()
	}
	err = tx.QueryRowContext(ctx, `SELECT d.id,d.review,d.status,d.binding_id,d.action,d.payload
	FROM manager_xiaohongshu_dispatches d
	WHERE d.id=$1 AND d.workspace_id=$2 AND d.agent_id=$3 AND d.session_id=$4 AND d.action=$5
	  AND d.binding_id=ANY($6::uuid[])
	  AND ($7 <> 'chat' OR EXISTS (SELECT FROM manager_inputs src JOIN manager_inputs current ON current.id=$8
	   WHERE src.id=d.input_id AND manager_input_actor_allowed(src.id) AND src.submitted_by IS NOT DISTINCT FROM current.submitted_by
	   AND src.channel_principal_id IS NOT DISTINCT FROM current.channel_principal_id AND src.channel_generation IS NOT DISTINCT FROM current.channel_generation))
	  AND (d.status<>'proposed' OR d.created_at>=now()-interval '1 day')
	FOR UPDATE OF d`,
		proposal, scope.Workspace, scope.Agent, scope.Identity.SessionID, action, allowedBindings, scope.Mode, scope.InputID).
		Scan(&out.ID, &out.Review, &out.Status, &out.BindingID, &out.Action, &out.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, xiaohongshuDispatchError()
	}
	if err != nil {
		return out, false, err
	}
	if out.Status != "proposed" {
		return out, false, tx.Commit()
	}
	if _, err = tx.ExecContext(ctx, "UPDATE manager_xiaohongshu_dispatches SET status='sending',claimed_at=now() WHERE id=$1", proposal); err != nil {
		return out, false, err
	}
	out.Status = "sending"
	if err = tx.Commit(); err != nil {
		return out, false, err
	}
	return out, true, nil
}

func (s *Store) FinishXiaohongshu(ctx context.Context, id string, succeeded bool) error {
	status := "unknown"
	if succeeded {
		status = "succeeded"
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE manager_xiaohongshu_dispatches SET status=$2 WHERE id=$1 AND status='sending'`, id, status)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return service.Fail("xiaohongshu_dispatch_conflict", 409, "发送状态无法确认，请勿重发")
	}
	return err
}

func xiaohongshuDispatchError() error {
	return service.Fail("xiaohongshu_proposal_forbidden", 403, "提案不属于当前任务或所选账号已不可用")
}
