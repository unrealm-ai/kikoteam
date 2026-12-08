-- +goose Up
ALTER TABLE manager_sessions ADD COLUMN card_released_at timestamptz,
 ADD COLUMN card_handoff_execution boolean NOT NULL DEFAULT false,
 ADD COLUMN task_origin_conversation_id uuid GENERATED ALWAYS AS
 (CASE WHEN NOT card_handoff_execution THEN conversation_id END) STORED,
 ADD CONSTRAINT manager_session_handoff_task_only CHECK (NOT card_handoff_execution OR mode='task');
-- Keep the original conversation/card integrity for ordinary runs. A
-- handoff has a new employee-scoped execution conversation, not a new card.
ALTER TABLE manager_tasks ADD CONSTRAINT manager_tasks_workspace_task UNIQUE(workspace_id,id);
ALTER TABLE manager_sessions DROP CONSTRAINT manager_sessions_workspace_id_conversation_id_task_id_fkey;
ALTER TABLE manager_sessions ADD FOREIGN KEY(workspace_id,task_origin_conversation_id,task_id) REFERENCES manager_tasks(workspace_id,conversation_id,id),
 ADD FOREIGN KEY(workspace_id,task_id) REFERENCES manager_tasks(workspace_id,id);
ALTER TABLE manager_sessions DROP CONSTRAINT manager_sessions_task_id_key;
CREATE UNIQUE INDEX manager_sessions_current_task ON manager_sessions(task_id) WHERE card_released_at IS NULL;

CREATE TABLE manager_task_card_handoffs (
 id uuid PRIMARY KEY,
 task_id uuid NOT NULL,
 edition integer NOT NULL,
 source_session_id uuid NOT NULL REFERENCES manager_sessions(id),
 source_turn_id uuid NOT NULL UNIQUE REFERENCES manager_turns(id),
 source_input_id uuid NOT NULL REFERENCES manager_inputs(id),
 authority_input_id uuid NOT NULL REFERENCES manager_inputs(id),
 source_agent_id uuid NOT NULL REFERENCES platform_agents(id),
 target_agent_id uuid NOT NULL REFERENCES platform_agents(id),
 target_epoch bigint NOT NULL,
 source_stop_revision bigint NOT NULL,
 operation_id text NOT NULL,
 facts text NOT NULL,
 state text NOT NULL DEFAULT 'preparing' CHECK (state IN ('preparing','safe','committed','blocked','cancelled')),
 fenced_at timestamptz,
 destination_session_id uuid UNIQUE REFERENCES manager_sessions(id),
 error_code text,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY (task_id,edition) REFERENCES manager_task_card_editions(task_id,edition),
 CHECK (source_agent_id<>target_agent_id),
 CHECK ((state='committed')=(destination_session_id IS NOT NULL))
);
CREATE UNIQUE INDEX manager_task_card_pending_handoff ON manager_task_card_handoffs(task_id) WHERE state IN ('preparing','safe');
CREATE INDEX manager_task_card_handoff_history ON manager_task_card_handoffs(task_id,created_at,id);

ALTER TABLE manager_inputs ADD COLUMN card_handoff_id uuid REFERENCES manager_task_card_handoffs(id);
ALTER TABLE manager_inputs DROP CONSTRAINT manager_input_actor;
ALTER TABLE manager_inputs ADD CONSTRAINT manager_input_actor CHECK (
 num_nonnulls(submitted_by,channel_principal_id,trigger_event_id,notification_id,work_assignment_id,card_handoff_id)=1
 AND (channel_principal_id IS NULL)=(channel_generation IS NULL));
ALTER TABLE manager_inputs ADD CONSTRAINT manager_card_handoff_input CHECK (
 card_handoff_id IS NULL OR (source_kind IN ('system','human_confirmation') AND trigger_agent_loop AND delivery_mode='queue'));

ALTER FUNCTION manager_input_actor_allowed(uuid) RENAME TO manager_input_actor_before_card_handoff;
ALTER FUNCTION manager_input_admission_allowed(uuid) RENAME TO manager_input_admission_before_card_handoff;
-- +goose StatementBegin
CREATE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE
 WHEN s.card_released_at IS NOT NULL THEN false
 WHEN i.card_handoff_id IS NULL THEN manager_input_actor_before_card_handoff(i.id)
 ELSE EXISTS (
  SELECT FROM manager_task_card_handoffs h JOIN manager_tasks k ON k.id=h.task_id
  JOIN platform_agents target ON target.id=h.target_agent_id
  JOIN platform_agents sender ON sender.id=h.source_agent_id
  JOIN manager_inputs authority ON authority.id=h.authority_input_id
  JOIN manager_sessions origin ON origin.id=authority.session_id
  WHERE h.id=i.card_handoff_id AND h.state='committed' AND h.destination_session_id=s.id AND k.id=s.task_id
  AND k.workspace_id=i.workspace_id AND target.workspace_id=k.workspace_id AND sender.workspace_id=k.workspace_id
  AND s.agent_id=target.id AND target.enabled AND sender.enabled AND target.admission_epoch=i.admission_epoch
  AND target.admission_epoch=h.target_epoch AND manager_work_receiver_allows(target.id,sender.id)
  AND s.lifecycle='active' AND origin.lifecycle='active' AND manager_input_actor_before_card_handoff(authority.id)
  AND (i.id=s.initial_input_id OR EXISTS(SELECT FROM manager_human_requests q WHERE q.id=i.human_request_id
    AND q.resume_input_id=i.id AND q.session_id=s.id AND q.card_task_id=k.id
    AND q.state IN ('approved','revised') AND manager_task_card_confirmation_current(q,s)
    AND manager_human_recipient_name(q.workspace_id,q.agent_id,q.recipient,false) IS NOT NULL))
 ) END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=input_id;
$$;
CREATE FUNCTION manager_input_admission_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN s.card_released_at IS NOT NULL THEN false
 WHEN i.card_handoff_id IS NOT NULL THEN manager_input_actor_allowed(i.id)
 ELSE manager_input_admission_before_card_handoff(i.id) END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=input_id;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'task-card handoff history requires migration 134'; END $$;
-- +goose StatementEnd
