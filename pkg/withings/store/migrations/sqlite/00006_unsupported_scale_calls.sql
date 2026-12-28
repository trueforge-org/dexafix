-- +goose Up
CREATE TABLE yow_unsupported_calls (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    signature VARCHAR(64) NOT NULL UNIQUE,
    verified BOOLEAN NOT NULL,
    method VARCHAR(16) NOT NULL,
    path VARCHAR(256) NOT NULL,
    action VARCHAR(64) NOT NULL,
    status INTEGER NOT NULL,
    transport VARCHAR(64) NOT NULL,
    model VARCHAR(64) NOT NULL,
    firmware BIGINT NOT NULL,
    claimed_model VARCHAR(64) NOT NULL,
    claimed_firmware BIGINT NOT NULL,
    detail TEXT NOT NULL,
    first_seen TIMESTAMP NOT NULL,
    last_seen TIMESTAMP NOT NULL,
    count BIGINT NOT NULL
);
CREATE INDEX yow_unsupported_calls_last_seen ON yow_unsupported_calls (last_seen);
CREATE INDEX yow_unsupported_calls_listing ON yow_unsupported_calls (last_seen DESC, id DESC);

-- +goose Down
DROP TABLE yow_unsupported_calls;
