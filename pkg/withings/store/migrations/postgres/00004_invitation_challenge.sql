-- +goose Up
-- The S256 challenge of an invitation that only the holder of its verifier can use (the DexaFix phone
-- app); empty: none.
ALTER TABLE yow_bridge_invitations ADD COLUMN challenge TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE yow_bridge_invitations DROP COLUMN challenge;
