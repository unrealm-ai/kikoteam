-- +goose Up
ALTER TABLE manager_tasks ADD COLUMN card_title text,
    ADD COLUMN card_goal text,
    ADD COLUMN card_key text,
    ADD COLUMN card_request_digest text,
    ADD COLUMN related_task_id uuid REFERENCES manager_tasks(id),
    ADD COLUMN card_edition integer NOT NULL DEFAULT 1 CHECK (card_edition > 0),
    ADD COLUMN card_version bigint NOT NULL DEFAULT 1 CHECK (card_version > 0);
CREATE UNIQUE INDEX manager_task_card_request ON manager_tasks(source_chat_input_id, card_key) WHERE card_key IS NOT NULL;

CREATE TABLE manager_task_card_editions (
    task_id uuid NOT NULL REFERENCES manager_tasks(id),
    edition integer NOT NULL CHECK (edition > 0),
    requirements text NOT NULL,
    required_files text[] NOT NULL DEFAULT '{}',
    needs_acceptance boolean NOT NULL DEFAULT false,
    state text NOT NULL DEFAULT 'working' CHECK (state IN ('working','awaiting_files','review','delivered','stopped')),
    result text NOT NULL DEFAULT '',
    progress jsonb,
    PRIMARY KEY (task_id, edition)
);
CREATE TABLE manager_task_card_inputs (
    input_id uuid NOT NULL REFERENCES manager_inputs(id),
    task_id uuid NOT NULL,
    edition integer NOT NULL,
    PRIMARY KEY (input_id, task_id),
    FOREIGN KEY (task_id, edition) REFERENCES manager_task_card_editions(task_id, edition)
);
CREATE INDEX manager_card_edition_inputs ON manager_task_card_inputs(task_id,edition,input_id);
CREATE TABLE manager_task_card_artifacts (
    artifact_id uuid NOT NULL REFERENCES manager_task_artifacts(id),
    task_id uuid NOT NULL,
    edition integer NOT NULL,
    PRIMARY KEY (task_id, edition, artifact_id),
    FOREIGN KEY (task_id, edition) REFERENCES manager_task_card_editions(task_id, edition)
);
CREATE INDEX manager_card_artifact_id ON manager_task_card_artifacts(artifact_id);
ALTER TABLE platform_video_generations ADD COLUMN card_task_id uuid, ADD COLUMN card_edition integer,
    ADD FOREIGN KEY (card_task_id,card_edition) REFERENCES manager_task_card_editions(task_id,edition) MATCH FULL;
CREATE INDEX manager_video_card_edition ON platform_video_generations(card_task_id,card_edition) WHERE card_task_id IS NOT NULL;
ALTER TABLE manager_inputs ADD COLUMN focus_task_id uuid REFERENCES manager_tasks(id),
    ADD COLUMN focus_artifact_id uuid REFERENCES manager_task_artifacts(id);

-- A generation submitted in chat may finish after its task moved to a dedicated
-- session. Verify both original and receiving inputs again on every admission.
ALTER FUNCTION manager_input_actor_allowed(uuid) RENAME TO manager_input_actor_before_task_cards;
-- +goose StatementBegin
CREATE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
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
    AND original.session_id=src.id AND first_input.session_id=dst.id AND c.web_user_id=i.submitted_by
    AND original.submitted_by=i.submitted_by AND first_input.submitted_by=i.submitted_by
    AND first_input.admission_epoch=i.admission_epoch AND original.admission_epoch=i.admission_epoch
    AND manager_input_actor_before_task_cards(original.id) AND manager_input_actor_before_task_cards(first_input.id)
 ) ELSE manager_input_actor_before_task_cards(i.id) END
 FROM manager_inputs i LEFT JOIN platform_video_generations g ON g.id=i.video_generation_id WHERE i.id=$1;
$$;
-- +goose StatementEnd

-- +goose Down
-- A tracked task has no legacy representation until handoff. Preserve cards on rollback.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT FROM manager_tasks WHERE card_title IS NOT NULL) THEN
        RAISE EXCEPTION 'task cards exist; retain migration 128 when rolling back application binaries';
    END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION manager_input_actor_allowed(uuid);
ALTER FUNCTION manager_input_actor_before_task_cards(uuid) RENAME TO manager_input_actor_allowed;
ALTER TABLE manager_inputs DROP COLUMN focus_artifact_id, DROP COLUMN focus_task_id;
ALTER TABLE platform_video_generations DROP COLUMN card_edition, DROP COLUMN card_task_id;
DROP TABLE manager_task_card_artifacts, manager_task_card_inputs, manager_task_card_editions;
ALTER TABLE manager_tasks DROP COLUMN card_request_digest, DROP COLUMN related_task_id, DROP COLUMN card_title, DROP COLUMN card_goal, DROP COLUMN card_key, DROP COLUMN card_edition, DROP COLUMN card_version;
