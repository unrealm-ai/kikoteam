-- +goose Up
CREATE TABLE manager_web_reply_artifacts (
 chat_turn_id uuid NOT NULL REFERENCES manager_turns(id) ON DELETE CASCADE,
 artifact_id uuid NOT NULL REFERENCES manager_task_artifacts(id) ON DELETE CASCADE,
 position bigint GENERATED ALWAYS AS IDENTITY,
 PRIMARY KEY(chat_turn_id,artifact_id)
);
CREATE INDEX manager_web_reply_artifacts_file ON manager_web_reply_artifacts(artifact_id,chat_turn_id);

-- Preserve files that were already rendered in private Web history. Automatic
-- video completions still render on their original completion message instead.
INSERT INTO manager_web_reply_artifacts(chat_turn_id,artifact_id)
SELECT t.id,f.id FROM manager_task_artifacts f JOIN manager_turns t ON t.id=f.turn_id
JOIN manager_sessions s ON s.id=t.session_id JOIN manager_conversations c ON c.id=s.conversation_id
WHERE s.mode='chat' AND c.web_user_id IS NOT NULL AND c.web_group_id IS NULL AND c.channel_binding_id IS NULL
AND t.status IN ('completed','failed','canceled','interrupted')
AND NOT EXISTS(SELECT FROM manager_task_card_artifacts ca WHERE ca.artifact_id=f.id)
AND NOT EXISTS(SELECT FROM platform_video_generations g WHERE g.session_id=s.id AND f.path='outputs/videos/'||g.id::text||'.mp4')
ORDER BY f.created_at,f.id;

-- +goose Down
DROP TABLE manager_web_reply_artifacts;
