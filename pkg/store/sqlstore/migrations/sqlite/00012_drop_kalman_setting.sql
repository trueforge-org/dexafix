-- +goose Up
-- The Kalman smoother is the only way the fat-free mass is estimated now, so the administrator's
-- switch for it is gone. Delete what was stored, and count it as a change of the settings so that
-- every process that caches them reads them again.
DELETE FROM app_settings WHERE name = 'estimates.kalman_smoother';
UPDATE app_settings_meta SET generation = generation + 1 WHERE id = 1;

-- +goose Down
-- The value cannot be restored, and off, which is what a missing value means, was the default.
SELECT 1;
