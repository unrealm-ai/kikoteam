-- +goose Up
-- The editable config version is the intake CAS. Only a deliberate stop or
-- credential revocation advances the execution floor. On upgrade no version
-- already fenced by the legacy rules can come back to life.
ALTER TABLE manager_triggers
 ADD COLUMN min_execution_version bigint NOT NULL DEFAULT 1,
 ADD CONSTRAINT manager_triggers_execution_version_check
 CHECK (min_execution_version > 0 AND min_execution_version <= version);

UPDATE manager_triggers SET min_execution_version=version;

-- +goose StatementBegin
CREATE FUNCTION manager_bump_trigger_execution_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.enabled IS DISTINCT FROM OLD.enabled THEN
  NEW.version := GREATEST(NEW.version,OLD.version+1);
  NEW.min_execution_version := GREATEST(NEW.min_execution_version,NEW.version);
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_triggers_execution_version BEFORE UPDATE OF enabled ON manager_triggers
 FOR EACH ROW EXECUTE FUNCTION manager_bump_trigger_execution_version();

-- A committed receiver keeps its own capability grant, but a hard revoke
-- still fences the trigger generation that created the very same card.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_trigger_handoff_version_live(trigger_id uuid,workspace_id uuid,agent_id uuid,binding_version bigint)
 RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM manager_triggers tr WHERE tr.id=$1 AND tr.workspace_id=$2 AND tr.agent_id=$3
  AND tr.enabled AND $4 BETWEEN tr.min_execution_version AND tr.version);
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_trigger_input_allowed(input_id uuid) RETURNS boolean
 LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM manager_inputs i JOIN manager_trigger_events e ON e.id=i.trigger_event_id
 JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=s.task_id
 JOIN manager_triggers t ON t.id=e.trigger_id JOIN platform_agents a ON a.id=t.agent_id
 JOIN manager_task_spaces p ON p.id=s.task_space_id
 WHERE i.id=$1 AND t.enabled AND a.enabled AND p.lifecycle='active' AND s.lifecycle='active'
 AND e.workspace_id=t.workspace_id AND e.workspace_id=i.workspace_id AND e.agent_id=t.agent_id
 AND s.workspace_id=t.workspace_id AND s.agent_id=t.agent_id
 AND k.workspace_id=t.workspace_id AND k.agent_id=t.agent_id AND p.workspace_id=t.workspace_id
 AND k.task_space_id=p.id AND s.trigger_id=t.id AND k.trigger_id=t.id
 AND k.trigger_version=s.trigger_version AND s.trigger_version>=t.min_execution_version
 AND e.binding_version BETWEEN s.trigger_version AND t.version
 AND e.task_id=k.id AND e.session_id=s.id AND e.input_id=i.id AND e.status='accepted'
 AND i.submitted_by IS NULL AND i.channel_principal_id IS NULL);
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_trigger_input_allowed(input_id uuid) RETURNS boolean
 LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM manager_inputs i JOIN manager_trigger_events e ON e.id=i.trigger_event_id
 JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=s.task_id
 JOIN manager_triggers t ON t.id=e.trigger_id JOIN platform_agents a ON a.id=t.agent_id
 JOIN manager_task_spaces p ON p.id=s.task_space_id
 WHERE i.id=input_id AND t.enabled AND a.enabled AND p.lifecycle='active'
 AND e.workspace_id=i.workspace_id AND s.workspace_id=t.workspace_id AND s.agent_id=t.agent_id
 AND e.binding_version=t.version AND s.trigger_id=t.id AND s.trigger_version=t.version
 AND k.trigger_id=t.id AND k.trigger_version=t.version AND e.task_id=k.id AND e.session_id=s.id
 AND e.input_id=i.id AND e.status='accepted' AND i.submitted_by IS NULL AND i.channel_principal_id IS NULL);
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_trigger_handoff_version_live(trigger_id uuid,workspace_id uuid,agent_id uuid,binding_version bigint)
 RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM manager_triggers tr WHERE tr.id=$1 AND tr.workspace_id=$2 AND tr.agent_id=$3
  AND tr.enabled AND tr.version=$4);
$$;
-- +goose StatementEnd
DROP TRIGGER manager_triggers_execution_version ON manager_triggers;
DROP FUNCTION manager_bump_trigger_execution_version();
ALTER TABLE manager_triggers DROP CONSTRAINT manager_triggers_execution_version_check, DROP COLUMN min_execution_version;
