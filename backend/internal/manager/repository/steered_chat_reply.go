package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

// ChatReplyAfterSteer refreshes only the live reply scope, not the model's tool
// catalogue. A previously authenticated source input is an anchor in this turn,
// not authority to act for another speaker or a later turn.
func (s *Store) ChatReplyAfterSteer(ctx context.Context, signed service.DelegationIdentity) (service.DelegationScope, error) {
	stale := service.Fail("delegation_input_changed", 409, "本次回复的来源输入已改变")
	if !service.ValidID(signed.InputID) {
		return service.DelegationScope{}, stale
	}
	live := signed
	live.InputID = ""
	scope, err := s.DelegationSource(ctx, live)
	if err != nil {
		var e *service.Error
		if errors.As(err, &e) && e.Code == "resource_not_found" {
			return scope, stale
		}
		return scope, err
	}
	if scope.ReportOnly || scope.InputID == signed.InputID {
		return scope, stale
	}
	var current string
	err = s.DB.QueryRowContext(ctx, `SELECT after.id`+delegationTables+`
 JOIN manager_inputs before ON before.id=$5 AND before.turn_id=t.id AND before.session_id=s.id
 JOIN manager_inputs after ON after.id=$6 AND after.turn_id=t.id AND after.session_id=s.id`+delegationFilter+`
 AND t.status='running' AND s.stop_revision=s.applied_stop_revision AND i.source_kind='user'
 AND before.status='started' AND after.status='started' AND before.seq<after.seq AND before.seq>s.stop_input_seq
 AND before.context_state='committed' AND after.context_state='committed'
 AND before.admission_epoch=a.admission_epoch AND after.admission_epoch=a.admission_epoch
 AND before.submitted_by IS NOT DISTINCT FROM after.submitted_by
 AND before.channel_principal_id IS NOT DISTINCT FROM after.channel_principal_id
 AND before.channel_generation IS NOT DISTINCT FROM after.channel_generation
 AND COALESCE(after.submitted_by,after.channel_principal_id)=$7
 AND manager_ordinary_chat_input(before.id) AND manager_ordinary_chat_input(after.id)
 AND after.id=`+effectiveDelegatingInput, signed.SessionID, signed.EngineID, signed.AssignmentID, signed.Generation,
		signed.InputID, scope.InputID, scope.ActorID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, stale
	}
	if err != nil {
		return scope, err
	}
	// Subsequent writes use the exact resolved input and retain their existing
	// transactional checks. A later steer may race this call but cannot rebind it.
	scope.Identity.InputID = current
	return scope, nil
}
