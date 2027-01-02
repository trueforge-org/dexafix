-- +goose Up
-- Recent operational diagnostics. This is a bounded, ephemeral recent view: rows are excluded from
-- db copy and expired after 24 hours. The source is assigned by the receiver, never by the event.
CREATE TABLE diagnostic_events (
  service TEXT NOT NULL CHECK (service IN ('web', 'api', 'body', 'yow', 'worker')),
  provider TEXT NOT NULL DEFAULT '',
  id TEXT NOT NULL,
  at TIMESTAMPTZ NOT NULL,
  code TEXT NOT NULL CHECK (code IN (
    'started', 'stopped', 'ready', 'not_ready', 'dependency_unavailable',
    'dependency_recovered', 'job_succeeded', 'job_failed'
  )),
  duration_ms BIGINT NOT NULL DEFAULT 0 CHECK (duration_ms >= 0 AND duration_ms <= 86400000),
  PRIMARY KEY (service, provider, id),
  CHECK ((service = 'worker' AND provider <> '') OR (service IN ('web', 'api', 'body', 'yow') AND provider = '')),
  CHECK (code IN ('job_succeeded', 'job_failed') OR duration_ms = 0)
);
CREATE INDEX idx_diagnostic_events_at ON diagnostic_events(at);
CREATE INDEX idx_diagnostic_events_source ON diagnostic_events(service, provider, at);

-- +goose Down
DROP TABLE diagnostic_events;
