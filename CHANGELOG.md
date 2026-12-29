# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed
- Restructured repository into a root Go module (`github.com/ijon6k/gopod`) with `cmd/gopod`, `internal/`, `pkg/`, `web/`, and `test/`.
- Renamed sprint-based test files to descriptive domain-based names.
- Simplified release and container tagging: `main` publishes rolling `:edge` and `:sha-<short>` (pruned to keep the 10 most recent), while `vX.Y.Z` tags publish GitHub Releases with checksums and `:latest`.
- Added strict `.golangci.yml`, `Makefile`, Dependabot configuration, PR/issue templates, and developer/testing documentation.

### Security
- Removed local domains and bcrypt credentials from `caddy/Caddyfile` and added `caddy/Caddyfile.example`.
- Added `govulncheck` and `golangci-lint` (including `gosec`) to CI.

## [0.1.0] - 2026-12-07

### Added
- Initial public release of GOPOD: rootless Podman PaaS with systemd Quadlets, Compose stacks, Kube manifests, Git/static deployments, managed databases, backups, Caddy ingress, RBAC, and embedded SvelteKit UI.
