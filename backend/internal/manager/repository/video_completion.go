package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/unrealm-ai/kikoteam/backend/internal/manager/service"
)

func taskVideoStatuses(ctx context.Context, tx *sql.Tx, id string) ([]service.TaskVideoStatus, error) {
	rows, e := tx.QueryContext(ctx, "SELECT id,status,seconds FROM platform_video_generations WHERE task_id=$1 ORDER BY started_at DESC,id DESC LIMIT 20", id)
	if e != nil {
		return nil, e
	}
	defer rows.Close() //nolint:errcheck // Iteration errors checked below.
	var out []service.TaskVideoStatus
	for rows.Next() {
		var v service.TaskVideoStatus
		if e = rows.Scan(&v.ID, &v.Status, &v.Seconds); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// NotifyVideo delivers one result to its original session, in the same transaction
// that marks the generation notified. Its authority follows the original input.
func (s *Store) NotifyVideo(ctx context.Context, tx *sql.Tx, id, status string) error {
	var workspace, session, conversation, source, mode, turn string
	err := tx.QueryRowContext(ctx, `SELECT s.workspace_id,s.id,coalesce(s.conversation_id::text,''),i.id,s.mode,coalesce(i.turn_id::text,'')
 FROM platform_video_generations g JOIN manager_inputs i ON i.id=g.input_id JOIN manager_sessions s ON s.id=g.session_id JOIN platform_agents a ON a.id=s.agent_id
 LEFT JOIN manager_conversations c ON c.id=s.conversation_id LEFT JOIN manager_task_spaces p ON p.id=s.task_space_id
 WHERE g.id=$1 AND s.lifecycle='active' AND coalesce(c.lifecycle,p.lifecycle)='active' AND s.stop_revision=g.stop_revision
 AND s.stop_revision=s.applied_stop_revision AND a.enabled AND a.admission_epoch=i.admission_epoch AND manager_input_actor_allowed(i.id)
 AND NOT EXISTS(SELECT FROM manager_human_requests h WHERE h.id=i.human_request_id AND h.state='revised')
 AND i.work_assignment_id IS NULL AND i.notification_id IS NULL FOR UPDATE OF s`, id).Scan(&workspace, &session, &conversation, &source, &mode, &turn)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if mode == "chat" {
		return s.publishChatVideo(ctx, tx, workspace, session, conversation, source, turn, id, status)
	}
	msg := "原请求 " + id + " 的视频生成失败，未扣积分。请回报结果。"
	if status == "ready" {
		msg = "视频生成已完成。已保存固定原片 outputs/videos/" + id + ".mp4 。请按原任务要求继续剪辑或调用 artifact_publish 发布该路径，并回报成片。"
	}
	var seq int64
	if err = tx.QueryRowContext(ctx, "UPDATE manager_sessions SET last_input_seq=last_input_seq+1 WHERE id=$1 RETURNING last_input_seq", session).Scan(&seq); err != nil {
		return err
	}
	in := service.NewID()
	_, err = tx.ExecContext(ctx, `INSERT INTO manager_inputs(id,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,trigger_event_id,admission_epoch,web_group_member_epoch,delegated_from_input_id,seq,text,source_kind,delivery_mode,trigger_agent_loop,context_state,video_generation_id)
 SELECT $2,workspace_id,session_id,submitted_by,channel_principal_id,channel_generation,trigger_event_id,admission_epoch,web_group_member_epoch,delegated_from_input_id,$3,$4,'system','queue',true,'pending',$5 FROM manager_inputs WHERE id=$1`, source, in, seq, msg, id)
	if err != nil {
		return err
	}
	st := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: workspace, Session: session, Conversation: conversation}}
	v, err := st.Input(in)
	if err != nil {
		return err
	}
	return st.Event("input.updated", &in, nil, service.InputFields(v))
}

// The reconciler owns the completion. Deliver the immutable original to the
// requesting chat without granting another model turn or submitting a new job.
func (s *Store) publishChatVideo(ctx context.Context, tx *sql.Tx, workspace, session, conversation, input, turn, id, status string) error {
	message := "视频生成失败，未扣积分。"
	if status == "ready" {
		p := "outputs/videos/" + id + ".mp4"
		data, err := service.VideoOriginal(s.RuntimeRoot, workspace, id)
		if err != nil {
			return err
		}
		file, err := s.recordArtifact(ctx, tx, workspace, turn, p, data)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO manager_artifact_selections(chat_turn_id,artifact_id,inbox_id)
 SELECT $1,$2,n.id FROM manager_channel_inbox n WHERE n.input_id=$3 AND n.status='accepted'
 AND n.conversation_id=$4 AND manager_channel_actor_allowed(n.principal_id,n.conversation_id,n.connection_generation)
 ON CONFLICT DO NOTHING`, turn, file.ID, input, conversation)
		if err != nil {
			return err
		}
		message = "视频已生成，可在本对话的项目文件中查看：" + p
	} else {
		_, err := tx.ExecContext(ctx, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text)
 SELECT gen_random_uuid(),id,binding_id,connection_generation,'video:'||$1::text,$2
 FROM manager_channel_inbox WHERE input_id=$3 AND conversation_id=$4 AND status='accepted' ON CONFLICT(inbox_id,kind) DO NOTHING`, id, message, input, conversation)
		if err != nil {
			return err
		}
	}
	st := sessionTx{ctx: ctx, tx: tx, target: service.Target{Workspace: workspace, Session: session, Conversation: conversation}}
	return st.Event("agent.message", nil, nil, map[string]any{"source_kind": "video_generation", "message_id": id, "content": []map[string]string{{"type": "text", "text": message}}})
}
