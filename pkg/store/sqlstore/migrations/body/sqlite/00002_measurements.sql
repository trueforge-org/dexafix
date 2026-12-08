-- +goose Up
-- Every measure group a source returns (Withings: blood pressure, temperature, pulse wave velocity,
-- ECG intervals, ...), next to the scale readings that are derived from the body composition ones.
-- What identifies, orders and sorts a row stays in plain columns; the values by key and the group as
-- the source sent it are one JSON document in data, encrypted like the scale readings.
CREATE TABLE measurements (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  measured_at TIMESTAMP NOT NULL,
  source TEXT NOT NULL,
  method TEXT NOT NULL,
  kind TEXT NOT NULL,
  external_id TEXT NOT NULL,
  created_at TIMESTAMP NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL,
  UNIQUE (user_id, source, external_id)
);
CREATE INDEX idx_measurements_user_kind_time ON measurements(user_id, kind, measured_at);

-- +goose Down
DROP TABLE measurements;
