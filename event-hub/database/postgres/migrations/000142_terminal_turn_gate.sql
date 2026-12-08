-- +goose Up
CREATE INDEX manager_human_request_source_turn ON manager_human_requests(turn_id);
-- +goose StatementBegin
-- The intent row closes admission for its source turn when committed. Fenced_at
-- is deliberately separate: only Engine writes it after native queue drain.
CREATE FUNCTION manager_turn_accepts_tool_calls(p_turn uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT NOT EXISTS(SELECT FROM manager_human_requests r
                   WHERE r.turn_id=p_turn)
    AND NOT EXISTS(SELECT FROM manager_task_card_handoffs h WHERE h.source_turn_id=p_turn)
    AND NOT EXISTS(SELECT FROM manager_work_boundaries b WHERE b.turn_id=p_turn)
$$;
-- +goose StatementEnd

-- Do not wake handoff dispatch on receipt: only a fully settled source turn
-- may release the original card and start the destination session.
-- +goose StatementBegin
CREATE FUNCTION manager_notify_safe_card_handoff() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.state='safe' AND OLD.state IS DISTINCT FROM NEW.state THEN
  PERFORM pg_notify('kiko_runtime_boundary_v1', NEW.id::text);
 END IF;
 RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_safe_card_handoff_wake AFTER UPDATE OF state ON manager_task_card_handoffs
 FOR EACH ROW EXECUTE FUNCTION manager_notify_safe_card_handoff();

-- +goose Down
DROP TRIGGER manager_safe_card_handoff_wake ON manager_task_card_handoffs;
DROP FUNCTION manager_notify_safe_card_handoff();
DROP FUNCTION manager_turn_accepts_tool_calls(uuid);
DROP INDEX manager_human_request_source_turn;
