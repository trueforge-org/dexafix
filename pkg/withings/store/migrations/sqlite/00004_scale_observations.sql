-- +goose Up
CREATE TABLE yow_scale_observations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    finder_id BIGINT REFERENCES users (id) ON DELETE SET NULL,
    observed_at TIMESTAMP NOT NULL,
    model VARCHAR(32) NOT NULL,
    name VARCHAR(128) NOT NULL,
    mac VARCHAR(12) NOT NULL,
    firmware BIGINT,
    hardware BIGINT,
    bootloader BIGINT,
    rescue BIGINT,
    transport VARCHAR(7) NOT NULL,
    supported BOOLEAN
);
CREATE INDEX yow_scale_observations_finder ON yow_scale_observations (finder_id);

-- +goose Down
DROP TABLE yow_scale_observations;
