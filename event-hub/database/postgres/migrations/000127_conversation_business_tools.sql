-- +goose Up
-- Ordinary user input is the only chat authority for business operations.
-- Calls still verify the live assignment, actor, tool and source-specific grants.
-- +goose StatementBegin
CREATE FUNCTION manager_ordinary_chat_input(input_id uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT EXISTS (SELECT FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id
 WHERE i.id=$1 AND s.mode='chat' AND i.source_kind='user' AND i.trigger_agent_loop
 AND manager_input_actor_allowed(i.id)
 AND NOT EXISTS (SELECT FROM manager_human_chat_inputs h WHERE h.input_id=i.id));
$$;
-- +goose StatementEnd

ALTER TABLE platform_image_generations ALTER COLUMN task_id DROP NOT NULL;
ALTER TABLE platform_video_generations ALTER COLUMN task_id DROP NOT NULL;
CREATE UNIQUE INDEX platform_image_chat_request ON platform_image_generations(input_id,request_key) WHERE task_id IS NULL;
CREATE UNIQUE INDEX platform_video_chat_request ON platform_video_generations(input_id,request_key) WHERE task_id IS NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_sharing_target_matches(input uuid, ref jsonb) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
 SELECT EXISTS(SELECT 1 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_conversations c ON c.id=s.conversation_id
 LEFT JOIN manager_channel_principals p ON p.id=i.channel_principal_id
 WHERE i.id=input AND i.source_kind='user' AND (s.mode='task' OR manager_ordinary_chat_input(i.id)) AND s.trigger_id IS NULL
 AND manager_sharing_ref_current(ref,s.workspace_id,s.agent_id)
 AND CASE WHEN ref->>'provider'='web' THEN c.channel_binding_id IS NULL AND CASE WHEN ref->>'kind'='group' THEN c.web_group_id::text=ref->>'external_id'
 AND c.web_group_epoch::text=ref->>'group_epoch' AND c.web_group_agent_epoch::text=ref->>'agent_epoch'
 ELSE c.web_group_id IS NULL AND c.created_by::text=ref->>'external_id' AND i.submitted_by::text=ref->>'external_id' END
 ELSE c.channel_binding_id::text=ref->>'binding_id' AND c.channel_identity_epoch::text=ref->>'identity_epoch' AND c.channel_tenant_id=ref->>'tenant_id'
 AND CASE WHEN ref->>'kind'='group' THEN c.channel_chat_type='group' AND c.external_chat_id=ref->>'external_id'
 ELSE c.channel_chat_type='direct' AND c.channel_created_by=p.id AND p.external_user_id=ref->>'external_id' END END);
$$;
-- +goose StatementEnd

-- +goose Down
-- Restoring NOT NULL fails atomically if chat-owned billing records exist.
ALTER TABLE platform_image_generations ALTER COLUMN task_id SET NOT NULL;
ALTER TABLE platform_video_generations ALTER COLUMN task_id SET NOT NULL;
DROP INDEX platform_image_chat_request;
DROP INDEX platform_video_chat_request;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_sharing_target_matches(input uuid, ref jsonb) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
 SELECT EXISTS(SELECT 1 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id JOIN manager_conversations c ON c.id=s.conversation_id
 LEFT JOIN manager_channel_principals p ON p.id=i.channel_principal_id
 WHERE i.id=input AND i.source_kind='user' AND s.mode='task' AND s.trigger_id IS NULL
 AND manager_sharing_ref_current(ref,s.workspace_id,s.agent_id)
 AND CASE WHEN ref->>'provider'='web' THEN c.channel_binding_id IS NULL AND CASE WHEN ref->>'kind'='group' THEN c.web_group_id::text=ref->>'external_id'
 AND c.web_group_epoch::text=ref->>'group_epoch' AND c.web_group_agent_epoch::text=ref->>'agent_epoch'
 ELSE c.web_group_id IS NULL AND c.created_by::text=ref->>'external_id' AND i.submitted_by::text=ref->>'external_id' END
 ELSE c.channel_binding_id::text=ref->>'binding_id' AND c.channel_identity_epoch::text=ref->>'identity_epoch' AND c.channel_tenant_id=ref->>'tenant_id'
 AND CASE WHEN ref->>'kind'='group' THEN c.channel_chat_type='group' AND c.external_chat_id=ref->>'external_id'
 ELSE c.channel_chat_type='direct' AND c.channel_created_by=p.id AND p.external_user_id=ref->>'external_id' END END);
$$;
-- +goose StatementEnd
DROP FUNCTION manager_ordinary_chat_input(uuid);
