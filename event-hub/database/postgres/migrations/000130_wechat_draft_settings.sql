-- +goose Up
CREATE TABLE platform_wechat_draft_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version bigint NOT NULL CHECK (version > 0),
    egress_ip text NOT NULL CHECK (length(egress_ip) <= 15),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid REFERENCES platform_accounts(id) ON DELETE SET NULL
);

-- +goose Down
DROP TABLE platform_wechat_draft_settings;
