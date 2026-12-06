-- +goose Up
CREATE TABLE platform_wechat_employee_accounts (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 agent_id uuid NOT NULL,
 app_id text NOT NULL CHECK (app_id ~ '^wx[0-9a-f]{16}$'),
 name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
 plugin_version_id uuid NOT NULL REFERENCES platform_plugin_versions(id),
 credential bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (workspace_id,agent_id,app_id),
 UNIQUE (workspace_id,agent_id,id),
 FOREIGN KEY (workspace_id,agent_id) REFERENCES platform_agents(workspace_id,id) ON DELETE CASCADE
);
CREATE TABLE platform_wechat_package_bindings (
 workspace_id uuid NOT NULL,
 agent_id uuid NOT NULL,
 package_id uuid NOT NULL,
 binding_id uuid NOT NULL,
 PRIMARY KEY (package_id,binding_id),
 FOREIGN KEY (workspace_id,agent_id,package_id) REFERENCES platform_capability_packages(workspace_id,agent_id,id) ON DELETE CASCADE,
 FOREIGN KEY (workspace_id,agent_id,binding_id) REFERENCES platform_wechat_employee_accounts(workspace_id,agent_id,id) ON DELETE CASCADE
);
CREATE INDEX platform_wechat_package_bindings_account ON platform_wechat_package_bindings(workspace_id,agent_id,binding_id);

-- +goose Down
DROP TABLE platform_wechat_package_bindings;
DROP TABLE platform_wechat_employee_accounts;
