-- +goose Up
-- The body type the scale uses for a person's body-fat calculation: 'standard' or 'athlete'. Empty
-- means none was chosen: the copied value or the model's standard applies.
ALTER TABLE yow_slots ADD COLUMN body_type TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE yow_slots DROP COLUMN body_type;
