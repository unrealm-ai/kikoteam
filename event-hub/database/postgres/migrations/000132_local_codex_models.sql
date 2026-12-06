-- +goose Up
-- Local Codex profiles have no browser-provided endpoint or credential.
-- Until the Engine driver ships, these profiles must not become defaults.
ALTER TABLE platform_model_profiles
 DROP CONSTRAINT platform_model_profiles_protocol_check,
 DROP CONSTRAINT platform_model_profiles_base_url_check,
 ADD CONSTRAINT platform_model_profiles_protocol_check CHECK (protocol IN ('chat_completions','openai_responses','anthropic_messages','codex_local')),
 ADD CONSTRAINT platform_model_profiles_base_url_check CHECK (
   (protocol='codex_local' AND base_url='' AND NOT has_key AND octet_length(credential)=0 AND NOT is_default)
   OR (protocol<>'codex_local' AND length(base_url) BETWEEN 1 AND 2048));
ALTER TABLE platform_model_profile_versions
 DROP CONSTRAINT platform_model_profile_versions_protocol_check,
 ADD CONSTRAINT platform_model_profile_versions_protocol_check CHECK (protocol IN ('chat_completions','openai_responses','anthropic_messages','codex_local')),
 ADD CONSTRAINT platform_model_profile_versions_codex_check CHECK (protocol<>'codex_local' OR base_url='');
ALTER TABLE platform_proxy_models
 DROP CONSTRAINT platform_proxy_models_protocol_check,
 ADD CONSTRAINT platform_proxy_models_protocol_check CHECK (protocol IN ('chat_completions','openai_responses','anthropic_messages','codex_local')),
 ADD CONSTRAINT platform_proxy_models_codex_check CHECK (protocol<>'codex_local' OR (base_url='' AND credential_ciphertext IS NULL AND NOT is_default));

-- +goose Down
-- Existing Codex records make rollback fail rather than deleting configuration.
ALTER TABLE platform_proxy_models
 DROP CONSTRAINT platform_proxy_models_protocol_check,
 DROP CONSTRAINT platform_proxy_models_codex_check,
 ADD CONSTRAINT platform_proxy_models_protocol_check CHECK (protocol IN ('chat_completions','openai_responses','anthropic_messages'));
ALTER TABLE platform_model_profile_versions
 DROP CONSTRAINT platform_model_profile_versions_protocol_check,
 DROP CONSTRAINT platform_model_profile_versions_codex_check,
 ADD CONSTRAINT platform_model_profile_versions_protocol_check CHECK (protocol IN ('chat_completions','openai_responses','anthropic_messages'));
ALTER TABLE platform_model_profiles
 DROP CONSTRAINT platform_model_profiles_protocol_check,
 DROP CONSTRAINT platform_model_profiles_base_url_check,
 ADD CONSTRAINT platform_model_profiles_protocol_check CHECK (protocol IN ('chat_completions','openai_responses','anthropic_messages')),
 ADD CONSTRAINT platform_model_profiles_base_url_check CHECK (length(base_url) BETWEEN 1 AND 2048);
