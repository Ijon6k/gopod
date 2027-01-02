CREATE TABLE IF NOT EXISTS user_invitations (
    id TEXT PRIMARY KEY,
    token_hash TEXT NOT NULL UNIQUE,
    email TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'member',
    permissions_json TEXT NOT NULL DEFAULT '{}',
    project_scopes_json TEXT NOT NULL DEFAULT '[]',
    invited_by TEXT NOT NULL DEFAULT '',
    expires_at DATETIME NOT NULL,
    accepted_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_user_invitations_email ON user_invitations(email);
