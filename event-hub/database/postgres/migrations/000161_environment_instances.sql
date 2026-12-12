-- +goose Up
ALTER TABLE manager_engines ADD COLUMN sandbox_mode text NOT NULL DEFAULT 'process'
    CHECK (sandbox_mode IN ('process', 'podman'));
ALTER TABLE manager_conversation_sandboxes
    ADD COLUMN sandbox_mode text NOT NULL DEFAULT 'process' CHECK (sandbox_mode IN ('process', 'podman')),
    ADD COLUMN instance_generation bigint NOT NULL DEFAULT 1 CHECK (instance_generation > 0),
    ADD COLUMN provider_instance_id text;

-- +goose Down
ALTER TABLE manager_conversation_sandboxes
    DROP COLUMN provider_instance_id,
    DROP COLUMN instance_generation,
    DROP COLUMN sandbox_mode;
ALTER TABLE manager_engines DROP COLUMN sandbox_mode;
