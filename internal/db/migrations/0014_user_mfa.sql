-- Phase 9: Per-user TOTP two-factor authentication and hashed single-use recovery codes.
ALTER TABLE users ADD COLUMN totp_secret_encrypted TEXT DEFAULT '';
ALTER TABLE users ADD COLUMN totp_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN recovery_codes_hash TEXT DEFAULT '';
