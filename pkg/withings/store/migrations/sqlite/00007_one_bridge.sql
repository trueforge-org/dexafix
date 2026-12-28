-- +goose Up
-- Only the DexaFix bridge remains: YOW's pairings and invitations end with it.
DELETE FROM yow_bridges WHERE kind <> 'dexafix';
DELETE FROM yow_bridge_invitations WHERE kind <> 'dexafix';
ALTER TABLE yow_bridges DROP COLUMN kind;
ALTER TABLE yow_bridge_invitations DROP COLUMN kind;

-- +goose Down
ALTER TABLE yow_bridges ADD COLUMN kind TEXT NOT NULL DEFAULT 'yow';
ALTER TABLE yow_bridge_invitations ADD COLUMN kind TEXT NOT NULL DEFAULT 'yow';
UPDATE yow_bridges SET kind = 'dexafix';
UPDATE yow_bridge_invitations SET kind = 'dexafix';
