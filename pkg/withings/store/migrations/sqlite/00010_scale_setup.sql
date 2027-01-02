-- +goose Up
ALTER TABLE yow_scales ADD COLUMN setup_settings TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE yow_scales DROP COLUMN setup_settings;
