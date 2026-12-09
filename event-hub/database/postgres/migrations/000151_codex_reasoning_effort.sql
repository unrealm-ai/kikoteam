-- +goose Up
ALTER TABLE platform_model_profiles ADD COLUMN codex_reasoning jsonb
 CHECK (codex_reasoning IS NULL OR (protocol='codex_local' AND jsonb_typeof(codex_reasoning)='object'));
ALTER TABLE platform_model_profile_versions ADD COLUMN codex_reasoning jsonb
 CHECK (codex_reasoning IS NULL OR (protocol='codex_local' AND jsonb_typeof(codex_reasoning)='object'));
ALTER TABLE platform_agents ADD COLUMN reasoning_effort text NOT NULL DEFAULT ''
 CHECK (reasoning_effort='' OR (harness='codex' AND model_profile_id IS NOT NULL
 AND reasoning_effort ~ '^[a-z][a-z0-9_-]{0,31}$'));
