-- +goose Up
-- Sleep data from a WSM02 mat. Minutes are kept in hour chunks (1 to 3600 minutes of one hour in
-- data), sealed with the body key like the readings; n says how many minutes there are, so a listing
-- of unassigned spans need not open the data. user_id 0 means nobody owns the minutes yet; a claim
-- moves (part of) an hour to a user and splits it when needed. Records (summary and activity) are
-- one row each, identified by device, kind and external id, and keep their owner across a resend.
CREATE TABLE sleep_hours (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device_ref TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  hour_start TIMESTAMP NOT NULL,
  n INTEGER NOT NULL,
  created_at TIMESTAMP NOT NULL,
  updated_at TIMESTAMP NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL,
  UNIQUE (device_ref, user_id, hour_start)
);
CREATE INDEX idx_sleep_hours_user_time ON sleep_hours(user_id, hour_start);

CREATE TABLE sleep_records (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device_ref TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL,
  external_id TEXT NOT NULL,
  start_at TIMESTAMP NOT NULL,
  end_at TIMESTAMP NOT NULL,
  created_at TIMESTAMP NOT NULL,
  updated_at TIMESTAMP NOT NULL,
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
