-- +goose Up
ALTER TABLE manager_task_card_handoffs
 ADD COLUMN source_lifecycle_epoch bigint,
 ADD COLUMN target_lifecycle_epoch bigint,
 ADD COLUMN target_capabilities jsonb,
 ADD CONSTRAINT manager_card_handoff_admission CHECK (
  (source_lifecycle_epoch IS NULL AND target_lifecycle_epoch IS NULL AND target_capabilities IS NULL) OR
  (source_lifecycle_epoch IS NOT NULL AND source_lifecycle_epoch>0 AND target_lifecycle_epoch IS NOT NULL
   AND target_lifecycle_epoch>0 AND target_capabilities IS NOT NULL AND jsonb_typeof(target_capabilities)='object')
 );

-- Verify the exact trigger that originally accepted this card, but not the
-- old employee's current ability package or the immediate resume input.
-- Migration 156 replaces equality with its hard execution version floor.
-- +goose StatementBegin
CREATE FUNCTION manager_trigger_handoff_version_live(trigger_id uuid,workspace_id uuid,agent_id uuid,binding_version bigint)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM manager_triggers tr
 WHERE tr.id=$1 AND tr.workspace_id=$2 AND tr.agent_id=$3 AND tr.enabled AND tr.version=$4);
$$;
-- +goose StatementEnd

-- After ownership transfers, the new employee's authority derives from the
-- committed handoff, not the originator's current usage or the receiver's
-- current default allowlist. Scope is still this same active card, version and
-- execution; approval resumes still require their own binding and recipient.
-- +goose StatementBegin
CREATE FUNCTION manager_admitted_card_handoff_input_live(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT COALESCE((
  SELECT h.state='committed' AND h.destination_session_id=s.id AND s.card_handoff_execution
   AND s.mode='task' AND s.lifecycle='active' AND p.lifecycle='active' AND s.card_released_at IS NULL
   AND target.enabled AND target.chat_lifecycle_epoch=h.target_lifecycle_epoch
   -- A trigger-origin card keeps the originating event's explicit stop or
   -- credential-revoke boundary without giving the recipient TriggerScope.
   AND (k.trigger_id IS NULL OR manager_trigger_handoff_version_live(k.trigger_id,k.workspace_id,k.agent_id,k.trigger_version))
   AND (i.id=s.initial_input_id OR (
    i.card_control_supplement AND i.source_kind='system' AND i.focus_task_id=k.id
    OR EXISTS(SELECT FROM manager_human_requests q WHERE q.id=i.human_request_id
      AND q.resume_input_id=i.id AND q.session_id=s.id AND q.card_task_id=k.id
      AND q.state IN ('approved','revised') AND manager_task_card_confirmation_current(q,s)
      AND manager_human_recipient_name(q.workspace_id,q.agent_id,q.recipient,false) IS NOT NULL)
   ))
   -- The first input remains the authority anchor for a new edition after
   -- it has settled. A queued/running input must still bind the live edition.
   AND (i.id=s.initial_input_id AND i.status IN ('processed','rejected','canceled')
        OR EXISTS(SELECT FROM manager_task_card_inputs f WHERE f.input_id=i.id AND f.task_id=k.id AND f.edition=k.card_edition))
  FROM manager_inputs i
  JOIN manager_task_card_handoffs h ON h.id=i.card_handoff_id AND h.target_lifecycle_epoch IS NOT NULL
  JOIN manager_sessions s ON s.id=i.session_id AND s.workspace_id=i.workspace_id
  JOIN manager_tasks k ON k.id=h.task_id AND k.id=s.task_id AND k.workspace_id=s.workspace_id
  JOIN manager_task_spaces p ON p.id=s.task_space_id AND p.workspace_id=s.workspace_id
  JOIN platform_agents target ON target.id=h.target_agent_id AND target.id=s.agent_id AND target.workspace_id=s.workspace_id
  WHERE i.id=$1
 ), CASE WHEN EXISTS(SELECT FROM manager_inputs i JOIN manager_task_card_handoffs h ON h.id=i.card_handoff_id
                          WHERE i.id=$1 AND h.target_lifecycle_epoch IS NOT NULL) THEN false ELSE NULL END);
$$;
-- +goose StatementEnd

ALTER FUNCTION manager_input_actor_before_web_card_comment(uuid) RENAME TO manager_input_actor_before_card_handoff_admission;

-- +goose StatementBegin
CREATE FUNCTION manager_input_actor_before_web_card_comment(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT COALESCE(manager_admitted_card_handoff_input_live($1),manager_input_actor_before_card_handoff_admission($1));
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM manager_task_card_handoffs WHERE target_lifecycle_epoch IS NOT NULL) THEN
  RAISE EXCEPTION 'preserve accepted task-card handoffs; use a forward migration';
 END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION manager_input_actor_before_web_card_comment(uuid);
ALTER FUNCTION manager_input_actor_before_card_handoff_admission(uuid) RENAME TO manager_input_actor_before_web_card_comment;
DROP FUNCTION manager_admitted_card_handoff_input_live(uuid);
DROP FUNCTION manager_trigger_handoff_version_live(uuid,uuid,uuid,bigint);
ALTER TABLE manager_task_card_handoffs DROP CONSTRAINT manager_card_handoff_admission,
 DROP COLUMN source_lifecycle_epoch,DROP COLUMN target_lifecycle_epoch,DROP COLUMN target_capabilities;
