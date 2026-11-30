-- +goose Up
ALTER TABLE manager_task_spaces ADD COLUMN debug_package_ids uuid[];
ALTER TABLE manager_task_spaces ADD CONSTRAINT manager_debug_space_is_private
 CHECK (debug_package_ids IS NULL OR (business_key IS NULL AND cardinality(debug_package_ids) <= 100));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_task_space_actor_allowed(space uuid,actor text,employee uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM manager_task_spaces p JOIN manager_task_space_agents g ON g.task_space_id=p.id
 JOIN platform_members m ON m.workspace_id=p.workspace_id AND m.user_id::text=actor AND m.status='active'
 JOIN platform_agents a ON a.id=g.agent_id AND a.workspace_id=p.workspace_id
 WHERE p.id=space AND p.lifecycle='active' AND g.agent_id=employee AND g.status='active'
 AND CASE WHEN p.debug_package_ids IS NULL
   THEN p.created_by::text=actor AND platform_agent_web_allowed(p.workspace_id,employee,m.user_id)
   ELSE a.enabled AND platform_can_manage_agent(p.workspace_id,employee,m.user_id)
 END);
$$;
-- +goose StatementEnd
-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION manager_task_space_actor_allowed(space uuid,actor text,employee uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM manager_task_spaces p JOIN manager_task_space_agents g ON g.task_space_id=p.id
 JOIN platform_members m ON m.workspace_id=p.workspace_id AND m.user_id::text=actor AND m.status='active'
 WHERE p.id=space AND p.created_by::text=actor AND p.lifecycle='active' AND g.agent_id=employee AND g.status='active'
 AND platform_agent_web_allowed(p.workspace_id,employee,m.user_id));
$$;
-- +goose StatementEnd
-- Prevent old code from running a debug task with ordinary usage rules.
ALTER TABLE manager_task_spaces DROP CONSTRAINT manager_debug_space_is_private,
 ADD CONSTRAINT manager_debug_spaces_must_be_removed_before_downgrade CHECK (debug_package_ids IS NULL);
ALTER TABLE manager_task_spaces DROP CONSTRAINT manager_debug_spaces_must_be_removed_before_downgrade,
 DROP COLUMN debug_package_ids;
