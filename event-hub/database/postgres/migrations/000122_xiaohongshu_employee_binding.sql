-- +goose Up
CREATE TABLE platform_xiaohongshu_employee_bindings (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 agent_id uuid NOT NULL,
 account_id text NOT NULL CHECK (char_length(account_id) BETWEEN 1 AND 256),
 account_name text NOT NULL CHECK (char_length(account_name) <= 256),
 bound_by uuid REFERENCES platform_accounts(id) ON DELETE SET NULL,
 bound_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (workspace_id,agent_id,account_id),
 UNIQUE (workspace_id,agent_id,id),
 FOREIGN KEY (workspace_id,agent_id) REFERENCES platform_agents(workspace_id,id) ON DELETE CASCADE
);
CREATE TABLE platform_xiaohongshu_scan_drafts (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 agent_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES platform_accounts(id) ON DELETE CASCADE,
 expires_at timestamptz NOT NULL,
 FOREIGN KEY (workspace_id,agent_id) REFERENCES platform_agents(workspace_id,id) ON DELETE CASCADE
);
ALTER TABLE platform_capability_packages ADD UNIQUE (workspace_id,agent_id,id);
CREATE TABLE platform_xiaohongshu_package_bindings (
 workspace_id uuid NOT NULL,
 agent_id uuid NOT NULL,
 package_id uuid NOT NULL,
 binding_id uuid NOT NULL,
 PRIMARY KEY (package_id,binding_id),
 FOREIGN KEY (workspace_id,agent_id,package_id) REFERENCES platform_capability_packages(workspace_id,agent_id,id) ON DELETE CASCADE,
 FOREIGN KEY (workspace_id,agent_id,binding_id) REFERENCES platform_xiaohongshu_employee_bindings(workspace_id,agent_id,id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE platform_xiaohongshu_package_bindings;
ALTER TABLE platform_capability_packages DROP CONSTRAINT platform_capability_packages_workspace_id_agent_id_id_key;
DROP TABLE platform_xiaohongshu_scan_drafts;
DROP TABLE platform_xiaohongshu_employee_bindings;
