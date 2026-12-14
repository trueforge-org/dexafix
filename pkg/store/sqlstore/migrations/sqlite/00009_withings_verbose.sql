-- +goose Up
-- Verbose Withings details: the administrator allows them per user, and the user switches them on.
-- Taking the permission away also clears the switch.
ALTER TABLE users ADD COLUMN withings_verbose_allowed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN withings_verbose INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE users DROP COLUMN withings_verbose_allowed;
ALTER TABLE users DROP COLUMN withings_verbose;
