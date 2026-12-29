# Development Guide

## Prerequisites

- **Go** matching `go.mod` (1.27+)
- **Bun** (1.x) for the SvelteKit web UI
- **Podman** 5.x (rootless) with user socket enabled:
  ```bash
  systemctl --user enable --now podman.socket
  ```
- Optional tools:
  - `air` for Go hot reload (`.air.toml`)
  - `golangci-lint` v2 for strict Go linting
  - `govulncheck` for vulnerability scanning

## Repository Layout

```text
cmd/gopod/       Main Go server entrypoint
internal/        Private domain packages (auth, db, podman, ingress, runtime, services, storage, ...)
pkg/             Reusable utilities (crypto, httputil)
web/             SvelteKit 2 + Svelte 5 UI (embedded into the Go binary via web/embed.go)
test/
  integration/   API and rootless Podman integration tests
  e2e/           End-to-end workload lifecycle suites
  tools/         Auxiliary test binaries
caddy/           Caddyfile template (see caddy/Caddyfile.example)
deploy/          First-party Quadlet units
scripts/         Install, uninstall, and helper scripts
docs/            Development and testing documentation
```

## Running Locally

Start the backend and web dev server in two terminals:

```bash
# Terminal 1 — Go API server on :8085
make dev-backend

# Terminal 2 — SvelteKit dev server on :5173 (proxies /api and WebSockets to :8085)
make dev-web
```

If you need Caddy locally for ingress routing or access logs:

```bash
podman compose -f compose.dev.yml up -d caddy
```

To build the production single binary with embedded web assets:

```bash
make build
./bin/gopod
```

## Common Make Targets

Run `make help` to list all available targets:

- `make dev-backend` — run the Go server on `:8085`
- `make dev-web` — run Vite/SvelteKit HMR on `:5173`
- `make build` — build `web/dist` and compile `bin/gopod`
- `make check` — run `go vet ./...` and `svelte-check`
- `make test` — run Go tests with `-race` and web unit tests
- `make lint` — run `gofmt`, `golangci-lint`, `bash -n`, `prettier`, and `eslint`
- `make fmt` — format Go and web source files
- `make vuln` — run `govulncheck ./...`

## Branching & Releases

- `main` is the single long-lived branch and must always pass CI.
- Work in short-lived branches (`feat/<scope>`, `fix/<scope>`, `refactor/<scope>`) and squash-merge via PR.
- Pushes to `main` build `ghcr.io/ijon6k/gopod:edge` and `sha-<short>` (old `sha-*` tags are pruned weekly, keeping the 10 most recent).
- SemVer tags (`vX.Y.Z`) trigger a GitHub Release with Linux `amd64`/`arm64` binaries, `SHA256SUMS.txt`, and container tags `:X.Y.Z` and `:latest`.
