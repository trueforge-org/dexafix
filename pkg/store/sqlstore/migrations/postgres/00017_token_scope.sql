-- +goose Up
-- What an access token may do. Empty is a full personal access token; 'app' is the token of the
-- phone app, which opens only the routes the server lists for it.
ALTER TABLE access_tokens ADD COLUMN scope TEXT NOT NULL DEFAULT '';

-- +goose Down
-- A token of the phone app must not come back as a full one.
DELETE FROM access_tokens WHERE scope <> '';
ALTER TABLE access_tokens DROP COLUMN scope;
