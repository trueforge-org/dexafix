-- +goose Up
-- The correction of readings for the time of day and the Forbes prior of the smoother are always on now, so the administrator's
-- switches for them are gone. Delete what was stored, and count it as a change of the settings so that
-- every process that caches them reads them again.
DELETE FROM app_settings WHERE name IN ('estimates.error_covariates', 'estimates.forbes_prior');
UPDATE app_settings_meta SET generation = generation + 1 WHERE id = 1;

-- +goose Down
-- The value cannot be restored, and off, which is what a missing value meant, was the default; they are always on now.
SELECT 1;
