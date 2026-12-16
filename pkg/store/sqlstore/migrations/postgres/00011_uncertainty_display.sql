-- +goose Up
-- What a user sees of the uncertainty of the estimates, which the Kalman smoother gives: a band
-- around the graphs of the estimates chart, and a "±" on its tiles. Both are shown until the user
-- hides them, so the columns say what is hidden and a new user has them off.
ALTER TABLE users ADD COLUMN hide_sd_chart BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN hide_sd_tiles BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE users DROP COLUMN hide_sd_chart;
ALTER TABLE users DROP COLUMN hide_sd_tiles;
