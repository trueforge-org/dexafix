-- +goose Up
-- A user's switches for the estimates: without the 7-day average, and without any correction from
-- DEXA scans. Both parts are on until the user switches them off, so the columns say what is off and
-- existing and new users keep them.
ALTER TABLE users ADD COLUMN weight_smoothing_off INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN dexa_calibration_off INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE users DROP COLUMN weight_smoothing_off;
ALTER TABLE users DROP COLUMN dexa_calibration_off;
