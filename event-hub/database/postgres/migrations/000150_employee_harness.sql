-- +goose Up
ALTER TABLE platform_model_profiles ADD COLUMN harness text NOT NULL DEFAULT 'pi' CHECK (harness IN ('pi','codex'));
ALTER TABLE platform_proxy_models ADD COLUMN harness text NOT NULL DEFAULT 'pi' CHECK (harness IN ('pi','codex'));
ALTER TABLE platform_agents ADD COLUMN harness text NOT NULL DEFAULT 'pi' CHECK (harness IN ('pi','codex'));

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
