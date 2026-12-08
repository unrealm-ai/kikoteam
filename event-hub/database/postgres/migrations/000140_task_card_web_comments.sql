-- +goose Up
CREATE TABLE manager_task_card_comments (
 id uuid PRIMARY KEY,
 task_id uuid NOT NULL REFERENCES manager_tasks(id) ON DELETE CASCADE,
 actor_id uuid NOT NULL REFERENCES platform_accounts(id),
 request_key text NOT NULL,
 body text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 16000),
 queued_input_id uuid UNIQUE REFERENCES manager_inputs(id) ON DELETE SET NULL,
 held_for_confirmation boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(task_id, actor_id, request_key)
);
CREATE INDEX manager_task_card_comments_order ON manager_task_card_comments(task_id,created_at DESC,id DESC);

-- +goose StatementBegin
CREATE FUNCTION manager_web_task_card_can_comment(card uuid, actor uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS (SELECT FROM manager_tasks k
 JOIN platform_members m ON m.workspace_id=k.workspace_id AND m.user_id=actor AND m.status='active'
 JOIN platform_accounts a ON a.id=m.user_id AND a.mcp_workspace_id IS NULL
 WHERE k.id=card AND k.card_title IS NOT NULL AND k.planning_state='started'
 AND (platform_can_manage_agent(k.workspace_id,k.agent_id,actor)
 OR EXISTS(SELECT FROM manager_inputs i WHERE i.id=k.source_chat_input_id AND i.session_id=k.source_chat_session_id
 AND i.workspace_id=k.workspace_id AND i.source_kind='user' AND i.channel_principal_id IS NULL AND i.submitted_by=actor)));
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION manager_input_actor_before_web_card_comment(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN NOT EXISTS(SELECT FROM manager_task_card_comments cc WHERE cc.queued_input_id=input_id)
 THEN manager_input_actor_before_web_card_comment(input_id)
 ELSE EXISTS(
  SELECT FROM manager_task_card_comments cc JOIN manager_inputs i ON i.id=cc.queued_input_id
  JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=cc.task_id
  JOIN manager_task_card_inputs f ON f.input_id=i.id AND f.task_id=k.id AND f.edition=k.card_edition
  JOIN manager_task_card_editions ed ON ed.task_id=k.id AND ed.edition=f.edition
  JOIN platform_agents a ON a.id=s.agent_id AND a.enabled AND i.admission_epoch=a.admission_epoch
  JOIN manager_inputs authority ON authority.id=CASE WHEN s.mode='chat' THEN k.source_chat_input_id ELSE s.initial_input_id END
  WHERE i.id=input_id AND i.workspace_id=k.workspace_id AND s.workspace_id=k.workspace_id AND s.lifecycle='active'
   AND i.card_control_supplement AND i.focus_task_id=k.id
   AND (i.status<>'queued' OR ed.state IN ('working','awaiting_files','review'))
   AND manager_web_task_card_can_comment(k.id,cc.actor_id)
   AND ((s.mode='chat' AND k.source_chat_session_id=s.id AND authority.session_id=s.id AND NOT EXISTS(
      SELECT FROM manager_sessions dst WHERE dst.task_id=k.id AND dst.card_released_at IS NULL))
    OR (s.mode='task' AND s.task_id=k.id AND s.card_released_at IS NULL AND authority.session_id=s.id))
   AND (i.status<>'queued' OR NOT EXISTS(SELECT FROM manager_task_card_handoffs h WHERE h.task_id=k.id AND h.state IN ('preparing','safe')))
   AND (i.status<>'queued' OR NOT EXISTS(SELECT FROM manager_human_requests r WHERE r.card_task_id=k.id AND r.card_gate_released_at IS NULL
      AND (r.state IN ('preparing','pending','blocked','revised') OR (r.state='approved' AND EXISTS(
        SELECT FROM manager_inputs p WHERE p.id=r.resume_input_id AND p.status IN ('queued','started'))))))
   AND manager_input_actor_before_web_card_comment(authority.id))
 END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_admission_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN s.card_released_at IS NOT NULL THEN false
 WHEN i.card_handoff_id IS NOT NULL OR EXISTS(SELECT FROM manager_task_card_comments cm WHERE cm.queued_input_id=i.id)
 THEN manager_input_actor_allowed(i.id)
 ELSE manager_input_admission_before_card_handoff(i.id) END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=input_id;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'task-card comments require migration 140'; END $$;
-- +goose StatementEnd
