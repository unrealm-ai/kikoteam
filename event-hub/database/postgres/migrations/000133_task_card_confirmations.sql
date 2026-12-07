-- +goose Up
ALTER TABLE manager_human_requests
 ADD COLUMN card_task_id uuid REFERENCES manager_tasks(id) ON DELETE CASCADE,
 ADD COLUMN card_edition integer,
 ADD COLUMN card_gate_released_at timestamptz,
 ADD CONSTRAINT manager_human_requests_card_shape CHECK ((card_task_id IS NULL) = (card_edition IS NULL));
DROP INDEX manager_human_requests_active;
CREATE UNIQUE INDEX manager_human_requests_active ON manager_human_requests(session_id)
 WHERE card_task_id IS NULL AND state IN ('preparing','pending','blocked');
CREATE UNIQUE INDEX manager_human_requests_active_card ON manager_human_requests(card_task_id)
 WHERE card_task_id IS NOT NULL AND card_gate_released_at IS NULL
 AND state IN ('preparing','pending','blocked','revised');

-- +goose StatementBegin
CREATE FUNCTION manager_task_card_confirmation_current(r manager_human_requests, s manager_sessions)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(
  SELECT FROM manager_tasks k JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
  LEFT JOIN manager_sessions ex ON ex.task_id=k.id
  WHERE k.id=r.card_task_id AND r.card_gate_released_at IS NULL
   AND k.workspace_id=r.workspace_id AND k.card_edition=r.card_edition
   AND e.state IN ('working','awaiting_files') AND COALESCE(ex.id,k.source_chat_session_id)=s.id
 );
$$;
-- +goose StatementEnd
