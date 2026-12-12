-- +goose Up
ALTER TABLE manager_engines ADD COLUMN sandbox_mode text NOT NULL DEFAULT 'process'
    CHECK (sandbox_mode IN ('process', 'podman'));
ALTER TABLE manager_conversation_sandboxes
    ADD COLUMN sandbox_mode text NOT NULL DEFAULT 'process' CHECK (sandbox_mode IN ('process', 'podman')),
    ADD COLUMN instance_generation bigint NOT NULL DEFAULT 1 CHECK (instance_generation > 0);

-- The existing environment UUID continues to own the project and Session ledgers.
CREATE TABLE manager_environment_instances (
    environment_id uuid NOT NULL REFERENCES manager_conversation_sandboxes(id) ON DELETE CASCADE,
    instance_generation bigint NOT NULL CHECK (instance_generation > 0),
    manager_engine_id uuid NOT NULL REFERENCES manager_engines(id),
    sandbox_mode text NOT NULL CHECK (sandbox_mode IN ('process', 'podman')),
    provider_instance_id text,
    state text NOT NULL CHECK (state IN ('preparing','ready','stopping','stopped','unknown')),
    PRIMARY KEY (environment_id, instance_generation)
);
INSERT INTO manager_environment_instances(environment_id,instance_generation,manager_engine_id,sandbox_mode,state)
SELECT id,instance_generation,manager_engine_id,sandbox_mode,state FROM manager_conversation_sandboxes;

-- +goose Down
DROP TABLE manager_environment_instances;
ALTER TABLE manager_conversation_sandboxes DROP COLUMN instance_generation, DROP COLUMN sandbox_mode;
ALTER TABLE manager_engines DROP COLUMN sandbox_mode;
