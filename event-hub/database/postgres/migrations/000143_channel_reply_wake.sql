-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION manager_notify_channel_materialize() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status IN ('completed','failed','canceled','interrupted')
 AND OLD.status IS DISTINCT FROM NEW.status
 AND EXISTS (SELECT FROM manager_sessions s JOIN manager_conversations c ON c.id=s.conversation_id
             WHERE s.id=NEW.session_id AND s.mode='chat' AND c.channel_binding_id IS NOT NULL) THEN
  PERFORM pg_notify('kiko_channel_materialize_v1','');
 END IF;
 RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_turn_channel_materialize AFTER UPDATE OF status ON manager_turns
 FOR EACH ROW EXECUTE FUNCTION manager_notify_channel_materialize();

-- +goose StatementBegin
CREATE FUNCTION manager_notify_channel_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS (SELECT FROM materialized_channel_deliveries) THEN
  PERFORM pg_notify('kiko_channel_delivery_v1','');
 END IF;
 RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_channel_delivery_wake AFTER INSERT ON manager_channel_deliveries
 REFERENCING NEW TABLE AS materialized_channel_deliveries FOR EACH STATEMENT EXECUTE FUNCTION manager_notify_channel_delivery();

-- +goose Down
DROP TRIGGER manager_channel_delivery_wake ON manager_channel_deliveries;
DROP FUNCTION manager_notify_channel_delivery();
DROP TRIGGER manager_turn_channel_materialize ON manager_turns;
DROP FUNCTION manager_notify_channel_materialize();
