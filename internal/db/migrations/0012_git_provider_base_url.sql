-- Phase 7: Optional self-hosted instance base URL for vendor-agnostic Git providers.
ALTER TABLE git_tokens ADD COLUMN base_url TEXT DEFAULT '';
