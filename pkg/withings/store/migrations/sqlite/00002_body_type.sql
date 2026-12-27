-- +goose Up
-- The body type the scale uses for a person's body-fat calculation: 'standard' or 'athlete'. Empty
-- means none was chosen: the copied value or the model's standard applies.
ALTER TABLE yow_slots ADD COLUMN body_type TEXT NOT NULL DEFAULT '';
-- Which "fm" the scale was given for a person, and when: a JSON list, oldest first. An upload does not
-- say which one the scale used, so a weigh-in is labelled with the one it had when it weighed.
ALTER TABLE yow_slots ADD COLUMN fm_sent TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE yow_slots DROP COLUMN fm_sent;
ALTER TABLE yow_slots DROP COLUMN body_type;
