-- +goose Up
CREATE TABLE manager_task_card_handoff_files (
    id uuid PRIMARY KEY,
    handoff_id uuid NOT NULL REFERENCES manager_task_card_handoffs(id) ON DELETE CASCADE,
    ordinal smallint NOT NULL CHECK (ordinal BETWEEN 1 AND 8),
    source_path text NOT NULL,
    name text NOT NULL,
    digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    size_bytes bigint NOT NULL CHECK (size_bytes BETWEEN 0 AND 33554432),
    UNIQUE (handoff_id, ordinal),
    UNIQUE (handoff_id, source_path)
);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'task-card handoff attachment history requires migration 138'; END $$;
-- +goose StatementEnd
