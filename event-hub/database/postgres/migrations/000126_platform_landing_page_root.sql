-- +goose Up
ALTER TABLE platform_landing_page_settings
    ADD COLUMN serve_at_root boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE platform_landing_page_settings
    DROP COLUMN serve_at_root;
