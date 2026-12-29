-- +goose Up
-- See the SQLite file of the same name for what the columns mean. user ids are random up to 2^53,
-- so they are BIGINT here like in the other body tables.
CREATE TABLE sleep_hours (
  id BIGSERIAL PRIMARY KEY,
  device_ref TEXT NOT NULL,
  user_id BIGINT NOT NULL DEFAULT 0,
  hour_start TIMESTAMPTZ NOT NULL,
  n INTEGER NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL,
  UNIQUE (device_ref, user_id, hour_start)
);
CREATE INDEX idx_sleep_hours_user_time ON sleep_hours(user_id, hour_start);

CREATE TABLE sleep_records (
  id BIGSERIAL PRIMARY KEY,
  device_ref TEXT NOT NULL,
  user_id BIGINT NOT NULL DEFAULT 0,
  kind TEXT NOT NULL,
  external_id TEXT NOT NULL,
  start_at TIMESTAMPTZ NOT NULL,
  end_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL,
  UNIQUE (device_ref, kind, external_id)
);
CREATE INDEX idx_sleep_records_user_start ON sleep_records(user_id, start_at);

-- +goose Down
DROP INDEX idx_sleep_records_user_start;
DROP TABLE sleep_records;
DROP INDEX idx_sleep_hours_user_time;
DROP TABLE sleep_hours;
