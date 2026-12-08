package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

type immediateReplyTarget struct {
	id, turn, webUser, webGroup, binding, inbox, agentName string
	generation                                             int64
}

// ReplyNow has exactly one destination: the authenticated current user input.
// It does not finish the turn or write the ordinary reply's delivery key.
func (s *Store) ReplyNow(ctx context.Context, scope service.DelegationScope, text string) (out service.ImmediateReplyReceipt, err error) {
	err = retrySessionTransaction(ctx, func() error {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		t, err := lockImmediateReply(ctx, tx, scope)
		if err != nil {
			return err
		}
		var prior, status string
		switch {
		case t.binding != "":
			err = tx.QueryRowContext(ctx, `SELECT text,status FROM manager_channel_deliveries WHERE id=$1 AND inbox_id=$2 AND kind='reply_now'`, t.id, t.inbox).Scan(&prior, &status)
		case t.webGroup != "":
			err = tx.QueryRowContext(ctx, `SELECT text,'published' FROM manager_web_group_messages WHERE id=$1 AND group_id=$2`, t.id, t.webGroup).Scan(&prior, &status)
		default:
			err = tx.QueryRowContext(ctx, `SELECT event->'content'->0->>'text','published' FROM manager_session_events
 WHERE session_id=$1 AND event->>'source_kind'='reply_now' AND event->>'input_id'=$2 AND event->>'message_id'=$3`, scope.Identity.SessionID, scope.InputID, t.id).Scan(&prior, &status)
		}
		if err == nil {
			if prior != text {
				return service.Fail("reply_now_already_used", 409, "这条来源消息已发送过一次即时回复")
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		} else {
			status, err = publishImmediateReply(ctx, tx, scope, t, text)
			if err != nil {
				return err
			}
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		if status == "pending" || status == "leased" || status == "sending" {
			status = "queued"
		}
		out = service.ImmediateReplyReceipt{MessageID: t.id, Status: status}
		return nil
	})
	return out, err
}

func lockImmediateReply(ctx context.Context, tx *sql.Tx, scope service.DelegationScope) (immediateReplyTarget, error) {
	var out immediateReplyTarget
	source := service.Fail("reply_now_source_inactive", 409, "当前消息已不可即时回复")
	v := scope.Identity
	if scope.ReportOnly || v.InputID != scope.InputID || !service.ValidID(scope.InputID) {
		return out, source
	}
	if scope.WebGroup != nil {
		var group string
		if err := tx.QueryRowContext(ctx, `SELECT web_group_id FROM manager_conversations WHERE id=$1 AND workspace_id=$2 AND web_group_id IS NOT NULL`, scope.ConversationID, scope.WorkspaceID).Scan(&group); err != nil {
			return out, visibleError(err)
		}
		if err := lockWebGroup(ctx, tx, scope.WorkspaceID, group); err != nil {
			return out, err
		}
	}
	var session string
	err := tx.QueryRowContext(ctx, `SELECT id FROM manager_sessions WHERE id=$1 AND mode='chat' AND workspace_id=$2
 AND conversation_id=$3 AND engine_id=$4 AND assignment_id=$5 AND generation=$6 FOR NO KEY UPDATE`,
		v.SessionID, scope.WorkspaceID, scope.ConversationID, v.EngineID, v.AssignmentID, v.Generation).Scan(&session)
	if errors.Is(err, sql.ErrNoRows) {
		return out, source
	}
	if err != nil {
		return out, err
	}
	// Use a fresh statement after the session lock. Steer, stop and turn completion
	// can change the effective input, including while a request waits on the lock.
	err = tx.QueryRowContext(ctx, `SELECT md5('reply_now:'||u.id::text)::uuid::text,t.id,COALESCE(c.web_user_id::text,''),
 COALESCE(c.web_group_id::text,''),COALESCE(c.channel_binding_id::text,''),COALESCE(n.id::text,''),COALESCE(n.connection_generation,0),a.name`+
		delegationTables+`
 JOIN manager_inputs u ON u.id=`+effectiveDelegatingInput+`
 LEFT JOIN manager_channel_inbox n ON n.input_id=u.id AND n.status='accepted' AND n.binding_id=c.channel_binding_id
  AND n.conversation_id=c.id AND n.principal_id=u.channel_principal_id AND n.connection_generation=u.channel_generation
 LEFT JOIN platform_channel_bindings b ON b.id=n.binding_id`+delegationFilter+`
 AND s.workspace_id=$5 AND s.conversation_id=$6 AND s.agent_id=$7 AND t.status='running'
 AND u.id=$8 AND COALESCE(u.submitted_by,u.channel_principal_id)=$9 AND u.source_kind='user' AND u.trigger_agent_loop
 AND u.admission_epoch=a.admission_epoch AND u.seq>s.stop_input_seq AND manager_input_actor_allowed(u.id)
 AND NOT EXISTS(SELECT FROM manager_human_chat_inputs h WHERE h.input_id=u.id)
 AND ((c.web_user_id=u.submitted_by AND c.channel_binding_id IS NULL AND c.web_group_id IS NULL)
 OR (c.web_group_id IS NOT NULL AND u.submitted_by IS NOT NULL AND c.channel_binding_id IS NULL)
 OR (n.id IS NOT NULL AND b.enabled AND b.connection_generation=n.connection_generation AND b.external_tenant_id=n.external_tenant_id))`,
		v.SessionID, v.EngineID, v.AssignmentID, v.Generation, scope.WorkspaceID, scope.ConversationID, scope.AgentID, scope.InputID, scope.ActorID).
		Scan(&out.id, &out.turn, &out.webUser, &out.webGroup, &out.binding, &out.inbox, &out.generation, &out.agentName)
	if errors.Is(err, sql.ErrNoRows) {
		return out, source
	}
	return out, err
}

func publishImmediateReply(ctx context.Context, tx *sql.Tx, scope service.DelegationScope, t immediateReplyTarget, text string) (string, error) {
	switch {
	case t.inbox != "":
		// The standard transactional outbox wake and provider-specific target
		// revalidation apply. No provider call occurs while holding this lock.
		_, err := tx.ExecContext(ctx, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text)
 VALUES($1,$2,$3,$4,'reply_now',$5)`, t.id, t.inbox, t.binding, t.generation, text)
		return "queued", err
	case t.webGroup != "":
		seq, err := nextWebGroupSeq(ctx, tx, t.webGroup)
		if err != nil {
			return "", err
		}
		// Leave origin_input_id to the final reply (unique in the group log).
		_, err = tx.ExecContext(ctx, `INSERT INTO manager_web_group_messages(id,workspace_id,group_id,seq,author_kind,agent_id,display_name,text)
 VALUES($1,$2,$3,$4,'assistant',$5,$6,$7)`, t.id, scope.WorkspaceID, t.webGroup, seq, scope.AgentID, channelLabel(t.agentName), text)
		return "published", err
	case t.webUser != "":
		st := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: scope.WorkspaceID, Session: scope.Identity.SessionID, Conversation: scope.ConversationID}}
		return "published", st.Event("agent.message", &scope.InputID, &t.turn, map[string]any{
			"source_kind": "reply_now", "message_id": t.id, "status": "completed",
			"content": []map[string]string{{"type": "text", "text": text}},
		})
	}
	return "", service.Fail("reply_now_source_inactive", 409, "当前消息已不可即时回复")
}
