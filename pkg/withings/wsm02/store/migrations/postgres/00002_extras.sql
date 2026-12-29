-- +goose Up
-- Persistent state of the WSM02 firmware extras: queued check-in commands, the resolved sleep
-- state and its transitions, the Wi-Fi and Bluetooth key changes with their sealed credentials,
-- the calibration settings and the metadata of snoring clips. The audio of a clip is stored by
-- the body service under the clip id; only its metadata lives here.

CREATE TABLE wsm02_commands (
  device_id BIGINT NOT NULL REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  queued_at TIMESTAMPTZ NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (device_id, kind)
);
CREATE INDEX idx_wsm02_commands_expires ON wsm02_commands (expires_at);

-- The resolved bed state is one sealed document per mat. Timestamps inside it are sleep data.
CREATE TABLE wsm02_sleep_state (
  device_id BIGINT PRIMARY KEY REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);

-- One sealed transition per change. created_at is the transition time, kept only for bounded
-- retention cleanup.
CREATE TABLE wsm02_sleep_transitions (
  transition_id TEXT PRIMARY KEY,
  device_id BIGINT NOT NULL REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  created_at TIMESTAMPTZ NOT NULL,
  data TEXT NOT NULL
);
CREATE INDEX idx_wsm02_sleep_transitions_device ON wsm02_sleep_transitions (device_id, created_at);
CREATE INDEX idx_wsm02_sleep_transitions_created ON wsm02_sleep_transitions (created_at);

-- Wi-Fi networks, passwords, pending offers, stamps and the last outcome are one sealed document
-- per mat.
CREATE TABLE wsm02_wifi_state (
  device_id BIGINT PRIMARY KEY REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);

-- The current and pending Bluetooth keys, their stamps and the last outcome are one sealed
-- document per mat.
CREATE TABLE wsm02_key_state (
  device_id BIGINT PRIMARY KEY REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE wsm02_calibration (
  device_id BIGINT PRIMARY KEY REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  enabled BOOLEAN NOT NULL DEFAULT FALSE,
  entry_limit INTEGER NOT NULL DEFAULT 0,
  score_limit INTEGER NOT NULL DEFAULT 0,
  exit_ticks INTEGER NOT NULL DEFAULT 0,
  partner_ratio INTEGER NOT NULL DEFAULT 0,
  partner_weight INTEGER NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL
);

-- Snoring clip metadata. The encrypted audio lives in the body service under clip_id; data holds
-- the sealed start time, duration and format details. expires_at is plain for bounded cleanup.
CREATE TABLE wsm02_clips (
  clip_id TEXT PRIMARY KEY,
  device_id BIGINT NOT NULL REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  expires_at TIMESTAMPTZ NOT NULL,
  data TEXT NOT NULL
);
CREATE INDEX idx_wsm02_clips_device ON wsm02_clips (device_id, expires_at);
CREATE INDEX idx_wsm02_clips_expires ON wsm02_clips (expires_at);

-- +goose Down
DROP TABLE wsm02_clips;
DROP TABLE wsm02_calibration;
DROP TABLE wsm02_key_state;
DROP TABLE wsm02_wifi_state;
DROP TABLE wsm02_sleep_transitions;
DROP TABLE wsm02_sleep_state;
DROP TABLE wsm02_commands;
