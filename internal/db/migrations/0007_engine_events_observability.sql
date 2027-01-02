ALTER TABLE engine_events ADD COLUMN subsystem TEXT NOT NULL DEFAULT '';
ALTER TABLE engine_events ADD COLUMN request_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_engine_events_ts ON engine_events (ts DESC);
CREATE INDEX IF NOT EXISTS idx_engine_events_subsystem ON engine_events (subsystem);
CREATE INDEX IF NOT EXISTS idx_engine_events_request_id ON engine_events (request_id);
