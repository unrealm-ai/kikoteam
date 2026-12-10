-- +goose Up
CREATE TABLE platform_local_first_run (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    account_id uuid NOT NULL REFERENCES platform_accounts(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES platform_workspaces(id) ON DELETE CASCADE,
    login_hash text CHECK (login_hash IS NULL OR length(login_hash)=64),
    login_expires_at timestamptz NOT NULL,
    model_id text NOT NULL DEFAULT '',
    choice text NOT NULL DEFAULT 'pending' CHECK (choice IN ('pending','declined','unavailable','bound'))
);

-- +goose Down
DROP TABLE platform_local_first_run;
