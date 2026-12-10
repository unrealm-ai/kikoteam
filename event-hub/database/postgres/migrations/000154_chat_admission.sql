-- +goose Up
-- Usage-policy versions fence legacy inputs; this separate fence changes only
-- on explicit employee stop/re-enable, and preserves already accepted chats.
ALTER TABLE platform_agents ADD COLUMN chat_lifecycle_epoch bigint NOT NULL DEFAULT 1;
-- +goose StatementBegin
CREATE FUNCTION platform_bump_chat_lifecycle_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.enabled IS DISTINCT FROM OLD.enabled THEN
  NEW.chat_lifecycle_epoch := OLD.chat_lifecycle_epoch+1;
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER platform_agents_chat_lifecycle_epoch BEFORE UPDATE OF enabled ON platform_agents
 FOR EACH ROW EXECUTE FUNCTION platform_bump_chat_lifecycle_epoch();

ALTER TABLE manager_inputs
 ADD COLUMN chat_admission_snapshot jsonb,
 ADD COLUMN chat_admission_key text,
 ADD COLUMN chat_lifecycle_epoch bigint,
 ADD CONSTRAINT manager_inputs_chat_admission_pair CHECK (
  (chat_admission_snapshot IS NULL AND chat_admission_key IS NULL AND chat_lifecycle_epoch IS NULL) OR
  (chat_admission_snapshot IS NOT NULL AND jsonb_typeof(chat_admission_snapshot)='object'
   AND chat_admission_key IS NOT NULL AND chat_admission_key ~ '^[a-f0-9]{64}$'
   AND chat_lifecycle_epoch IS NOT NULL AND chat_lifecycle_epoch>0
   AND source_kind='user' AND trigger_agent_loop AND human_request_id IS NULL
   AND confirmation_request_id IS NULL AND work_submission_id IS NULL
   AND focus_task_id IS NULL AND trigger_event_id IS NULL)
 );

-- The recorded admission replaces employee usage and capability defaults, not
-- explicit cancellation, removal of workspace/group membership, or loss of
-- the channel binding. NULL means this input has no new-style admission.
-- +goose StatementBegin
CREATE FUNCTION manager_admitted_chat_input_live(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT CASE WHEN i.chat_admission_snapshot IS NULL THEN NULL ELSE
  s.mode='chat' AND i.source_kind='user' AND i.status NOT IN ('rejected','canceled')
  AND NOT c.workspace_mcp AND s.lifecycle='active' AND c.lifecycle='active'
  AND a.enabled AND i.chat_lifecycle_epoch=a.chat_lifecycle_epoch
  AND CASE WHEN i.channel_principal_id IS NOT NULL THEN EXISTS(
   SELECT FROM manager_channel_principals p JOIN platform_channel_bindings b ON b.id=p.binding_id
   WHERE p.id=i.channel_principal_id AND p.workspace_id=i.workspace_id AND b.workspace_id=i.workspace_id
    AND b.id=c.channel_binding_id AND b.agent_id=s.agent_id AND b.provider=p.provider
    AND b.enabled AND b.connection_generation=i.channel_generation
    AND (b.provider='feishu' OR b.identity_verified_generation=b.connection_generation)
    AND p.identity_epoch=b.identity_epoch AND c.channel_identity_epoch=b.identity_epoch
    AND c.channel_tenant_id=p.external_tenant_id AND b.external_tenant_id<>'' AND b.external_tenant_id=p.external_tenant_id
    AND (c.channel_chat_type='direct' AND c.channel_created_by=p.id
      OR c.channel_chat_type='group'
       AND manager_channel_group_allowed(b.id,b.identity_epoch,p.external_tenant_id,c.external_chat_id,p.external_user_id)
       AND NOT EXISTS(
        SELECT FROM (
         SELECT g.watermark_ms FROM manager_channel_groups g WHERE g.binding_id=b.id AND g.identity_epoch=b.identity_epoch
          AND g.external_tenant_id=p.external_tenant_id AND g.external_chat_id=c.external_chat_id
         UNION ALL
         SELECT m.watermark_ms FROM manager_channel_group_members m WHERE m.binding_id=b.id AND m.identity_epoch=b.identity_epoch
          AND m.external_tenant_id=p.external_tenant_id AND m.external_chat_id=c.external_chat_id AND m.member_id=p.external_user_id
        ) current_fence
        WHERE current_fence.watermark_ms>COALESCE((
         SELECT min(n.trigger_created_at_ms) FROM manager_channel_inbox n WHERE n.input_id=i.id
          AND n.conversation_id=c.id AND n.principal_id=p.id
        ),(extract(epoch FROM i.created_at)*1000)::bigint)
       )))
  ELSE EXISTS(SELECT FROM platform_members m
     WHERE m.workspace_id=i.workspace_id AND m.user_id=i.submitted_by AND m.status='active')
   AND CASE WHEN c.web_group_id IS NOT NULL THEN EXISTS(
    SELECT FROM platform_web_groups g JOIN platform_web_group_agents ga ON ga.group_id=g.id
     JOIN platform_web_group_members gm ON gm.group_id=g.id
    WHERE g.id=c.web_group_id AND g.workspace_id=i.workspace_id AND g.status='active' AND g.admission_epoch=c.web_group_epoch
     AND ga.agent_id=s.agent_id AND ga.status='active' AND ga.admission_epoch=c.web_group_agent_epoch
     AND gm.user_id=i.submitted_by AND gm.status='active' AND gm.admission_epoch=i.web_group_member_epoch)
   ELSE c.web_user_id IS NULL OR c.web_user_id=i.submitted_by END
  END END
 FROM manager_inputs i JOIN manager_sessions s ON s.id=i.session_id AND s.workspace_id=i.workspace_id
 JOIN manager_conversations c ON c.id=s.conversation_id AND c.workspace_id=i.workspace_id
 JOIN platform_agents a ON a.id=s.agent_id AND a.workspace_id=i.workspace_id WHERE i.id=$1;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION manager_runtime_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT COALESCE(manager_admitted_chat_input_live($1),manager_input_actor_allowed($1),false);
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION manager_runtime_input_admission_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT COALESCE(manager_admitted_chat_input_live($1),manager_input_admission_allowed($1),false);
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION manager_chat_admission_matches(first_input uuid,second_input uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT a.chat_admission_key IS NOT DISTINCT FROM b.chat_admission_key
 FROM manager_inputs a JOIN manager_inputs b ON b.session_id=a.session_id WHERE a.id=$1 AND b.id=$2;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM manager_inputs WHERE chat_admission_snapshot IS NOT NULL) THEN
  RAISE EXCEPTION 'keep accepted chat scope; use a forward migration';
 END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION manager_chat_admission_matches(uuid,uuid);
DROP FUNCTION manager_runtime_input_admission_allowed(uuid);
DROP FUNCTION manager_runtime_input_actor_allowed(uuid);
DROP FUNCTION manager_admitted_chat_input_live(uuid);
ALTER TABLE manager_inputs DROP CONSTRAINT manager_inputs_chat_admission_pair,
 DROP COLUMN chat_admission_key, DROP COLUMN chat_admission_snapshot, DROP COLUMN chat_lifecycle_epoch;
DROP TRIGGER platform_agents_chat_lifecycle_epoch ON platform_agents;
DROP FUNCTION platform_bump_chat_lifecycle_epoch();
ALTER TABLE platform_agents DROP COLUMN chat_lifecycle_epoch;
