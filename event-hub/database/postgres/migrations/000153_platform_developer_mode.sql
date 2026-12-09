-- +goose Up
CREATE TABLE platform_developer_mode_settings (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 enabled boolean NOT NULL DEFAULT true,
 version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),
 updated_by uuid REFERENCES platform_accounts(id) ON DELETE SET NULL,
 updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO platform_developer_mode_settings(singleton) VALUES (true);

-- +goose Down
DROP TABLE platform_developer_mode_settings;
