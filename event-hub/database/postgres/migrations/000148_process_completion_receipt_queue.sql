-- +goose Up
-- A receipt can be acknowledged before any decision to resume. Previous
-- receipts have no payload and are already settled.
ALTER TABLE manager_process_completions
 ADD COLUMN outcome text CHECK(outcome IN ('succeeded','failed','cancelled','timed_out','unknown')),
 ADD COLUMN exit_code smallint CHECK(exit_code BETWEEN 0 AND 255),
 ADD COLUMN next_attempt_at timestamptz,
 ADD CONSTRAINT manager_process_receipt_payload CHECK(
   (next_attempt_at IS NULL OR outcome IS NOT NULL)
   AND (exit_code IS NULL OR outcome IS NOT NULL AND outcome<>'unknown')
   AND (outcome IS DISTINCT FROM 'succeeded' OR (exit_code IS NOT NULL AND exit_code=0))
   AND (outcome IS DISTINCT FROM 'failed' OR exit_code IS DISTINCT FROM 0)
 );
CREATE INDEX manager_process_completion_due ON manager_process_completions(next_attempt_at,session_id,process_id)
 WHERE next_attempt_at IS NOT NULL;

-- Classify the origin independently of actor authorization. Operations that
-- already check the actor can reuse this classification without a second check.
-- +goose StatementBegin
CREATE FUNCTION manager_ordinary_chat_source(input_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT EXISTS (SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 WHERE i.id=$1 AND s.mode='chat' AND i.source_kind='user' AND i.trigger_agent_loop
 AND NOT EXISTS (SELECT FROM manager_human_chat_inputs h WHERE h.input_id=i.id));
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_ordinary_chat_input(input_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN manager_ordinary_chat_source($1) THEN manager_input_actor_allowed($1) ELSE false END;
$$;
-- +goose StatementEnd

-- +goose Down
-- Runner removes a receipt once Manager commits it. A downgrade cannot
-- drop the only copy of an unprocessed result.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM manager_process_completions WHERE next_attempt_at IS NOT NULL) THEN
  RAISE EXCEPTION 'settle pending Bash receipts before rollback';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX manager_process_completion_due;
ALTER TABLE manager_process_completions
 DROP CONSTRAINT manager_process_receipt_payload,
 DROP COLUMN next_attempt_at, DROP COLUMN exit_code, DROP COLUMN outcome;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_ordinary_chat_input(input_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT EXISTS (SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 WHERE i.id=$1 AND s.mode='chat' AND i.source_kind='user' AND i.trigger_agent_loop
 AND manager_input_actor_allowed(i.id)
 AND NOT EXISTS (SELECT FROM manager_human_chat_inputs h WHERE h.input_id=i.id));
$$;
-- +goose StatementEnd
DROP FUNCTION manager_ordinary_chat_source(uuid);
