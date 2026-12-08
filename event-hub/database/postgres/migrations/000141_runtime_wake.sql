-- +goose Up
-- NOTIFY is a commit-ordered hint. The rows below, not notifications, are the queue.
-- +goose StatementBegin
CREATE FUNCTION manager_notify_runtime_input() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status='queued' AND NEW.trigger_agent_loop THEN
  IF TG_OP='INSERT' THEN
   PERFORM pg_notify('kiko_runtime_input_v1', NEW.session_id::text);
  ELSIF OLD.status IS DISTINCT FROM NEW.status OR OLD.trigger_agent_loop IS DISTINCT FROM NEW.trigger_agent_loop THEN
   PERFORM pg_notify('kiko_runtime_input_v1', NEW.session_id::text);
  END IF;
 END IF;
 RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_runtime_input_wake AFTER INSERT OR UPDATE OF status, trigger_agent_loop ON manager_inputs FOR EACH ROW EXECUTE FUNCTION manager_notify_runtime_input();

-- +goose StatementBegin
CREATE FUNCTION manager_notify_runtime_session() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.assignment_id IS DISTINCT FROM OLD.assignment_id OR NEW.stop_revision IS DISTINCT FROM OLD.stop_revision OR NEW.lifecycle IS DISTINCT FROM OLD.lifecycle THEN
  PERFORM pg_notify('kiko_runtime_session_v1', NEW.id::text);
 END IF;
 IF OLD.engine_id IS NOT NULL AND NEW.engine_id IS NULL THEN
  PERFORM pg_notify('kiko_runtime_input_v1', NEW.id::text);
 END IF;
 RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_runtime_session_wake AFTER UPDATE OF assignment_id, engine_id, stop_revision, lifecycle ON manager_sessions FOR EACH ROW EXECUTE FUNCTION manager_notify_runtime_session();

-- +goose Down
DROP TRIGGER manager_runtime_session_wake ON manager_sessions;
DROP FUNCTION manager_notify_runtime_session();
DROP TRIGGER manager_runtime_input_wake ON manager_inputs;
DROP FUNCTION manager_notify_runtime_input();
