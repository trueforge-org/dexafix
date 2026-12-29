-- +goose Up
-- See the SQLite file of the same name for what the columns mean. user ids are random up to 2^53,
-- so they are BIGINT here like in the other body tables.
CREATE TABLE sleep_clips (
  id BIGSERIAL PRIMARY KEY,
  device_ref TEXT NOT NULL,
  user_id BIGINT NOT NULL DEFAULT 0,
  clip_id TEXT NOT NULL,
  start_at TIMESTAMPTZ NOT NULL,
  duration_ms BIGINT NOT NULL,
  sample_rate INTEGER NOT NULL,
  shift INTEGER NOT NULL,
  aborted BOOLEAN NOT NULL DEFAULT FALSE,
  size INTEGER NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  row_uid TEXT NOT NULL UNIQUE,
  data TEXT NOT NULL,
  UNIQUE (device_ref, clip_id),
  UNIQUE (device_ref, start_at)
);
CREATE INDEX idx_sleep_clips_user_start ON sleep_clips(user_id, start_at);
CREATE INDEX idx_sleep_clips_device_start ON sleep_clips(device_ref, start_at);

-- +goose Down
DROP INDEX idx_sleep_clips_device_start;
DROP INDEX idx_sleep_clips_user_start;
DROP TABLE sleep_clips;
