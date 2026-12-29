-- +goose Up
-- The WSM02 Sleep mat tables link to shared_devices(id) with a foreign key: the domain is applied
-- after the main schema and rolled back before it.

CREATE TABLE wsm02_devices (
  device_id BIGINT PRIMARY KEY REFERENCES shared_devices(id) ON DELETE CASCADE,
  -- Normalised: 12 hex digits, upper case.
  mac TEXT NOT NULL UNIQUE,
  -- Sealed with the main key: the identity secret used in the HTTP login hash.
  secret TEXT NOT NULL DEFAULT '',
  -- Sealed with the main key: the 32-character account secret installed over Bluetooth.
  account_secret TEXT NOT NULL DEFAULT '',
  firmware INTEGER NOT NULL DEFAULT 0,
  bootloader INTEGER NOT NULL DEFAULT 0,
  gatt_layout TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'active')),
  -- Plain JSON: microphone, presence, apnea, high-frequency sync and locale; not secret.
  settings TEXT NOT NULL DEFAULT '',
  last_secure BOOLEAN NOT NULL DEFAULT FALSE,
  -- The highest sleeper wire id ever given out for this mat: kept here so that none is reused
  -- after its row went with a deleted user.
  last_wire_id INTEGER NOT NULL DEFAULT 0,
  last_upload_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);

-- The sleeper ids told to a mat (1, 2, 3... per device, never reused), mapped to a person over a
-- half-open time range. At most one row per device is open.
CREATE TABLE wsm02_sleepers (
  device_id BIGINT NOT NULL REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  wire_id INTEGER NOT NULL,
  user_id BIGINT NOT NULL,
  valid_from TIMESTAMPTZ NOT NULL,
  valid_until TIMESTAMPTZ,
  PRIMARY KEY (device_id, wire_id)
);
CREATE INDEX idx_wsm02_sleepers_user ON wsm02_sleepers (user_id);
CREATE UNIQUE INDEX idx_wsm02_sleepers_open ON wsm02_sleepers (device_id) WHERE valid_until IS NULL;

CREATE TABLE wsm02_once (
  addr_key TEXT NOT NULL,
  code TEXT PRIMARY KEY,
  issued_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_wsm02_once_issued ON wsm02_once (issued_at);
CREATE INDEX idx_wsm02_once_addr ON wsm02_once (addr_key, issued_at);

CREATE TABLE wsm02_sessions (
  token_hash TEXT PRIMARY KEY,
  device_id BIGINT NOT NULL REFERENCES wsm02_devices(device_id) ON DELETE CASCADE,
  addr_key TEXT NOT NULL DEFAULT '',
  issued_at TIMESTAMPTZ NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_wsm02_sessions_device ON wsm02_sessions (device_id);
CREATE INDEX idx_wsm02_sessions_expires ON wsm02_sessions (expires_at);

-- +goose Down
DROP TABLE wsm02_sessions;
DROP TABLE wsm02_once;
DROP TABLE wsm02_sleepers;
DROP TABLE wsm02_devices;
