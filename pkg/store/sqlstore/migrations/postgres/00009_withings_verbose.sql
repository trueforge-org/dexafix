-- +goose Up
-- Verbose Withings details: the administrator allows them per user, and the user switches them on.
-- Taking the permission away also clears the switch.
ALTER TABLE users ADD COLUMN withings_verbose_allowed BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN withings_verbose BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE users DROP COLUMN withings_verbose_allowed;
ALTER TABLE users DROP COLUMN withings_verbose;
