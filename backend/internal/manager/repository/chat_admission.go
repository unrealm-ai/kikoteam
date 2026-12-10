package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
	platform "github.com/unrealm-ai/kikoteam/backend/internal/platform/service"
)

// recordChatAdmission runs in the trusted input transaction, after the input,
// group epoch, attachment origin and any limited confirmation are recorded.
// Focused card operations and non-user continuations keep their own authority.
func (t *sessionTx) recordChatAdmission(v service.Input) error {
	if t.state.Session.Mode != "chat" || v.SourceKind != "user" || !*v.TriggerAgentLoop ||
		t.target.Focus != nil || v.ConfirmationRequestID != nil || t.target.Source != nil || t.target.Actor == "" || t.store.SnapshotCapabilities == nil {
		return nil
	}
	ctx := t.ctx
	var channelGeneration int64
	if a, ok := service.ChannelActorFrom(ctx); ok {
		if a.ConfirmationOnly {
			return nil
		}
		channelGeneration = a.Generation
		ctx = platform.WithChannelExecution(ctx, platform.ChannelExecution{PrincipalID: a.ID, Generation: a.Generation, ConversationID: t.target.Conversation})
	} else if _, ok := platform.WorkspaceMCPFrom(ctx); ok {
		// Workspace MCP tokens have their own versioned admission and lifetime.
		return nil
	}
	if g, ok := service.WebGroupExecutionFrom(ctx); ok {
		ctx = platform.WithWebGroupExecution(ctx, platform.WebGroupExecution{ConversationID: g.ConversationID})
	}
	caps, err := t.store.SnapshotCapabilities(platform.WithValidatedChatIntake(ctx), t.tx, t.target.Workspace, t.target.Actor, t.state.AgentID)
	if err != nil {
		return err
	}
	var memberEpoch, lifecycle, channelGroupFence int64
	if err := t.tx.QueryRowContext(ctx, `SELECT COALESCE(i.web_group_member_epoch,0),a.chat_lifecycle_epoch,COALESCE((
 SELECT GREATEST(MAX(g.watermark_ms),MAX(member.watermark_ms))
 FROM manager_channel_principals principal JOIN manager_conversations c ON c.id=s.conversation_id
 LEFT JOIN manager_channel_groups g ON g.binding_id=principal.binding_id AND g.identity_epoch=principal.identity_epoch
  AND g.external_tenant_id=principal.external_tenant_id AND g.external_chat_id=c.external_chat_id
 LEFT JOIN manager_channel_group_members member ON member.binding_id=principal.binding_id AND member.identity_epoch=principal.identity_epoch
  AND member.external_tenant_id=principal.external_tenant_id AND member.external_chat_id=c.external_chat_id AND member.member_id=principal.external_user_id
 WHERE principal.id=i.channel_principal_id AND c.channel_chat_type='group'
 ),0)
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN platform_agents a ON a.id=s.agent_id WHERE i.id=$1`, v.ID).Scan(&memberEpoch, &lifecycle, &channelGroupFence); err != nil {
		return err
	}
	return t.saveChatAdmission(v.ID, caps, channelGeneration, memberEpoch, lifecycle, channelGroupFence)
}

func (t *sessionTx) saveChatAdmission(id string, caps platform.ExecutionCapabilities, channel, member, lifecycle, channelGroupFence int64) error {
	raw, err := json.Marshal(caps)
	if err != nil {
		return err
	}
	caps.ID = "" // Discovery cache IDs are unique; the authorized scope is not.
	canonical, err := json.Marshal(struct {
		Caps                                                             platform.ExecutionCapabilities
		ChannelGeneration, MemberEpoch, EmployeeEpoch, ChannelGroupFence int64
	}{caps, channel, member, lifecycle, channelGroupFence})
	if err != nil {
		return err
	}
	key := sha256.Sum256(canonical)
	_, err = t.tx.ExecContext(t.ctx, "UPDATE manager_inputs SET chat_admission_snapshot=$2,chat_admission_key=$3,chat_lifecycle_epoch=$4 WHERE id=$1", id, raw, hex.EncodeToString(key[:]), lifecycle)
	return err
}

// A new sender (or a new grant for the same sender) waits in the same session.
// The active Turn and already-admitted inputs keep their original authority.
func (t *sessionTx) queueIncompatibleSteer(v *service.Input) error {
	if !*v.TriggerAgentLoop || v.DeliveryMode != "steer" || t.state.Session.Execution.ActiveTurnID == nil {
		return nil
	}
	var compatible, protected bool
	err := t.tx.QueryRowContext(t.ctx, `SELECT COALESCE(root.submitted_by::text,root.channel_principal_id::text,'')=$2
 AND manager_chat_admission_matches(root.id,$3),
 root.source_kind='task_report' OR EXISTS(SELECT FROM manager_inputs r WHERE r.session_id=t.session_id AND r.status='queued' AND r.trigger_agent_loop AND r.source_kind='task_report')
 FROM manager_turns t JOIN manager_inputs root ON root.id=t.input_id WHERE t.id=$1`, *t.state.Session.Execution.ActiveTurnID, t.target.Actor, v.ID).Scan(&compatible, &protected)
	if err != nil || compatible || protected {
		return err
	}
	if t.state.Session.Mode != "chat" {
		return service.Fail("steer_actor_conflict", 409, "当前轮属于其他主体，请使用 queue")
	}
	v.DeliveryMode = "queue"
	_, err = t.tx.ExecContext(t.ctx, "UPDATE manager_inputs SET delivery_mode='queue' WHERE id=$1", v.ID)
	return err
}
