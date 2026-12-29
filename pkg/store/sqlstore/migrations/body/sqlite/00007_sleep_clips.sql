-- +goose Up
-- Snoring clips of a WSM02 sleep mat. The audio is a playback WAV (base64 text) in data, sealed with
-- the body key with a context that names the owner and row_uid; the metadata stays in plain columns
-- for listing without opening the audio. user_id 0 means nobody owns the clip yet; a claim moves a
-- clip to a user and reseals it. A clip is identified within its device by clip_id and start time;
-- both are unique, so a resend never makes a second row.
CREATE TABLE sleep_clips (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device_ref TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  clip_id TEXT NOT NULL,
  start_at TIMESTAMP NOT NULL,
  duration_ms INTEGER NOT NULL,
  sample_rate INTEGER NOT NULL,
  shift INTEGER NOT NULL,
  aborted INTEGER NOT NULL DEFAULT 0,
  size INTEGER NOT NULL,
  created_at TIMESTAMP NOT NULL,
  updated_at TIMESTAMP NOT NULL,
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
