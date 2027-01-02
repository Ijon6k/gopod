-- Phase 6: Per-domain maintenance mode (503 Service Unavailable with optional custom HTML).
ALTER TABLE domains ADD COLUMN maintenance_enabled INTEGER DEFAULT 0;
ALTER TABLE domains ADD COLUMN maintenance_html TEXT DEFAULT '';
