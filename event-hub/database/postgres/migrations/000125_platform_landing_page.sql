-- +goose Up
CREATE TABLE platform_landing_page_settings (
    singleton boolean PRIMARY KEY CHECK (singleton),
    version bigint NOT NULL CHECK (version > 0),
    enabled boolean NOT NULL DEFAULT false,
    path_suffix text NOT NULL DEFAULT '' CHECK (length(path_suffix) <= 128),
    html text NOT NULL DEFAULT '' CHECK (octet_length(html) <= 2097152),
    updated_by uuid REFERENCES platform_accounts(id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (NOT enabled OR (path_suffix <> '' AND html <> ''))
);

-- +goose Down
DROP TABLE platform_landing_page_settings;
