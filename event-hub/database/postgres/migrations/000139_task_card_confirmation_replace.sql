-- +goose Up
ALTER TABLE manager_human_requests DROP CONSTRAINT manager_human_requests_turn_id_key,
 ADD COLUMN replaces_request_id uuid REFERENCES manager_human_requests(id) ON DELETE CASCADE,
 ADD COLUMN replacement_input_id uuid REFERENCES manager_inputs(id),
 ADD CONSTRAINT manager_human_request_replacement_shape CHECK (
  (replaces_request_id IS NULL AND replacement_input_id IS NULL) OR
  (replaces_request_id IS NOT NULL AND replaces_request_id<>id AND replacement_input_id IS NOT NULL AND card_task_id IS NOT NULL)),
 ADD CONSTRAINT manager_human_request_replaced_once UNIQUE(replaces_request_id);
CREATE UNIQUE INDEX manager_human_request_original_turn ON manager_human_requests(turn_id) WHERE replaces_request_id IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN RAISE EXCEPTION 'confirmation replacement history requires migration 139'; END $$;
-- +goose StatementEnd
