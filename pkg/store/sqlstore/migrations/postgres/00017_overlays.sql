-- +goose Up
-- Overlay content is immutable public data, identified by the SHA-256 of its canonical bytes; its
-- first kind is one X.509 CA certificate stored as DER. uploaded_by is a plain user id, like
-- created_by elsewhere, so deleting a user keeps the library row.
CREATE TABLE overlay_content (
  sha256 TEXT PRIMARY KEY,
  media_type TEXT NOT NULL,
  size BIGINT NOT NULL,
  data BYTEA NOT NULL,
  -- "upload" for content an administrator added, "init" for a CA that secrets init supplies.
  source TEXT NOT NULL DEFAULT 'upload',
  -- The device folder name of init content (for example wbs13 or wup01); empty for uploads.
  device_folder TEXT NOT NULL DEFAULT '',
  uploaded_at TIMESTAMPTZ NOT NULL,
  uploaded_by BIGINT NOT NULL DEFAULT 0
);

-- An overlay is the binding of one plan version to one content digest. The recipe reference,
-- including the output hash, is recorded with the binding so a later catalog change cannot change
-- it silently. A plan without chosen content has no row.
CREATE TABLE overlays (
  plan_id TEXT PRIMARY KEY,
  plan_version INTEGER NOT NULL,
  adapter TEXT NOT NULL,
  recipe_model TEXT NOT NULL,
  recipe_stock_version BIGINT NOT NULL,
  recipe_id TEXT NOT NULL,
  output_sha256 TEXT NOT NULL,
  content_sha256 TEXT NOT NULL REFERENCES overlay_content(sha256),
  created_at TIMESTAMPTZ NOT NULL,
  created_by BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX idx_overlays_content ON overlays(content_sha256);

-- +goose Down
DROP INDEX idx_overlays_content;
DROP TABLE overlays;
DROP TABLE overlay_content;
