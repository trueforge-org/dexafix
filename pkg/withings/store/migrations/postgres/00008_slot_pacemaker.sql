-- +goose Up
ALTER TABLE yow_slots ADD COLUMN pacemaker BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE yow_slots DROP COLUMN pacemaker;
