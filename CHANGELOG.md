# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Versioned embedded SQLite migrations (`internal/db/migrations/0001_init.sql`) tracked via `schema_migrations`.
- Strict Cross-Site Request Forgery (CSRF) origin guard for `/api/` mutation routes (excluding webhook endpoints).
- Lima VM test harnesses for Debian 13 and AlmaLinux 9 (SELinux enforcing) under `test/vm/`.
- Fuzz tests covering `.env` serialization, Quadlet parsing, and ingress validation / Caddyfile generation.
- `bootId` in `GET /api/health`, boot-time self-update reconciliation, best-effort pre-update SQLite backup hook, and a subtle admin update indicator dot in the sidebar.

### Changed
- Restructured repository into a root Go module (`github.com/ijon6k/gopod`) with `cmd/gopod`, `internal/`, `pkg/`, `web/`, and `test/`.
- Extracted cohesive leaf packages (`internal/deploylog`, `internal/compose`, `internal/quadlet`) and split large Go files in `internal/ingress` and `internal/services`.
- Moved the control plane default port to dedicated `:8085`; Caddy `:80` catch-all now returns `404` unless a panel domain is explicitly configured.
- Switched production `compose.yml` data and Caddy storage to named volumes (with shared SELinux `:z` label on `gopod-data`).
- Updated installers (`scripts/install.sh`, `scripts/install-beta.sh`) to use the `:edge` channel, publish `:8085`, and print localhost, LAN, and public URLs.
- Renamed sprint-based test files to descriptive domain-based names.
- Simplified release and container tagging: `main` publishes rolling `:edge` and `:sha-<short>` (pruned to keep the 10 most recent), while `vX.Y.Z` tags publish GitHub Releases with checksums and `:latest`.
- Added strict `.golangci.yml`, `Makefile`, Dependabot configuration, PR/issue templates, and developer/testing documentation.
- Simplified the Updates settings tab release notes section to link directly to GitHub Releases.

### Fixed
- Fixed GitHub App manifest registration flow (`state` query param, `callback_urls`, organization URL, RFC1918/link-local rejection with editable public callback URL, error redirect escaping, and SQLite-persisted CSRF states).
- Enforced single-writer SQLite connection pooling (`SetMaxOpenConns(1)`) with WAL mode to eliminate busy errors under concurrent writes.
- Fixed shell syntax typos (`! podman`) in the container self-update swap helper script.
- Fixed native binary self-update checksum filename mismatch (`SHA256SUMS.txt` with `checksums.txt` fallback).
- Fixed named volume resolution for `/app/data` in the container self-update helper and prevented premature `succeeded` status before Quadlet restart.
- Fixed Updates UI reconnect polling to wait for process `bootId` change or disconnect/recovery before reloading the browser.
- Removed duplicate UI controls and improved dark-mode border/text contrast on service detail views.

### Security
- Cleared the full `golangci-lint` suite: archive verification now caps staged database size, terminal resize values are clamped, and failed volume exports can no longer be recorded as completed snapshots.
- Removed local domains and bcrypt credentials from `caddy/Caddyfile` and added `caddy/Caddyfile.example`.
- Hardened Compose `.env` serialization against newline/interpolation injection, enforced `0600` file permissions on compose/Quadlet writes, validated IDs before `os.RemoveAll`, and capped deployment log reads to trailing 4 MiB.
- Added `govulncheck` and `golangci-lint` (including `gosec`) to CI.
- Bumped Go toolchain baseline to `1.27.5` and `golang.org/x/net` to `v0.64.0` to resolve standard-library and HTTP/2 `govulncheck` advisories.

## [0.1.0] - 2026-12-07

### Added
- Initial public release of GOPOD: rootless Podman PaaS with systemd Quadlets, Compose stacks, Kube manifests, Git/static deployments, managed databases, backups, Caddy ingress, RBAC, and embedded SvelteKit UI.
