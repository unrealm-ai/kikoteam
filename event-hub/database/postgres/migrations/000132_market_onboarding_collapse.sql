-- +goose Up
CREATE TABLE platform_market_onboarding_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    reset_version bigint NOT NULL DEFAULT 0 CHECK (reset_version >= 0),
    reset_at timestamptz,
    updated_by uuid REFERENCES platform_accounts(id) ON DELETE SET NULL,
    CHECK ((reset_version = 0) = (reset_at IS NULL))
);
INSERT INTO platform_market_onboarding_settings(singleton, reset_version) VALUES (true, 0);

ALTER TABLE platform_accounts
    ADD COLUMN market_onboarding_collapsed_version bigint
    CHECK (market_onboarding_collapsed_version IS NULL OR market_onboarding_collapsed_version >= 0);

-- +goose Down
ALTER TABLE platform_accounts
    DROP COLUMN market_onboarding_collapsed_version;
DROP TABLE platform_market_onboarding_settings;
