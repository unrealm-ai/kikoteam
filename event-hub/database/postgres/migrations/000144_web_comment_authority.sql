-- +goose Up
-- Bind the requested input explicitly. The joined card binding also has an
-- input_id column; an unqualified reference could authorize a different comment.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN NOT EXISTS(SELECT FROM manager_task_card_comments cc WHERE cc.queued_input_id=$1)
 THEN manager_input_actor_before_web_card_comment($1)
 ELSE EXISTS(
  SELECT FROM manager_task_card_comments cc JOIN manager_inputs i ON i.id=cc.queued_input_id
  JOIN manager_sessions s ON s.id=i.session_id JOIN manager_tasks k ON k.id=cc.task_id
  JOIN manager_task_card_inputs f ON f.input_id=i.id AND f.task_id=k.id AND f.edition=k.card_edition
  JOIN manager_task_card_editions ed ON ed.task_id=k.id AND ed.edition=f.edition
  JOIN platform_agents a ON a.id=s.agent_id AND a.enabled AND i.admission_epoch=a.admission_epoch
  JOIN manager_inputs authority ON authority.id=CASE WHEN s.mode='chat' THEN k.source_chat_input_id ELSE s.initial_input_id END
  WHERE i.id=$1 AND i.workspace_id=k.workspace_id AND s.workspace_id=k.workspace_id AND s.lifecycle='active'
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

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'web comment authorization fixes require migration 144'; END $$;
-- +goose StatementEnd
