-- +goose Up
ALTER TABLE manager_tasks ADD COLUMN handoff_task_space_id uuid REFERENCES manager_task_spaces(id);
CREATE UNIQUE INDEX manager_task_handoff_space_unique ON manager_tasks(handoff_task_space_id) WHERE handoff_task_space_id IS NOT NULL;
ALTER TABLE manager_tasks ADD CONSTRAINT manager_task_handoff_space_origin CHECK
 (handoff_task_space_id IS NULL OR (task_space_id IS NULL AND conversation_id IS NOT NULL AND card_title IS NOT NULL)),
 ADD COLUMN execution_task_space_id uuid GENERATED ALWAYS AS (COALESCE(task_space_id,handoff_task_space_id)) STORED,
 ADD UNIQUE(workspace_id,execution_task_space_id,id);
-- Ordinary TaskSpace execution still requires the original employee. A
-- card handoff may change employees only within the card's bound space.
ALTER TABLE manager_sessions ADD COLUMN task_origin_space_id uuid GENERATED ALWAYS AS
 (CASE WHEN NOT card_handoff_execution THEN task_space_id END) STORED;
ALTER TABLE manager_sessions DROP CONSTRAINT manager_session_space_fk;
ALTER TABLE manager_sessions ADD CONSTRAINT manager_session_space_origin_fk
 FOREIGN KEY(workspace_id,task_origin_space_id,agent_id,task_id) REFERENCES manager_tasks(workspace_id,task_space_id,agent_id,id),
 ADD CONSTRAINT manager_session_card_execution_space_fk
 FOREIGN KEY(workspace_id,task_space_id,task_id) REFERENCES manager_tasks(workspace_id,execution_task_space_id,id);

ALTER TABLE manager_sessions ADD COLUMN legacy_task_sandbox boolean NOT NULL DEFAULT false
 CHECK (NOT legacy_task_sandbox OR (task_space_id IS NOT NULL AND task_id IS NOT NULL));

-- Existing task projects used task-<task ID>. Only the original execution may
-- continue to open that directory; do not infer its owner from the current handoff.
WITH original AS (
 SELECT DISTINCT ON (s.task_id) s.id,s.task_id FROM manager_sessions s
 JOIN manager_tasks k ON k.id=s.task_id AND k.task_space_id=s.task_space_id
 WHERE s.task_space_id IS NOT NULL AND NOT s.card_handoff_execution
 ORDER BY s.task_id,s.created_at,s.id
)
UPDATE manager_sessions s SET legacy_task_sandbox=true FROM original o WHERE s.id=o.id;

ALTER TABLE manager_conversation_sandboxes ADD COLUMN session_id uuid;
ALTER TABLE manager_conversation_sandboxes ADD UNIQUE(session_id),
 ADD FOREIGN KEY(workspace_id,session_id) REFERENCES manager_sessions(workspace_id,id);
ALTER TABLE manager_conversation_sandboxes DROP CONSTRAINT manager_sandbox_owner;
ALTER TABLE manager_conversation_sandboxes ADD CONSTRAINT manager_sandbox_owner
 CHECK ((conversation_id IS NOT NULL AND task_id IS NULL AND session_id IS NULL)
 OR (conversation_id IS NULL AND (session_id IS NOT NULL OR task_id IS NOT NULL)));

-- The legacy task_id remains a directory format marker, not a membership key.
UPDATE manager_conversation_sandboxes b SET session_id=s.id
 FROM manager_sessions s WHERE b.task_id=s.task_id AND s.legacy_task_sandbox;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_check_task_sandbox() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.session_id IS NOT NULL THEN
   IF NOT EXISTS(SELECT 1 FROM manager_sessions s WHERE s.id=NEW.session_id AND s.workspace_id=NEW.workspace_id
         AND s.conversation_id IS NULL AND s.task_space_id IS NOT NULL AND s.task_id IS NOT NULL
         AND ((NEW.task_id IS NULL AND NOT s.legacy_task_sandbox)
            OR (NEW.task_id=s.task_id AND s.legacy_task_sandbox))) THEN
     RAISE EXCEPTION 'invalid execution-session sandbox owner';
   END IF;
 ELSIF NEW.task_id IS NOT NULL AND (TG_OP='INSERT' OR NOT EXISTS(
   SELECT 1 FROM manager_tasks k WHERE k.id=NEW.task_id AND k.workspace_id=NEW.workspace_id AND k.task_space_id IS NOT NULL)) THEN
   RAISE EXCEPTION 'legacy task sandbox cannot be allocated without a session';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'session-scoped sandboxes require migration 136'; END $$;
-- +goose StatementEnd
