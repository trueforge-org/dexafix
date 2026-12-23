-- +goose Up
-- Devices shared by a household (a scale, for now), who may use them, and the readings that wait for
-- an owner. Nothing here knows what kind of device it is beyond the kind's name.
-- A household: users (owners and members) who share devices. The name is plain, like a device label;
-- created_by is a plain number.
CREATE TABLE households (
  id BIGSERIAL PRIMARY KEY,
  name TEXT NOT NULL,
  created_by BIGINT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE household_members (
  household_id BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  owner BOOLEAN NOT NULL DEFAULT FALSE,
  state TEXT NOT NULL CHECK (state IN ('pending', 'active', 'declined')),
  invited_by BIGINT,
  invited_at TIMESTAMPTZ NOT NULL,
  accepted_at TIMESTAMPTZ,
  PRIMARY KEY (household_id, user_id)
);
CREATE INDEX idx_household_members_user ON household_members(user_id);

-- A guest or child profile of a household: a row in users that nobody can sign in to. It belongs to
-- the household in profile_household_id (the store removes it with the household). It can never have
-- a role, an address or a passkey handle.
ALTER TABLE users ADD COLUMN profile_household_id BIGINT;
ALTER TABLE users ADD CONSTRAINT users_profile_check
  CHECK (profile_household_id IS NULL OR (role = 'user' AND email = '' AND email_lookup IS NULL AND passkey_handle IS NULL));
CREATE INDEX idx_users_profile ON users(profile_household_id) WHERE profile_household_id IS NOT NULL;

CREATE TABLE shared_devices (
  id BIGSERIAL PRIMARY KEY,
  kind TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  time_zone TEXT NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  battery_level INTEGER,
  last_seen_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  household_id BIGINT REFERENCES households(id) ON DELETE SET NULL
);
CREATE INDEX idx_shared_devices_household ON shared_devices(household_id);

-- A pointer to a group of readings the body service holds for a device; no body data. id is the
-- body service's id. candidates (the users the device named) is sealed.
CREATE TABLE unattributed_refs (
  id BIGINT PRIMARY KEY,
  device_id BIGINT NOT NULL REFERENCES shared_devices(id) ON DELETE CASCADE,
  measured_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  candidates TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_unattributed_refs_device ON unattributed_refs(device_id, measured_at);
CREATE INDEX idx_unattributed_refs_created ON unattributed_refs(created_at);

-- Messages between a browser and a helper, for the processes that do not share memory. payload is
-- sealed; a message is deleted when it is delivered and by maintenance after an hour.
CREATE TABLE relay_messages (
  id BIGSERIAL PRIMARY KEY,
  channel TEXT NOT NULL,
  direction TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  payload TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_relay_messages_channel ON relay_messages(channel, id);
CREATE INDEX idx_relay_messages_created ON relay_messages(created_at);

CREATE TABLE device_notices (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  device_id BIGINT REFERENCES shared_devices(id) ON DELETE CASCADE,
  household_id BIGINT REFERENCES households(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  text TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  read_at TIMESTAMPTZ
);
CREATE INDEX idx_device_notices_user ON device_notices(user_id, id);
CREATE INDEX idx_device_notices_created ON device_notices(created_at);

-- Readings moved from one user to another, for undoing. The users are plain numbers: the rows of a
-- deleted user are removed with them.
CREATE TABLE device_moves (
  id BIGSERIAL PRIMARY KEY,
  device_id BIGINT NOT NULL REFERENCES shared_devices(id) ON DELETE CASCADE,
  reading_id BIGINT NOT NULL,
  from_user BIGINT NOT NULL,
  to_user BIGINT NOT NULL,
  by_user BIGINT NOT NULL,
  at TIMESTAMPTZ NOT NULL,
  undone_at TIMESTAMPTZ
);
CREATE INDEX idx_device_moves_device ON device_moves(device_id, id);

-- +goose Down
DROP TABLE device_moves;
DROP TABLE device_notices;
DROP TABLE relay_messages;
DROP TABLE unattributed_refs;
DROP TABLE shared_devices;
DROP TABLE household_members;
DROP TABLE households;
DELETE FROM users WHERE profile_household_id IS NOT NULL;
DROP INDEX idx_users_profile;
ALTER TABLE users DROP CONSTRAINT users_profile_check;
ALTER TABLE users DROP COLUMN profile_household_id;
