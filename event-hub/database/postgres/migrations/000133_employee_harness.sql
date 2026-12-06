-- +goose Up
ALTER TABLE platform_model_profiles ADD COLUMN harness text NOT NULL DEFAULT 'pi' CHECK (harness IN ('pi','codex'));
ALTER TABLE platform_proxy_models ADD COLUMN harness text NOT NULL DEFAULT 'pi' CHECK (harness IN ('pi','codex'));
UPDATE platform_model_profiles SET harness='codex' WHERE protocol='codex_local';
UPDATE platform_proxy_models SET harness='codex' WHERE protocol='codex_local';

ALTER TABLE platform_agents ADD COLUMN harness text NOT NULL DEFAULT 'pi' CHECK (harness IN ('pi','codex'));

-- Only previously configured native Codex employees keep Codex; existing
-- Responses employees and system assistants retain Pi.
UPDATE platform_agents a SET harness='codex'
WHERE EXISTS (SELECT FROM platform_model_profiles m WHERE m.id=a.model_profile_id AND m.workspace_id=a.workspace_id AND m.protocol='codex_local')
   OR EXISTS (SELECT FROM platform_proxy_models m WHERE m.id=a.platform_model_id AND m.protocol='codex_local');

-- +goose StatementBegin
CREATE FUNCTION platform_lock_employee_harness() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.harness IS DISTINCT FROM OLD.harness THEN
  RAISE EXCEPTION 'employee harness is immutable' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER platform_employee_harness_immutable BEFORE UPDATE OF harness ON platform_agents
FOR EACH ROW EXECUTE FUNCTION platform_lock_employee_harness();
