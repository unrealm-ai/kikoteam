package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// The Engine writes a complete assistant message. Manager projects that event
// into the original conversation through the existing durable delivery paths.
func (s *Store) materializeChatIntermediateReplies(ctx context.Context, webGroup bool) error {
	for range 50 {
		var id string
		err := s.DB.QueryRowContext(ctx, `SELECT message_id FROM manager_chat_intermediate_replies
   WHERE web_group=$1 ORDER BY created_at,message_id LIMIT 1`, webGroup).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		more, err := s.materializeChatIntermediate(ctx, id)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

// Materialize a bounded snapshot rather than repeatedly picking a single
// global head. A locked or failed item leaves only that native session pending.
func (s *Store) materializeChannelIntermediates(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT message_id,session_id FROM manager_chat_intermediate_replies
 WHERE NOT web_group
 ORDER BY row_number() OVER (PARTITION BY session_id ORDER BY created_at,message_id),created_at,message_id LIMIT 50`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // Explicit close checked below.
	type item struct{ id, session string }
	var pending []item
	for rows.Next() {
		var v item
		if err = rows.Scan(&v.id, &v.session); err != nil {
			return errors.Join(err, rows.Close())
		}
		pending = append(pending, v)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var result error
	skipped := make(map[string]bool)
	for _, v := range pending {
		if skipped[v.session] {
			continue
		}
		var more bool
		if err = runChannelMaterializationItem(ctx, func(step context.Context) error {
			var problem error
			more, problem = s.materializeChatIntermediate(step, v.id)
			return problem
		}); err != nil {
			s.channelLog(ctx, "channel.materialization_retry", "stage", "intermediate", "session_id", v.session, "message_id", v.id, "error_code", channelErrorCode(err))
			result = errors.Join(result, err)
		}
		if err != nil || !more {
			skipped[v.session] = true
		}
	}
	return result
}

type intermediateReply struct {
	workspace, agent, name, group, inbox, binding, text string
	generation                                          int64
}

func (s *Store) materializeChatIntermediate(ctx context.Context, id string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var claimed string
	err = tx.QueryRowContext(ctx, `SELECT p.message_id FROM manager_chat_intermediate_replies p WHERE p.message_id=$1
 AND (p.web_group OR NOT EXISTS (SELECT FROM manager_chat_intermediate_replies prior
 WHERE NOT prior.web_group AND prior.session_id=p.session_id AND (prior.created_at,prior.message_id)<(p.created_at,p.message_id)))
 FOR UPDATE OF p SKIP LOCKED`, id).Scan(&claimed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var v intermediateReply
	// The persisted native message pins the actual input; prove it is still an
	// ordinary request by the original speaker in the same live conversation.
	// There is no user/model-supplied routing parameter.
	err = tx.QueryRowContext(ctx, `SELECT s.workspace_id,s.agent_id,a.name,COALESCE(c.web_group_id::text,''),
 COALESCE(n.id::text,''),COALESCE(n.binding_id::text,''),COALESCE(n.connection_generation,0),
 COALESCE((SELECT string_agg(part->>'text',E'\n\n' ORDER BY ord)
 FROM jsonb_array_elements(e.event->'content') WITH ORDINALITY AS parts(part,ord) WHERE part->>'type'='text'),'')
 FROM manager_chat_intermediate_replies p
 JOIN manager_session_events e ON e.session_id=p.session_id AND e.seq=p.event_seq
 JOIN manager_sessions s ON s.id=p.session_id
 JOIN manager_conversations c ON c.id=s.conversation_id AND c.workspace_id=s.workspace_id
 JOIN platform_agents a ON a.id=s.agent_id
 JOIN manager_turns t ON t.id=p.turn_id AND t.session_id=s.id
 JOIN manager_inputs root ON root.id=t.input_id
 JOIN manager_inputs i ON i.id=(e.event->>'input_id')::uuid AND i.turn_id=t.id AND i.session_id=s.id
 LEFT JOIN manager_channel_inbox n ON n.input_id=i.id AND n.conversation_id=c.id
   AND n.binding_id=c.channel_binding_id AND n.status='accepted' AND n.principal_id=i.channel_principal_id
   AND n.connection_generation=i.channel_generation
 LEFT JOIN platform_channel_bindings b ON b.id=n.binding_id AND b.enabled AND b.connection_generation=n.connection_generation
   AND b.identity_epoch=n.identity_epoch AND b.external_tenant_id=n.external_tenant_id
 WHERE p.message_id=$1 AND e.event->>'source_kind'='chat_intermediate' AND e.event->>'status'='completed'
 AND s.mode='chat' AND s.lifecycle='active' AND c.lifecycle='active' AND t.status IN ('running','completed')
 AND a.enabled AND manager_execution_epoch_matches(i.id,a.admission_epoch) AND manager_execution_epoch_matches(root.id,a.admission_epoch)
 AND i.seq>s.stop_input_seq AND root.seq>s.stop_input_seq AND i.status IN ('started','processed')
 AND (i.context_state='committed' OR (i.id=root.id AND i.context_state IS NULL))
 AND i.submitted_by IS NOT DISTINCT FROM root.submitted_by
 AND i.channel_principal_id IS NOT DISTINCT FROM root.channel_principal_id
 AND i.channel_generation IS NOT DISTINCT FROM root.channel_generation
 AND (manager_ordinary_chat_source(root.id) AND manager_runtime_input_actor_allowed(root.id)) AND (manager_ordinary_chat_source(i.id) AND manager_runtime_input_actor_allowed(i.id))
 AND ((p.web_group AND c.web_group_id IS NOT NULL AND i.submitted_by IS NOT NULL)
   OR (NOT p.web_group AND b.id IS NOT NULL))`, claimed).Scan(&v.workspace, &v.agent, &v.name, &v.group, &v.inbox, &v.binding, &v.generation, &v.text)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		if text := strings.TrimSpace(v.text); text != "" {
			if v.group != "" {
				if err = publishWebGroupIntermediate(ctx, tx, claimed, v, text); err != nil {
					return false, err
				}
			} else if v.inbox != "" {
				_, err = tx.ExecContext(ctx, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text)
 VALUES($1::uuid,$2,$3,$4,'chat_intermediate:'||$1::uuid::text,$5) ON CONFLICT(inbox_id,kind) DO NOTHING`, claimed, v.inbox, v.binding, v.generation, text)
				if err != nil {
					return false, err
				}
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM manager_chat_intermediate_replies WHERE message_id=$1`, claimed); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func publishWebGroupIntermediate(ctx context.Context, tx *sql.Tx, id string, v intermediateReply, text string) error {
	var group string
	err := tx.QueryRowContext(ctx, `SELECT id FROM platform_web_groups WHERE id=$1 AND workspace_id=$2 AND status='active' FOR SHARE`, v.group, v.workspace).Scan(&group)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Stop, revoke and archive may happen while waiting for the group lock.
	var allowed bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM manager_chat_intermediate_replies p
 JOIN manager_session_events e ON e.session_id=p.session_id AND e.seq=p.event_seq
 JOIN manager_sessions s ON s.id=p.session_id
 JOIN manager_inputs i ON i.id=(e.event->>'input_id')::uuid AND i.session_id=s.id
 JOIN platform_agents a ON a.id=s.agent_id
 WHERE p.message_id=$1 AND s.lifecycle='active' AND a.enabled
 AND manager_execution_epoch_matches(i.id,a.admission_epoch) AND i.seq>s.stop_input_seq
 AND (manager_ordinary_chat_source(i.id) AND manager_runtime_input_actor_allowed(i.id)))`, id).Scan(&allowed); err != nil || !allowed {
		return err
	}
	seq, err := nextWebGroupSeq(ctx, tx, group)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_web_group_messages(id,workspace_id,group_id,seq,author_kind,agent_id,display_name,text)
  VALUES($1,$2,$3,$4,'assistant',$5,$6,$7) ON CONFLICT(id) DO NOTHING`, id, v.workspace, group, seq, v.agent, channelLabel(v.name), text)
	return err
}
