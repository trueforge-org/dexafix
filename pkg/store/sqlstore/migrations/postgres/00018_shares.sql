-- +goose Up
-- Health metrics that one account shares with an e-mail address. recipient_email is sealed;
-- recipient_lookup is the same keyed hash as users.email_lookup, so a share waits for an account that
-- does not exist yet. recipient_id is set when it is accepted. The id is random. token_hash is the hash
-- of the link in the last e-mail, gone once the share is answered.
CREATE TABLE data_shares (
  id BIGINT PRIMARY KEY,
  owner_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  recipient_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
  recipient_email TEXT NOT NULL,
  recipient_lookup TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('pending', 'active', 'declined')),
  metrics TEXT NOT NULL,
  since TIMESTAMPTZ,
  ends_at TIMESTAMPTZ,
  token_hash TEXT,
  created_at TIMESTAMPTZ NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL,
  answered_at TIMESTAMPTZ,
  viewed_at TIMESTAMPTZ,
  signed_up_at TIMESTAMPTZ,
  CHECK ((state = 'active') = (recipient_id IS NOT NULL))
);
CREATE UNIQUE INDEX idx_data_shares_pair ON data_shares(owner_id, recipient_lookup);
CREATE UNIQUE INDEX idx_data_shares_token ON data_shares(token_hash);
CREATE INDEX idx_data_shares_recipient ON data_shares(recipient_id);
CREATE INDEX idx_data_shares_lookup ON data_shares(recipient_lookup);

-- When the person proved that the address in email is theirs; NULL when they did not. The statement
-- that changes the address clears it.
ALTER TABLE users ADD COLUMN email_verified_at TIMESTAMPTZ;

-- The links that prove it. email_lookup is the address the link was mailed to: a link proves nothing
-- about another one.
CREATE TABLE email_verifications (
  token_hash TEXT PRIMARY KEY,
  email_lookup TEXT NOT NULL,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_email_verifications_user ON email_verifications(user_id);

-- +goose Down
DROP TABLE email_verifications;
ALTER TABLE users DROP COLUMN email_verified_at;
DROP TABLE data_shares;
