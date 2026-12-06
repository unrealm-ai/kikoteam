-- +goose Up
-- Workspace service identities share the existing actor foreign keys. They have
-- no email address usable for login, browser credentials, wallet or personal workspace.
ALTER TABLE platform_accounts ADD COLUMN mcp_workspace_id uuid UNIQUE REFERENCES platform_workspaces(id),
  ADD CONSTRAINT platform_mcp_identity CHECK (mcp_workspace_id IS NULL OR
  (email='mcp:'||id::text AND password_hash IS NULL AND NOT email_verified AND NOT is_platform_admin)),
  ADD UNIQUE(mcp_workspace_id,id);

CREATE TABLE platform_workspace_mcp_links (
  workspace_id uuid PRIMARY KEY REFERENCES platform_workspaces(id),
  actor_id uuid NOT NULL UNIQUE,
  version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),
  token_hash bytea UNIQUE, token_cipher bytea, token_hint text,
  issued_at timestamptz, last_used_at timestamptz,
  FOREIGN KEY(workspace_id,actor_id) REFERENCES platform_accounts(mcp_workspace_id,id),
  FOREIGN KEY(workspace_id,actor_id) REFERENCES platform_members(workspace_id,user_id),
  CHECK ((token_hash IS NULL)=(token_cipher IS NULL) AND (token_hash IS NULL)=(token_hint IS NULL)
    AND (token_hash IS NULL)=(issued_at IS NULL))
);
CREATE TABLE platform_workspace_mcp_events (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform_workspace_mcp_links(workspace_id),
  actor_id uuid NOT NULL REFERENCES platform_accounts(id),
  version bigint NOT NULL, action text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX platform_workspace_mcp_events_workspace ON platform_workspace_mcp_events(workspace_id,id DESC);

-- +goose StatementBegin
CREATE FUNCTION platform_mcp_check_membership() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE owner_workspace uuid;
BEGIN
  SELECT mcp_workspace_id INTO owner_workspace FROM platform_accounts WHERE id=NEW.user_id;
  IF owner_workspace IS NOT NULL AND (owner_workspace<>NEW.workspace_id OR NEW.role<>'admin' OR NEW.status<>'active') THEN
    RAISE EXCEPTION 'invalid workspace service identity membership';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd


CREATE TRIGGER platform_mcp_membership BEFORE INSERT OR UPDATE ON platform_members
  FOR EACH ROW EXECUTE FUNCTION platform_mcp_check_membership();

-- +goose StatementBegin
CREATE FUNCTION platform_mcp_check_session() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS(SELECT FROM platform_accounts WHERE id=NEW.account_id AND mcp_workspace_id IS NOT NULL) THEN
    RAISE EXCEPTION 'workspace service identities cannot hold browser sessions';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd


CREATE TRIGGER platform_mcp_session BEFORE INSERT OR UPDATE OF account_id ON platform_sessions
  FOR EACH ROW EXECUTE FUNCTION platform_mcp_check_session();

ALTER TABLE manager_inputs ADD COLUMN workspace_mcp_version bigint,
  ADD CONSTRAINT manager_inputs_workspace_mcp_actor CHECK (workspace_mcp_version IS NULL OR (workspace_mcp_version > 0 AND submitted_by IS NOT NULL));

ALTER TABLE manager_conversations ADD COLUMN workspace_mcp boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT manager_mcp_creator CHECK (NOT workspace_mcp OR (web_user_id IS NOT NULL AND created_by=web_user_id AND web_group_id IS NULL AND channel_binding_id IS NULL)),
  ADD COLUMN mcp_actor_id uuid GENERATED ALWAYS AS (CASE WHEN workspace_mcp THEN web_user_id END) STORED,
  ADD FOREIGN KEY(workspace_id,mcp_actor_id) REFERENCES platform_accounts(mcp_workspace_id,id);
DROP INDEX manager_web_direct_unique;
CREATE UNIQUE INDEX manager_web_direct_unique ON manager_conversations(workspace_id,agent_id,web_user_id)
  WHERE web_user_id IS NOT NULL AND NOT workspace_mcp;

-- +goose StatementBegin
CREATE FUNCTION platform_is_workspace_mcp(actor uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT FROM platform_accounts WHERE id=actor AND mcp_workspace_id IS NOT NULL)
$$;
-- +goose StatementEnd

-- Shared conversations are visible only to active members allowed to use the employee.
-- +goose StatementBegin
CREATE FUNCTION manager_web_chat_allowed(c manager_conversations, actor uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT c.web_user_id=actor OR (c.workspace_mcp AND platform_agent_web_allowed(c.workspace_id,c.agent_id,actor))
$$;
-- +goose StatementEnd



-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_human_recipient_name(workspace uuid, agent uuid, recipient jsonb, require_employee_use boolean) RETURNS text
    LANGUAGE sql STABLE
    AS $$
 SELECT CASE
 WHEN NOT COALESCE(recipient @> jsonb_build_object('kind','user','workspace_id',workspace::text,'agent_id',agent::text),false) THEN NULL
 WHEN recipient->>'provider'='web' THEN (
  SELECT ac.name FROM platform_accounts ac
  WHERE ac.mcp_workspace_id IS NULL AND ac.id=CASE WHEN pg_input_is_valid(recipient->>'external_id','uuid') THEN (recipient->>'external_id')::uuid END
  AND EXISTS(SELECT 1 FROM platform_agents a JOIN platform_members m
    ON m.workspace_id=a.workspace_id AND m.user_id=ac.id
    WHERE a.workspace_id=workspace AND a.id=agent AND a.enabled AND m.status='active')
  AND (NOT require_employee_use OR platform_agent_web_allowed(workspace,agent,ac.id)))
 ELSE (
  SELECT candidate.name
  FROM platform_channel_bindings b
  JOIN platform_agents a ON a.id=b.agent_id AND a.workspace_id=b.workspace_id
  CROSS JOIN LATERAL (
   SELECT u.display_name AS name FROM platform_channel_directory_state d
   JOIN platform_channel_directory_users u ON u.binding_id=d.binding_id
   WHERE b.provider IN ('feishu','dingtalk') AND d.binding_id=b.id AND d.identity_epoch=b.identity_epoch
   AND d.connection_generation=b.connection_generation AND d.external_tenant_id=b.external_tenant_id
   AND d.full_snapshot AND d.expires_at>now() AND u.user_id=recipient->>'external_id' AND u.status IN ('active','unknown')
   UNION ALL
   SELECT COALESCE(c.display_name,m.search_user_id)
   FROM platform_wecom_identity_mappings m LEFT JOIN platform_wecom_contacts c
    ON c.binding_id=m.binding_id AND c.identity_epoch=m.identity_epoch
    AND c.connection_generation=m.connection_generation AND c.search_user_id=m.search_user_id
   WHERE b.provider='wecom' AND m.binding_id=b.id AND m.identity_epoch=b.identity_epoch
   AND m.connection_generation=b.connection_generation AND m.callback_user_id=recipient->>'external_id'
  ) candidate
  WHERE b.workspace_id=workspace AND b.agent_id=agent AND a.enabled AND b.enabled
  AND b.id::text=recipient->>'binding_id' AND b.provider=recipient->>'provider'
  AND b.external_tenant_id<>'' AND b.external_tenant_id=recipient->>'tenant_id' AND b.bot_open_id<>''
  AND (b.provider='feishu' OR b.identity_verified_generation=b.connection_generation)
  AND b.identity_epoch::text=recipient->>'identity_epoch' AND b.connection_generation::text=recipient->>'connection_generation'
  AND recipient->>'identity_namespace'=CASE WHEN b.provider='feishu' THEN 'open_id' ELSE 'user_id' END
  AND (NOT require_employee_use OR platform_channel_actor_access_allowed(b.id,b.access,recipient->>'external_id',false)))
 END;
$$;
-- +goose StatementEnd



-- +goose StatementBegin
CREATE OR REPLACE FUNCTION platform_agent_web_allowed(workspace uuid, agent uuid, actor uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM platform_agents a JOIN platform_members m ON m.workspace_id=a.workspace_id AND m.user_id=$3 AND m.status='active'
 CROSS JOIN LATERAL (SELECT platform_agent_usage_projection(a.usage_config,'web',NULL,0)->'access' AS access) p
 WHERE a.workspace_id=$1 AND a.id=$2 AND a.enabled AND (EXISTS(SELECT FROM platform_accounts ac WHERE ac.id=$3 AND ac.mcp_workspace_id=$1)
 OR (NOT (p.access->'deny_ids' ? $3::text) AND (p.access->>'mode'='all' OR p.access->'allow_ids' ? $3::text))));
$$;
-- +goose StatementEnd



-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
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

-- +goose Down
-- A service identity can own accepted inputs, skills and employees with durable actor FKs.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM platform_workspace_mcp_links) THEN
  RAISE EXCEPTION 'workspace MCP identities exist; retain migration 129 when rolling back application binaries';
 END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_human_recipient_name(workspace uuid, agent uuid, recipient jsonb, require_employee_use boolean) RETURNS text
    LANGUAGE sql STABLE
    AS $$
 SELECT CASE
 WHEN NOT COALESCE(recipient @> jsonb_build_object('kind','user','workspace_id',workspace::text,'agent_id',agent::text),false) THEN NULL
 WHEN recipient->>'provider'='web' THEN (
  SELECT ac.name FROM platform_accounts ac
  WHERE ac.id=CASE WHEN pg_input_is_valid(recipient->>'external_id','uuid') THEN (recipient->>'external_id')::uuid END
  AND EXISTS(SELECT 1 FROM platform_agents a JOIN platform_members m
    ON m.workspace_id=a.workspace_id AND m.user_id=ac.id
    WHERE a.workspace_id=workspace AND a.id=agent AND a.enabled AND m.status='active')
  AND (NOT require_employee_use OR platform_agent_web_allowed(workspace,agent,ac.id)))
 ELSE (
  SELECT candidate.name
  FROM platform_channel_bindings b
  JOIN platform_agents a ON a.id=b.agent_id AND a.workspace_id=b.workspace_id
  CROSS JOIN LATERAL (
   SELECT u.display_name AS name FROM platform_channel_directory_state d
   JOIN platform_channel_directory_users u ON u.binding_id=d.binding_id
   WHERE b.provider IN ('feishu','dingtalk') AND d.binding_id=b.id AND d.identity_epoch=b.identity_epoch
   AND d.connection_generation=b.connection_generation AND d.external_tenant_id=b.external_tenant_id
   AND d.full_snapshot AND d.expires_at>now() AND u.user_id=recipient->>'external_id' AND u.status IN ('active','unknown')
   UNION ALL
   SELECT COALESCE(c.display_name,m.search_user_id)
   FROM platform_wecom_identity_mappings m LEFT JOIN platform_wecom_contacts c
    ON c.binding_id=m.binding_id AND c.identity_epoch=m.identity_epoch
    AND c.connection_generation=m.connection_generation AND c.search_user_id=m.search_user_id
   WHERE b.provider='wecom' AND m.binding_id=b.id AND m.identity_epoch=b.identity_epoch
   AND m.connection_generation=b.connection_generation AND m.callback_user_id=recipient->>'external_id'
  ) candidate
  WHERE b.workspace_id=workspace AND b.agent_id=agent AND a.enabled AND b.enabled
  AND b.id::text=recipient->>'binding_id' AND b.provider=recipient->>'provider'
  AND b.external_tenant_id<>'' AND b.external_tenant_id=recipient->>'tenant_id' AND b.bot_open_id<>''
  AND (b.provider='feishu' OR b.identity_verified_generation=b.connection_generation)
  AND b.identity_epoch::text=recipient->>'identity_epoch' AND b.connection_generation::text=recipient->>'connection_generation'
  AND recipient->>'identity_namespace'=CASE WHEN b.provider='feishu' THEN 'open_id' ELSE 'user_id' END
  AND (NOT require_employee_use OR platform_channel_actor_access_allowed(b.id,b.access,recipient->>'external_id',false)))
 END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION platform_agent_web_allowed(workspace uuid, agent uuid, actor uuid) RETURNS boolean
    LANGUAGE sql STABLE
    AS $_$
 SELECT EXISTS(SELECT 1 FROM platform_agents a JOIN platform_members m ON m.workspace_id=a.workspace_id AND m.user_id=$3 AND m.status='active'
 CROSS JOIN LATERAL (SELECT platform_agent_usage_projection(a.usage_config,'web',NULL,0)->'access' AS access) p
 WHERE a.workspace_id=$1 AND a.id=$2 AND a.enabled AND NOT (p.access->'deny_ids' ? $3::text)
 AND (p.access->>'mode'='all' OR p.access->'allow_ids' ? $3::text));
$_$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_input_actor_allowed(input_id uuid) RETURNS boolean
    LANGUAGE sql STABLE
    AS $_$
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
$_$;
-- +goose StatementEnd
DROP FUNCTION manager_web_chat_allowed(manager_conversations,uuid);
DROP FUNCTION platform_is_workspace_mcp(uuid);
DROP INDEX manager_web_direct_unique;
ALTER TABLE manager_conversations DROP COLUMN mcp_actor_id,DROP COLUMN workspace_mcp;
CREATE UNIQUE INDEX manager_web_direct_unique ON manager_conversations(workspace_id,agent_id,web_user_id) WHERE web_user_id IS NOT NULL;
ALTER TABLE manager_inputs DROP COLUMN workspace_mcp_version;
DROP TRIGGER platform_mcp_session ON platform_sessions;
DROP FUNCTION platform_mcp_check_session();
DROP TRIGGER platform_mcp_membership ON platform_members;
DROP FUNCTION platform_mcp_check_membership();
DROP TABLE platform_workspace_mcp_events,platform_workspace_mcp_links;
ALTER TABLE platform_accounts DROP COLUMN mcp_workspace_id;
