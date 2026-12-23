-- +goose Up
-- The YOW tables link to our generic device tables by device_id (shared_devices.id) and user_id
-- (users.id) and the code enforces the link: a database-level foreign key would tie this domain's
-- migrations to the main schema's, and the domain is rolled back and applied on its own.

CREATE TABLE yow_scales (
  device_id BIGINT PRIMARY KEY,
  -- Normalised: 12 hex digits, upper case.
  mac TEXT NOT NULL UNIQUE,
  model TEXT NOT NULL DEFAULT '',
  -- Sealed with the main key.
  secret TEXT NOT NULL DEFAULT '',
  hardware_version INTEGER NOT NULL DEFAULT 0,
  bootloader_version INTEGER NOT NULL DEFAULT 0,
  firmware_version INTEGER NOT NULL DEFAULT 0,
  owner_host TEXT NOT NULL DEFAULT '',
  owner_transport TEXT NOT NULL DEFAULT '',
  -- Sealed JSON: the settings captured from the scale, replayed to it.
  captured TEXT NOT NULL DEFAULT '',
  captured_at TIMESTAMPTZ,
  capture_state TEXT NOT NULL DEFAULT '',
  capture_error TEXT NOT NULL DEFAULT ''
);

CREATE TABLE yow_slots (
  device_id BIGINT NOT NULL,
  -- The number the scale echoes back for this member; at most 8 per scale (checked in code).
  yow_user_id INTEGER NOT NULL,
  user_id BIGINT NOT NULL,
  short_name TEXT NOT NULL DEFAULT '',
  screens TEXT NOT NULL DEFAULT '',
  -- Sealed JSON: the recognition weight sent at login.
  reference TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (device_id, yow_user_id)
);
CREATE INDEX idx_yow_slots_user ON yow_slots (user_id);

CREATE TABLE yow_bridges (
  helper_id TEXT PRIMARY KEY,
  credential_hash TEXT NOT NULL,
  -- Who paired it, and for which household (0: none).
  user_id BIGINT NOT NULL DEFAULT 0,
  household_id BIGINT NOT NULL DEFAULT 0,
  session_hash TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL,
  revoked BOOLEAN NOT NULL DEFAULT FALSE,
  run_id TEXT NOT NULL DEFAULT '',
  run_lease_until TIMESTAMPTZ
);
CREATE UNIQUE INDEX idx_yow_bridges_credential ON yow_bridges (credential_hash);
-- One pairing per user and household.
CREATE UNIQUE INDEX idx_yow_bridges_live_user ON yow_bridges (user_id, household_id) WHERE NOT revoked;

CREATE TABLE yow_bridge_invitations (
  token_hash TEXT PRIMARY KEY,
  user_id BIGINT NOT NULL DEFAULT 0,
  household_id BIGINT NOT NULL DEFAULT 0,
  session_hash TEXT NOT NULL DEFAULT '',
  expires_at TIMESTAMPTZ NOT NULL,
  used_at TIMESTAMPTZ
);

CREATE TABLE yow_login_codes (
  addr_key TEXT NOT NULL,
  code TEXT PRIMARY KEY,
  issued_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_yow_login_codes_issued ON yow_login_codes (issued_at);
CREATE INDEX idx_yow_login_codes_addr ON yow_login_codes (addr_key, issued_at);

CREATE TABLE yow_sessions (
  token_hash TEXT PRIMARY KEY,
  device_id BIGINT NOT NULL,
  addr_key TEXT NOT NULL DEFAULT '',
  expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_yow_sessions_device ON yow_sessions (device_id);
CREATE INDEX idx_yow_sessions_expires ON yow_sessions (expires_at);

-- Firmware images (design 24.7). Public vendor code, so not sealed; the hash is checked on every read.
CREATE TABLE yow_firmware (
  sha256 TEXT PRIMARY KEY,
  model TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 0,
  -- stock or patched.
  kind TEXT NOT NULL,
  -- recipe, bridge, lookup or url.
  origin TEXT NOT NULL,
  -- pinned, sha1 or none.
  verified TEXT NOT NULL,
  size BIGINT NOT NULL,
  source_url TEXT NOT NULL DEFAULT '',
  stored_at TIMESTAMPTZ NOT NULL,
  -- users.id; 0 for the server itself.
  stored_by BIGINT NOT NULL DEFAULT 0,
  data BYTEA NOT NULL
);
CREATE INDEX idx_yow_firmware_stored ON yow_firmware (stored_at);

-- +goose Down
DROP TABLE yow_firmware;
DROP TABLE yow_sessions;
DROP TABLE yow_login_codes;
DROP TABLE yow_bridge_invitations;
DROP TABLE yow_bridges;
DROP TABLE yow_slots;
DROP TABLE yow_scales;
