-- +goose Up
-- The user's sex: male, female or intersex. Sealed with the encryption key when there is one (context
-- sex:<user id>), like the birth date. Empty means the user has not entered it.
ALTER TABLE users ADD COLUMN sex TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE users DROP COLUMN sex;
