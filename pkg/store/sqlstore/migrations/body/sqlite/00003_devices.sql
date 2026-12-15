-- +goose Up
-- The devices a source says a user has linked (Withings: scales, watches, blood pressure monitors),
-- kept next to the measurements they made. What identifies a row stays in plain columns; the
-- description of the device is one JSON document in data, encrypted like the measurements.
CREATE TABLE devices (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  source TEXT NOT NULL,
  external_id TEXT NOT NULL,
  last_seen TIMESTAMP NOT NULL,
  created_at TIMESTAMP NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL,
  UNIQUE (user_id, source, external_id)
);

-- +goose Down
DROP TABLE devices;
