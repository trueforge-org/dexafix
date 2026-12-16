-- +goose Up
-- Long runs of samples that do not fit a measurement: the signal of an ECG and the heart rate of one
-- day. What identifies and orders a row stays in plain columns (n is the number of samples, so a list
-- need not open the data); the samples are one JSON document in data, encrypted like the measurements.
CREATE TABLE series (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  source TEXT NOT NULL,
  kind TEXT NOT NULL,
  external_id TEXT NOT NULL,
  measured_at TIMESTAMP NOT NULL,
  n INTEGER NOT NULL,
  created_at TIMESTAMP NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL,
  UNIQUE (user_id, source, kind, external_id)
);
CREATE INDEX idx_series_user_kind_time ON series(user_id, kind, measured_at);

-- +goose Down
DROP TABLE series;
