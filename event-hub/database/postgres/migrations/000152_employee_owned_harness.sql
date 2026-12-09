-- +goose Up
-- API models provide a protocol, not an engine binding. Existing employees
-- keep the engine they already own (including employees from the CX preview).
ALTER TABLE platform_model_profiles DROP COLUMN harness;
ALTER TABLE platform_proxy_models DROP COLUMN harness;
