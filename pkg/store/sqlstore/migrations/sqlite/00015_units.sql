-- +goose Up
-- The units a user reads and types weights and heights in. Empty is the default, kg and cm. The
-- stored values stay in kg and cm.
ALTER TABLE users ADD COLUMN weight_unit TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN height_unit TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN weight_unit;
ALTER TABLE users DROP COLUMN height_unit;
