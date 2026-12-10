-- +goose Up
-- Capability snapshots are already persisted in task configuration. Record the
-- employee's hard execution generation for new accepted tasks separately from
-- mutable ordinary usage preferences. Historic rows remain on legacy checks.
ALTER TABLE manager_sessions ADD COLUMN task_execution_epoch bigint;
-- +goose StatementBegin
CREATE FUNCTION manager_set_task_execution_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.mode='task' AND jsonb_typeof(NEW.configuration->'capabilities')='object' THEN
  SELECT a.chat_lifecycle_epoch INTO NEW.task_execution_epoch FROM platform_agents a
   WHERE a.id=NEW.agent_id AND a.workspace_id=NEW.workspace_id;
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER manager_sessions_task_execution_epoch BEFORE INSERT ON manager_sessions
 FOR EACH ROW EXECUTE FUNCTION manager_set_task_execution_epoch();

-- +goose StatementBegin
CREATE FUNCTION manager_execution_epoch_matches(input_id uuid, legacy_epoch bigint) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
DECLARE matched boolean;
BEGIN
 SELECT CASE
   WHEN i.chat_lifecycle_epoch IS NOT NULL THEN i.chat_lifecycle_epoch=a.chat_lifecycle_epoch
   WHEN s.task_execution_epoch IS NOT NULL THEN s.task_execution_epoch=a.chat_lifecycle_epoch
   WHEN i.source_kind='task_report' THEN COALESCE(manager_admitted_task_report_live(i.id),i.admission_epoch=$2)
   WHEN i.process_completion_id IS NOT NULL THEN COALESCE((
    SELECT manager_execution_epoch_matches(origin.id,$2) FROM manager_process_completions p
    JOIN manager_turns turn ON turn.id=p.origin_turn_id AND turn.session_id=s.id
    JOIN manager_inputs origin ON origin.id=turn.input_id AND origin.session_id=s.id AND origin.seq<i.seq
    WHERE p.session_id=s.id AND p.process_id=i.process_completion_id AND p.workspace_id=i.workspace_id
   ),false)
   WHEN i.video_generation_id IS NOT NULL THEN COALESCE((
    SELECT manager_execution_epoch_matches(origin.id,$2) FROM platform_video_generations receipt
    JOIN manager_inputs origin ON origin.id=receipt.input_id AND origin.session_id=s.id AND origin.seq<i.seq
    WHERE receipt.id=i.video_generation_id AND receipt.session_id=s.id AND receipt.workspace_id=i.workspace_id
   ),i.admission_epoch=$2)
   WHEN i.human_request_id IS NOT NULL THEN COALESCE((
    SELECT manager_execution_epoch_matches(origin.id,$2) FROM manager_human_requests h
    JOIN manager_inputs origin ON origin.id=h.authority_input_id AND origin.session_id=s.id AND origin.seq<i.seq
    WHERE h.id=i.human_request_id AND h.resume_input_id=i.id AND h.session_id=s.id
     AND h.workspace_id=i.workspace_id AND h.state IN ('approved','revised')
   ),false)
   ELSE i.admission_epoch=$2 END INTO matched
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN platform_agents a ON a.id=s.agent_id
 WHERE i.id=$1 AND a.enabled;
 RETURN matched;
END;
$$;
-- +goose StatementEnd

-- Match the already-authorized origin within the same employee and
-- conversation. This only replaces the ordinary actor-policy branch, never
-- the separate confirmation, assignment, receipt, ownership or card gates.
-- +goose StatementBegin
CREATE FUNCTION manager_ordinary_task_from_admitted_chat(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN dst.task_execution_epoch IS NULL OR dst.mode<>'task' OR dst.card_handoff_execution
  OR src.chat_admission_snapshot IS NULL OR dst.trigger_id IS NOT NULL THEN NULL ELSE
  COALESCE(manager_admitted_chat_input_live(src.id),false)
  AND manager_execution_epoch_matches(i.id,a.admission_epoch)
  AND dst.lifecycle='active' AND dst.card_released_at IS NULL
  AND i.status NOT IN ('rejected','canceled') AND i.seq>dst.stop_input_seq
  AND i.submitted_by IS NOT DISTINCT FROM src.submitted_by
  AND i.channel_principal_id IS NOT DISTINCT FROM src.channel_principal_id
  AND i.channel_generation IS NOT DISTINCT FROM src.channel_generation
  AND i.web_group_member_epoch IS NOT DISTINCT FROM src.web_group_member_epoch
 END
 FROM manager_inputs i JOIN manager_sessions dst ON dst.id=i.session_id AND dst.workspace_id=i.workspace_id
 JOIN platform_agents a ON a.id=dst.agent_id JOIN manager_tasks k ON k.id=dst.task_id AND k.workspace_id=dst.workspace_id
 JOIN manager_sessions chat ON chat.id=k.source_chat_session_id AND chat.mode='chat'
  AND chat.workspace_id=dst.workspace_id AND chat.conversation_id=dst.conversation_id AND chat.agent_id=dst.agent_id
 JOIN manager_inputs src ON src.id=k.source_chat_input_id AND src.session_id=chat.id
 WHERE i.id=$1;
$$;
-- +goose StatementEnd

ALTER FUNCTION manager_input_actor_before_task_spaces(uuid) RENAME TO manager_input_actor_before_task_admission;
-- +goose StatementBegin
CREATE FUNCTION manager_input_actor_before_task_spaces(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT COALESCE(manager_ordinary_task_from_admitted_chat($1),manager_input_actor_before_task_admission($1));
$$;
-- +goose StatementEnd
-- Existing SQL functions are string-body functions; recreate the immediate
-- caller explicitly so its resolution stays true after the rename.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_before_triggers(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN s.task_space_id IS NULL THEN manager_input_actor_before_task_spaces(i.id)
 ELSE i.channel_principal_id IS NULL AND manager_task_space_actor_allowed(s.task_space_id,i.submitted_by::text,s.agent_id)
 AND s.task_space_agent_epoch=g.admission_epoch END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 LEFT JOIN manager_task_space_agents g ON g.task_space_id=s.task_space_id AND g.agent_id=s.agent_id WHERE i.id=input_id;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_runtime_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
BEGIN
 RETURN COALESCE(manager_admitted_chat_input_live($1),manager_admitted_task_report_live($1),manager_input_actor_allowed($1),false);
END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_runtime_input_admission_allowed(input_id uuid) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
BEGIN
 RETURN COALESCE(manager_admitted_chat_input_live($1),manager_admitted_task_report_live($1),manager_input_admission_allowed($1),false);
END;
$$;
-- +goose StatementEnd

-- Bash receipt wake follows the exact original execution grant. This keeps
-- all Stop, parent, file, card and version predicates unchanged.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN i.process_completion_id IS NULL THEN manager_input_actor_before_process_completion(i.id) ELSE EXISTS(
 SELECT FROM manager_process_completions p JOIN manager_turns t ON t.id=p.origin_turn_id
 JOIN manager_inputs src ON src.id=t.input_id
 JOIN manager_sessions s ON s.id=p.session_id JOIN platform_agents a ON a.id=s.agent_id
 WHERE p.process_id=i.process_completion_id AND p.session_id=i.session_id AND p.workspace_id=i.workspace_id
 AND src.seq<i.seq AND src.seq>s.stop_input_seq AND src.admission_epoch=i.admission_epoch
 AND s.lifecycle='active' AND s.card_released_at IS NULL AND s.stop_revision=s.applied_stop_revision
 AND manager_execution_epoch_matches(src.id,a.admission_epoch)
 AND src.submitted_by IS NOT DISTINCT FROM i.submitted_by AND src.channel_principal_id IS NOT DISTINCT FROM i.channel_principal_id
 AND src.channel_generation IS NOT DISTINCT FROM i.channel_generation AND src.trigger_event_id IS NOT DISTINCT FROM i.trigger_event_id
 AND src.web_group_member_epoch IS NOT DISTINCT FROM i.web_group_member_epoch
 AND src.delegated_from_input_id IS NOT DISTINCT FROM i.delegated_from_input_id
 AND src.card_handoff_id IS NOT DISTINCT FROM i.card_handoff_id
 AND NOT EXISTS(SELECT FROM manager_human_requests h WHERE h.id=src.human_request_id AND h.state='revised')
 AND manager_runtime_input_actor_allowed(src.id)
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
CREATE OR REPLACE FUNCTION manager_human_resume_allowed(input_id uuid) RETURNS boolean
    LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM manager_inputs i JOIN manager_human_requests r ON r.id=i.human_request_id
 JOIN manager_inputs root ON root.id=r.authority_input_id AND root.session_id=i.session_id AND root.workspace_id=i.workspace_id
 WHERE i.id=$1 AND (r.state='approved' OR (r.state='revised' AND r.answer->>'decision'='revise')) AND r.resume_input_id=i.id AND r.session_id=i.session_id
 AND i.admission_epoch=root.admission_epoch AND i.submitted_by IS NOT DISTINCT FROM root.submitted_by
 AND i.channel_principal_id IS NOT DISTINCT FROM root.channel_principal_id
 AND i.channel_generation IS NOT DISTINCT FROM root.channel_generation
 AND i.trigger_event_id IS NOT DISTINCT FROM root.trigger_event_id
 AND (manager_human_recipient_name(r.workspace_id,r.agent_id,r.recipient,false) IS NOT NULL)
 AND COALESCE(manager_admitted_chat_input_live(root.id),manager_ordinary_task_from_admitted_chat(root.id),manager_input_actor_before_human_resume(root.id)));
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_before_task_cards(input_id uuid) RETURNS boolean
    LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN i.video_generation_id IS NULL THEN manager_input_actor_before_video(i.id) ELSE EXISTS(
   SELECT FROM platform_video_generations g JOIN manager_inputs src ON src.id=g.input_id
   JOIN manager_sessions s ON s.id=g.session_id JOIN platform_agents a ON a.id=s.agent_id
   WHERE g.id=i.video_generation_id AND g.status IN ('ready','failed') AND g.session_id=i.session_id AND g.workspace_id=i.workspace_id
   AND src.session_id=i.session_id AND src.seq<i.seq AND src.admission_epoch=i.admission_epoch AND manager_execution_epoch_matches(src.id,a.admission_epoch)
   AND s.lifecycle='active' AND s.stop_revision=g.stop_revision AND s.applied_stop_revision=g.stop_revision
   AND src.submitted_by IS NOT DISTINCT FROM i.submitted_by AND src.channel_principal_id IS NOT DISTINCT FROM i.channel_principal_id
   AND src.channel_generation IS NOT DISTINCT FROM i.channel_generation AND src.trigger_event_id IS NOT DISTINCT FROM i.trigger_event_id
   AND src.web_group_member_epoch IS NOT DISTINCT FROM i.web_group_member_epoch
   AND NOT EXISTS(SELECT FROM manager_human_requests h WHERE h.id=src.human_request_id AND h.state='revised')
   AND manager_runtime_input_actor_allowed(src.id)) END FROM manager_inputs i WHERE i.id=input_id;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_before_card_handoff(input_id uuid) RETURNS boolean
    LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN g.card_task_id IS NOT NULL AND g.session_id<>i.session_id THEN EXISTS (
  SELECT FROM manager_tasks k JOIN manager_sessions dst ON dst.task_id=k.id
  JOIN manager_sessions src ON src.id=k.source_chat_session_id JOIN manager_inputs original ON original.id=g.input_id
  JOIN manager_inputs first_input ON first_input.id=dst.initial_input_id JOIN manager_conversations c ON c.id=k.conversation_id
  JOIN manager_task_card_inputs b ON b.input_id=i.id AND b.task_id=k.id
  JOIN manager_task_card_editions ed ON (ed.task_id,ed.edition)=(b.task_id,b.edition)
  WHERE k.id=g.card_task_id AND k.card_edition=g.card_edition AND b.edition=g.card_edition AND ed.state<>'stopped'
    AND src.id=g.session_id AND dst.id=i.session_id AND i.workspace_id=g.workspace_id AND dst.workspace_id=g.workspace_id
    AND src.mode='chat' AND src.conversation_id=dst.conversation_id AND src.agent_id=dst.agent_id
    AND src.lifecycle='active' AND dst.lifecycle='active' AND c.lifecycle='active'
    AND src.stop_revision=g.stop_revision AND src.applied_stop_revision=g.stop_revision
    AND dst.stop_revision=0 AND dst.applied_stop_revision=0 AND g.status IN ('ready','failed')
    AND original.session_id=src.id AND first_input.session_id=dst.id AND manager_web_chat_allowed(c,i.submitted_by)
    AND original.submitted_by=i.submitted_by AND first_input.submitted_by=i.submitted_by
    AND first_input.admission_epoch=i.admission_epoch AND (original.chat_admission_snapshot IS NOT NULL OR original.admission_epoch=i.admission_epoch)
    AND manager_runtime_input_actor_allowed(original.id) AND manager_runtime_input_actor_allowed(first_input.id)
 ) ELSE manager_input_actor_before_task_cards(i.id) END
 FROM manager_inputs i LEFT JOIN platform_video_generations g ON g.id=i.video_generation_id WHERE i.id=$1;
$$;
-- +goose StatementEnd

-- These verified internal continuations can reuse the original plain
-- chat resource grant, not the approver's or a newer message's scope.
-- +goose StatementBegin
CREATE FUNCTION manager_admitted_chat_source(input_id uuid) RETURNS uuid LANGUAGE plpgsql STABLE AS $$
DECLARE root uuid;
BEGIN
 WITH RECURSIVE chain AS (
  SELECT i.id,i.session_id,i.workspace_id,i.seq,i.submitted_by,i.channel_principal_id,i.channel_generation,
   i.chat_admission_snapshot IS NOT NULL AS admitted,i.human_request_id,i.process_completion_id,i.video_generation_id,0 AS depth
  FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id WHERE i.id=$1 AND s.mode='chat'
  UNION ALL
  SELECT src.id,src.session_id,src.workspace_id,src.seq,src.submitted_by,src.channel_principal_id,src.channel_generation,
   src.chat_admission_snapshot IS NOT NULL,src.human_request_id,src.process_completion_id,src.video_generation_id,chain.depth+1
  FROM chain JOIN LATERAL (
   SELECT h.authority_input_id AS id FROM manager_human_requests h WHERE h.id=chain.human_request_id
    AND h.resume_input_id=chain.id AND h.session_id=chain.session_id AND h.workspace_id=chain.workspace_id AND h.state IN ('approved','revised')
   UNION ALL
   SELECT turn.input_id FROM manager_process_completions p JOIN manager_turns turn ON turn.id=p.origin_turn_id AND turn.session_id=p.session_id
    WHERE p.process_id=chain.process_completion_id AND p.session_id=chain.session_id AND p.workspace_id=chain.workspace_id
   UNION ALL
   SELECT v.input_id FROM platform_video_generations v WHERE v.id=chain.video_generation_id
    AND v.session_id=chain.session_id AND v.workspace_id=chain.workspace_id AND v.status IN ('ready','failed')
  ) origin ON NOT chain.admitted AND chain.depth<16
  JOIN manager_inputs src ON src.id=origin.id AND src.session_id=chain.session_id AND src.workspace_id=chain.workspace_id
   AND src.seq<chain.seq AND src.submitted_by IS NOT DISTINCT FROM chain.submitted_by
   AND src.channel_principal_id IS NOT DISTINCT FROM chain.channel_principal_id
   AND src.channel_generation IS NOT DISTINCT FROM chain.channel_generation
 )
 SELECT id INTO root FROM chain WHERE admitted ORDER BY depth LIMIT 1;
 RETURN root;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM manager_sessions WHERE task_execution_epoch IS NOT NULL) THEN
  RAISE EXCEPTION 'keep accepted task execution scope; use a forward migration';
 END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_runtime_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
BEGIN
 RETURN COALESCE(manager_admitted_chat_input_live($1),manager_input_actor_allowed($1),false);
END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_runtime_input_admission_allowed(input_id uuid) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
BEGIN
 RETURN COALESCE(manager_admitted_chat_input_live($1),manager_input_admission_allowed($1),false);
END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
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
CREATE OR REPLACE FUNCTION manager_human_resume_allowed(input_id uuid) RETURNS boolean
    LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM manager_inputs i JOIN manager_human_requests r ON r.id=i.human_request_id
 JOIN manager_inputs root ON root.id=r.authority_input_id AND root.session_id=i.session_id AND root.workspace_id=i.workspace_id
 WHERE i.id=$1 AND (r.state='approved' OR (r.state='revised' AND r.answer->>'decision'='revise')) AND r.resume_input_id=i.id AND r.session_id=i.session_id
 AND i.admission_epoch=root.admission_epoch AND i.submitted_by IS NOT DISTINCT FROM root.submitted_by
 AND i.channel_principal_id IS NOT DISTINCT FROM root.channel_principal_id
 AND i.channel_generation IS NOT DISTINCT FROM root.channel_generation
 AND i.trigger_event_id IS NOT DISTINCT FROM root.trigger_event_id
 AND (manager_human_recipient_name(r.workspace_id,r.agent_id,r.recipient,false) IS NOT NULL)
 AND manager_input_actor_before_human_resume(root.id));
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_before_task_cards(input_id uuid) RETURNS boolean
    LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN i.video_generation_id IS NULL THEN manager_input_actor_before_video(i.id) ELSE EXISTS(
   SELECT FROM platform_video_generations g JOIN manager_inputs src ON src.id=g.input_id
   JOIN manager_sessions s ON s.id=g.session_id JOIN platform_agents a ON a.id=s.agent_id
   WHERE g.id=i.video_generation_id AND g.status IN ('ready','failed') AND g.session_id=i.session_id AND g.workspace_id=i.workspace_id
   AND src.session_id=i.session_id AND src.seq<i.seq AND src.admission_epoch=i.admission_epoch AND a.admission_epoch=i.admission_epoch AND a.enabled
   AND s.lifecycle='active' AND s.stop_revision=g.stop_revision AND s.applied_stop_revision=g.stop_revision
   AND src.submitted_by IS NOT DISTINCT FROM i.submitted_by AND src.channel_principal_id IS NOT DISTINCT FROM i.channel_principal_id
   AND src.channel_generation IS NOT DISTINCT FROM i.channel_generation AND src.trigger_event_id IS NOT DISTINCT FROM i.trigger_event_id
   AND src.web_group_member_epoch IS NOT DISTINCT FROM i.web_group_member_epoch
   AND NOT EXISTS(SELECT FROM manager_human_requests h WHERE h.id=src.human_request_id AND h.state='revised')
   AND manager_input_actor_allowed(src.id)) END FROM manager_inputs i WHERE i.id=input_id;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_before_card_handoff(input_id uuid) RETURNS boolean
    LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN g.card_task_id IS NOT NULL AND g.session_id<>i.session_id THEN EXISTS (
  SELECT FROM manager_tasks k JOIN manager_sessions dst ON dst.task_id=k.id
  JOIN manager_sessions src ON src.id=k.source_chat_session_id JOIN manager_inputs original ON original.id=g.input_id
  JOIN manager_inputs first_input ON first_input.id=dst.initial_input_id JOIN manager_conversations c ON c.id=k.conversation_id
  JOIN manager_task_card_inputs b ON b.input_id=i.id AND b.task_id=k.id
  JOIN manager_task_card_editions ed ON (ed.task_id,ed.edition)=(b.task_id,b.edition)
  WHERE k.id=g.card_task_id AND k.card_edition=g.card_edition AND b.edition=g.card_edition AND ed.state<>'stopped'
    AND src.id=g.session_id AND dst.id=i.session_id AND i.workspace_id=g.workspace_id AND dst.workspace_id=g.workspace_id
    AND src.mode='chat' AND src.conversation_id=dst.conversation_id AND src.agent_id=dst.agent_id
    AND src.lifecycle='active' AND dst.lifecycle='active' AND c.lifecycle='active'
    AND src.stop_revision=g.stop_revision AND src.applied_stop_revision=g.stop_revision
    AND dst.stop_revision=0 AND dst.applied_stop_revision=0 AND g.status IN ('ready','failed')
    AND original.session_id=src.id AND first_input.session_id=dst.id AND manager_web_chat_allowed(c,i.submitted_by)
    AND original.submitted_by=i.submitted_by AND first_input.submitted_by=i.submitted_by
    AND first_input.admission_epoch=i.admission_epoch AND original.admission_epoch=i.admission_epoch
    AND manager_input_actor_before_task_cards(original.id) AND manager_input_actor_before_task_cards(first_input.id)
 ) ELSE manager_input_actor_before_task_cards(i.id) END
 FROM manager_inputs i LEFT JOIN platform_video_generations g ON g.id=i.video_generation_id WHERE i.id=$1;
$$;
-- +goose StatementEnd
DROP FUNCTION manager_admitted_chat_source(uuid);
DROP FUNCTION manager_input_actor_before_task_spaces(uuid);
ALTER FUNCTION manager_input_actor_before_task_admission(uuid) RENAME TO manager_input_actor_before_task_spaces;
DROP FUNCTION manager_ordinary_task_from_admitted_chat(uuid);
DROP FUNCTION manager_execution_epoch_matches(uuid,bigint);
DROP TRIGGER manager_sessions_task_execution_epoch ON manager_sessions;
DROP FUNCTION manager_set_task_execution_epoch();
ALTER TABLE manager_sessions DROP COLUMN task_execution_epoch;
