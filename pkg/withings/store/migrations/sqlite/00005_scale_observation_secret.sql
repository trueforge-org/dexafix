-- +goose Up
ALTER TABLE yow_scale_observations ADD COLUMN secret TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE yow_scale_observations DROP COLUMN secret;
