-- +goose Up
ALTER TABLE manager_triggers ADD COLUMN schedule_init_retry_at timestamptz;

-- +goose Down
ALTER TABLE manager_triggers DROP COLUMN schedule_init_retry_at;
