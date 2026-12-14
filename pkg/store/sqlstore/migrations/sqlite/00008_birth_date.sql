-- +goose Up
-- The user's birth date as YYYY-MM-DD. Sealed with the encryption key when there is one (context
-- birth_date:<user id>), like the e-mail address. Empty means the user has not entered it.
ALTER TABLE users ADD COLUMN birth_date TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN birth_date;
