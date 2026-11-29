-- +goose Up
ALTER TABLE platform_image_generation_config_versions
 ADD COLUMN edit_validated_at timestamptz,
 ADD COLUMN edit_enabled boolean NOT NULL DEFAULT false CHECK (NOT edit_enabled OR edit_validated_at IS NOT NULL);
ALTER TABLE platform_image_generations
 ADD COLUMN operation text NOT NULL DEFAULT 'generate' CHECK (operation IN ('generate','edit'));
CREATE TABLE platform_image_generation_inputs (
 generation_id uuid PRIMARY KEY REFERENCES platform_image_generations(id) ON DELETE CASCADE,
 source_kind text NOT NULL CHECK (source_kind IN ('attachment','artifact','work_file')),
 source_id text NOT NULL,
 asset_version text NOT NULL CHECK (asset_version ~ '^[a-f0-9]{64}$'),
 mime_type text NOT NULL CHECK (mime_type='image/png'),
 size_bytes bigint NOT NULL CHECK (size_bytes>0),
 width integer NOT NULL CHECK (width>0), height integer NOT NULL CHECK (height>0)
);

-- +goose Down
DROP TABLE platform_image_generation_inputs;
ALTER TABLE platform_image_generations DROP COLUMN operation;
ALTER TABLE platform_image_generation_config_versions DROP COLUMN edit_enabled, DROP COLUMN edit_validated_at;
