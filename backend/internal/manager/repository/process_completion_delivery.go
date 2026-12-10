package repository

import "context"

// Only a completed main-chat Agent response (not the Runner event) can become a
// message. Pin replies to the Inbox authorized by the original user input.
func (s *Store) materializeProcessCompletionReplies(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO manager_channel_deliveries(id,inbox_id,binding_id,connection_generation,kind,text,content_format)
 SELECT gen_random_uuid(),n.id,n.binding_id,n.connection_generation,'process_reply:'||t.id::text,t.result_summary,
 CASE WHEN b.provider IN ('feishu','dingtalk') THEN 'markdown' ELSE 'text' END
 FROM manager_turns t JOIN manager_inputs i ON i.id=t.input_id
 JOIN manager_process_completions p ON (p.session_id,p.process_id)=(i.session_id,i.process_completion_id)
 JOIN manager_sessions s ON s.id=i.session_id
 JOIN manager_channel_inbox n ON n.input_id=p.reply_origin_input_id AND n.conversation_id=s.conversation_id
 JOIN platform_channel_bindings b ON b.id=n.binding_id
 WHERE s.mode='chat' AND t.status='completed' AND n.status='accepted'
 AND btrim(COALESCE(t.result_summary,''))<>''
 AND i.channel_principal_id=n.principal_id AND i.channel_generation=n.connection_generation
 AND manager_runtime_input_actor_allowed(i.id) AND manager_runtime_input_actor_allowed(n.input_id)
 AND manager_channel_actor_allowed(n.principal_id,n.conversation_id,n.connection_generation)
 AND NOT EXISTS(SELECT FROM manager_channel_deliveries d WHERE d.inbox_id=n.id AND d.kind='process_reply:'||t.id::text)
 ORDER BY t.finished_at,t.id LIMIT 50 ON CONFLICT(inbox_id,kind) DO NOTHING`)
	return err
}
