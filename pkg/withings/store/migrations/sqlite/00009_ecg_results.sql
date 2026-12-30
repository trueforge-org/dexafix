-- +goose Up
CREATE TABLE yow_ecg_results (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id BIGINT NOT NULL,
    claimed_user_id BIGINT NOT NULL,
    meas_time BIGINT NOT NULL,
    resolved_user_id BIGINT NOT NULL DEFAULT 0,
    untrusted_time BOOLEAN NOT NULL DEFAULT FALSE,
    reason VARCHAR(32) NOT NULL DEFAULT '',
    candidates VARCHAR(512) NOT NULL DEFAULT '',
    values_json TEXT NOT NULL,
    raw_json TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    signal_received_at TIMESTAMP
);
CREATE UNIQUE INDEX yow_ecg_results_tuple ON yow_ecg_results (device_id, claimed_user_id, meas_time);
CREATE INDEX yow_ecg_results_device ON yow_ecg_results (device_id);

-- +goose Down
DROP TABLE yow_ecg_results;
