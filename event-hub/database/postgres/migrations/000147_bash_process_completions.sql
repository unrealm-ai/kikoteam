-- +goose Up
CREATE TABLE manager_process_completions (
 workspace_id uuid NOT NULL,
 session_id uuid NOT NULL,
 process_id uuid NOT NULL,
 origin_turn_id uuid NOT NULL,
 reply_origin_input_id uuid,
 PRIMARY KEY(session_id,process_id),
 FOREIGN KEY(workspace_id,session_id,origin_turn_id) REFERENCES manager_turns(workspace_id,session_id,id) ON DELETE CASCADE,
 FOREIGN KEY(workspace_id,session_id,reply_origin_input_id) REFERENCES manager_inputs(workspace_id,session_id,id)
);
ALTER TABLE manager_inputs ADD process_completion_id uuid,
 ADD FOREIGN KEY(session_id,process_completion_id) REFERENCES manager_process_completions(session_id,process_id),
 ADD CHECK(process_completion_id IS NULL OR (source_kind='system' AND delivery_mode='queue' AND trigger_agent_loop));
CREATE UNIQUE INDEX manager_process_completion_input ON manager_inputs(session_id,process_completion_id) WHERE process_completion_id IS NOT NULL;
ALTER FUNCTION manager_input_actor_allowed(uuid) RENAME TO manager_input_actor_before_process_completion;
ALTER FUNCTION manager_input_admission_allowed(uuid) RENAME TO manager_input_admission_before_process_completion;

-- +goose StatementBegin
CREATE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN i.process_completion_id IS NULL THEN manager_input_actor_before_process_completion(i.id) ELSE EXISTS(
 SELECT FROM manager_process_completions p JOIN manager_turns t ON t.id=p.origin_turn_id
 JOIN manager_inputs src ON src.id=t.input_id
 JOIN manager_sessions s ON s.id=p.session_id JOIN platform_agents a ON a.id=s.agent_id
 WHERE p.process_id=i.process_completion_id AND p.session_id=i.session_id AND p.workspace_id=i.workspace_id
 AND src.seq<i.seq AND src.seq>s.stop_input_seq AND src.admission_epoch=i.admission_epoch
 AND s.lifecycle='active' AND s.card_released_at IS NULL AND s.stop_revision=s.applied_stop_revision
 AND a.enabled AND a.admission_epoch=i.admission_epoch
 AND src.submitted_by IS NOT DISTINCT FROM i.submitted_by AND src.channel_principal_id IS NOT DISTINCT FROM i.channel_principal_id
 AND src.channel_generation IS NOT DISTINCT FROM i.channel_generation AND src.trigger_event_id IS NOT DISTINCT FROM i.trigger_event_id
 AND src.web_group_member_epoch IS NOT DISTINCT FROM i.web_group_member_epoch
 AND src.delegated_from_input_id IS NOT DISTINCT FROM i.delegated_from_input_id
 AND src.card_handoff_id IS NOT DISTINCT FROM i.card_handoff_id
 AND NOT EXISTS(SELECT FROM manager_human_requests h WHERE h.id=src.human_request_id AND h.state='revised')
 AND manager_input_actor_allowed(src.id)
 AND (i.focus_task_id IS NULL OR EXISTS(
  SELECT FROM manager_task_card_inputs b JOIN manager_tasks k ON k.id=b.task_id
  JOIN manager_task_card_editions e ON (e.task_id,e.edition)=(k.id,k.card_edition)
  WHERE b.input_id=i.id AND b.task_id=i.focus_task_id AND b.edition=k.card_edition
  AND (i.status<>'queued' OR e.state IN ('working','awaiting_files','review'))
  AND ((s.mode='task' AND s.task_id=k.id) OR (s.mode='chat' AND k.source_chat_session_id=s.id AND NOT EXISTS(
   SELECT FROM manager_sessions ex WHERE ex.task_id=k.id AND ex.card_released_at IS NULL)))))
 ) END FROM manager_inputs i WHERE i.id=$1;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION manager_input_admission_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN i.process_completion_id IS NULL THEN manager_input_admission_before_process_completion(i.id)
 ELSE manager_input_actor_allowed(i.id) END FROM manager_inputs i WHERE i.id=$1;
$$;
-- +goose StatementEnd

-- +goose Down
-- Preserve the origin of any queued or consumed system input on rollback.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM manager_process_completions) THEN
  RAISE EXCEPTION 'preserve Bash process completion authority; use a forward migration';
 END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION manager_input_admission_allowed(uuid);
DROP FUNCTION manager_input_actor_allowed(uuid);
ALTER FUNCTION manager_input_admission_before_process_completion(uuid) RENAME TO manager_input_admission_allowed;
ALTER FUNCTION manager_input_actor_before_process_completion(uuid) RENAME TO manager_input_actor_allowed;
ALTER TABLE manager_inputs DROP COLUMN process_completion_id;
DROP TABLE manager_process_completions;
