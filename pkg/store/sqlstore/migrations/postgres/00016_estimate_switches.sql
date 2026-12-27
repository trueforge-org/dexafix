-- +goose Up
-- A user's switches for the estimates: without the 7-day average, and without any correction from
-- DEXA scans. Both parts are on until the user switches them off, so the columns say what is off and
-- existing and new users keep them.
ALTER TABLE users ADD COLUMN weight_smoothing_off BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN dexa_calibration_off BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE users DROP COLUMN weight_smoothing_off;
ALTER TABLE users DROP COLUMN dexa_calibration_off;
