-- +goose Up
CREATE TABLE manager_chat_intermediate_replies (
 message_id uuid PRIMARY KEY,
 session_id uuid NOT NULL,
 event_seq bigint NOT NULL,
 turn_id uuid NOT NULL,
 web_group boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(session_id,event_seq),
 FOREIGN KEY(session_id,event_seq) REFERENCES manager_session_events(session_id,seq) ON DELETE CASCADE
);
CREATE INDEX manager_chat_intermediate_pending ON manager_chat_intermediate_replies(web_group,created_at,message_id);
CREATE INDEX manager_chat_intermediate_by_turn ON manager_chat_intermediate_replies(turn_id);

-- +goose StatementBegin
CREATE FUNCTION manager_queue_chat_intermediate() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE via_group boolean;
BEGIN
 SELECT c.web_group_id IS NOT NULL INTO via_group
 FROM manager_sessions s JOIN manager_conversations c ON c.id=s.conversation_id
 WHERE s.id=NEW.session_id AND s.mode='chat'
 AND (c.channel_binding_id IS NOT NULL OR c.web_group_id IS NOT NULL);
 IF FOUND THEN
  INSERT INTO manager_chat_intermediate_replies(message_id,session_id,event_seq,turn_id,web_group)
  VALUES ((NEW.event->>'message_id')::uuid,NEW.session_id,NEW.seq,(NEW.event->>'turn_id')::uuid,via_group)
  ON CONFLICT DO NOTHING;
  IF NOT via_group THEN PERFORM pg_notify('kiko_channel_materialize_v1',''); END IF;
 END IF;
 RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_session_chat_intermediate AFTER INSERT ON manager_session_events
 FOR EACH ROW WHEN (NEW.event->>'type'='agent.message' AND NEW.event->>'source_kind'='chat_intermediate')
 EXECUTE FUNCTION manager_queue_chat_intermediate();

-- +goose Down
DROP TRIGGER manager_session_chat_intermediate ON manager_session_events;
DROP FUNCTION manager_queue_chat_intermediate();
DROP TABLE manager_chat_intermediate_replies;
