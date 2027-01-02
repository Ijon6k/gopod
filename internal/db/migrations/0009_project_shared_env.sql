-- Phase 3: Project-level shared environment variables (encrypted at rest with AES-256-GCM).
ALTER TABLE projects ADD COLUMN env_vars_encrypted TEXT DEFAULT '';
ALTER TABLE projects ADD COLUMN env_raw_encrypted TEXT DEFAULT '';
