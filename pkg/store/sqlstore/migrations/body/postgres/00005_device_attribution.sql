-- +goose Up
-- See the SQLite file of the same name for what the columns mean.
ALTER TABLE scale_readings ADD COLUMN device_ref TEXT;
ALTER TABLE scale_readings ADD COLUMN moved_from BIGINT;
CREATE INDEX idx_scale_device_time ON scale_readings(device_ref, measured_at);
ALTER TABLE measurements ADD COLUMN device_ref TEXT;
ALTER TABLE measurements ADD COLUMN moved_from BIGINT;
CREATE INDEX idx_measurements_device_time ON measurements(device_ref, measured_at);

CREATE TABLE unattributed_readings (
  id BIGSERIAL PRIMARY KEY,
  scale_ref TEXT NOT NULL,
  external_id TEXT,
  measured_at TIMESTAMPTZ NOT NULL,
  untrusted_time BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMPTZ NOT NULL,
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
