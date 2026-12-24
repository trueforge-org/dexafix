-- +goose Up
-- Whose bridge program a pairing or invitation is for: 'yow' (YOW's) or 'dexafix' (our own). A
-- credential works on the door of its kind only. Those from before are YOW's.
ALTER TABLE yow_bridges ADD COLUMN kind TEXT NOT NULL DEFAULT 'yow';
ALTER TABLE yow_bridge_invitations ADD COLUMN kind TEXT NOT NULL DEFAULT 'yow';

-- +goose Down
ALTER TABLE yow_bridge_invitations DROP COLUMN kind;
ALTER TABLE yow_bridges DROP COLUMN kind;
