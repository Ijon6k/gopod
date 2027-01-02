CREATE TABLE IF NOT EXISTS service_schedules (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    container_name TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    cron TEXT NOT NULL,
    argv_json TEXT NOT NULL,
    timeout_sec INTEGER NOT NULL DEFAULT 60,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_run_at TEXT,
    last_exit_code INTEGER,
    last_status TEXT NOT NULL DEFAULT 'never',
    last_output TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (service_id) REFERENCES services(id) ON DELETE CASCADE,
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_service_schedules_service ON service_schedules(service_id);
