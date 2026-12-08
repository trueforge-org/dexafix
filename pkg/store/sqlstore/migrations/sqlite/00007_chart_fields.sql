-- +goose Up
-- The graphs a user shows on the estimates chart, comma separated. Empty means they never chose,
-- and 'none' means they chose to show no graph. The hidden table columns are kept apart.
ALTER TABLE users ADD COLUMN chart_fields TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN chart_fields;
