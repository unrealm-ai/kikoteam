-- +goose Up
ALTER TABLE manager_inputs ADD COLUMN card_control_supplement boolean NOT NULL DEFAULT false,
 ADD CONSTRAINT manager_card_control_supplement CHECK (
 NOT card_control_supplement OR (source_kind='system' AND focus_task_id IS NOT NULL AND trigger_agent_loop AND delivery_mode='queue'));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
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
  AND (i.id=s.initial_input_id OR (i.card_control_supplement AND i.source_kind='system' AND i.focus_task_id=k.id) OR EXISTS(SELECT FROM manager_human_requests q WHERE q.id=i.human_request_id
    AND q.resume_input_id=i.id AND q.session_id=s.id AND q.card_task_id=k.id
    AND q.state IN ('approved','revised') AND manager_task_card_confirmation_current(q,s)
    AND manager_human_recipient_name(q.workspace_id,q.agent_id,q.recipient,false) IS NOT NULL))
 ) END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=input_id;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'task-card control input history requires migration 137'; END $$;
-- +goose StatementEnd
