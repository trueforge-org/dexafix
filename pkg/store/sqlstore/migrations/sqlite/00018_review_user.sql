-- +goose Up
-- An administrator can turn an account without data into a "review user": it holds made-up data for
-- the reviewers of an app store.
ALTER TABLE users ADD COLUMN review_user INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE users DROP COLUMN review_user;
