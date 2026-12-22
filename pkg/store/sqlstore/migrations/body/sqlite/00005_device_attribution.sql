-- +goose Up
-- Readings taken on a shared device (a scale several people use). Today a reading's device is only
-- inside its encrypted data, so "the readings taken on this device" could not be selected without
-- opening every row. device_ref is our own device reference ("device:<id>", set by the api), not a
-- secret and not the device's own identifier, so it is a plain indexed column and needs no key and
-- no rekey. Old rows stay NULL.
--
-- moved_from is the user the reading was moved away from (NULL when it was never moved), so that an
-- owner can move it back. It is a plain column, not part of the sealed data: a user id is already
-- plain in these tables (user_id), and the value is never sealed with a row context that a move
-- would have to re-create.
ALTER TABLE scale_readings ADD COLUMN device_ref TEXT;
ALTER TABLE scale_readings ADD COLUMN moved_from INTEGER;
CREATE INDEX idx_scale_device_time ON scale_readings(device_ref, measured_at);
ALTER TABLE measurements ADD COLUMN device_ref TEXT;
ALTER TABLE measurements ADD COLUMN moved_from INTEGER;
CREATE INDEX idx_measurements_device_time ON measurements(device_ref, measured_at);

-- Weigh-ins of a shared device that nobody owns yet. scale_ref is the device reference, never a
-- person. The group (the reading, its measurements and why it is here) is one JSON document in data,
-- encrypted with the body key like the other readings.
CREATE TABLE unattributed_readings (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  scale_ref TEXT NOT NULL,
  external_id TEXT,
  measured_at TIMESTAMP NOT NULL,
  untrusted_time BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMP NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL
);
CREATE INDEX idx_unattributed_scale_time ON unattributed_readings(scale_ref, measured_at);
CREATE UNIQUE INDEX idx_unattributed_scale_external ON unattributed_readings(scale_ref, external_id);

-- +goose Down
DROP TABLE unattributed_readings;
DROP INDEX idx_measurements_device_time;
ALTER TABLE measurements DROP COLUMN moved_from;
ALTER TABLE measurements DROP COLUMN device_ref;
DROP INDEX idx_scale_device_time;
ALTER TABLE scale_readings DROP COLUMN moved_from;
ALTER TABLE scale_readings DROP COLUMN device_ref;
