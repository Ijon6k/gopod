# Testing Guide

GOPOD uses layered testing so fast checks stay sub-second while real Linux, Podman, systemd, and Caddy behavior is verified against real infrastructure.

## 1. Unit Tests (Fast, No Daemon Required)

Unit tests live alongside source files (`*_test.go` in Go, `*.test.ts` in `web/`):

```bash
make test       # runs both Go (-race) and web unit tests
make test-go    # go test -race ./...
make test-web   # cd web && bun test
```

## 2. Static Analysis & Security Checks

```bash
make check      # go vet ./... + svelte-check
make lint       # gofmt, golangci-lint (.golangci.yml), bash -n, prettier, eslint
make vuln       # govulncheck ./...
```

Go linting is configured strictly in `.golangci.yml` (covering `errcheck`, `errorlint`, `exhaustive`, `gosec`, `govet`, `nilerr`, `noctx`, `revive`, `rowserrcheck`, `sqlclosecheck`, `staticcheck`, and `bodyclose`).

## 3. Integration & Podman E2E Tests

Integration tests live under `test/integration/` and E2E workload suites under `test/e2e/`. Tests requiring a live rootless Podman socket are opt-in:

```bash
systemctl --user enable --now podman.socket
make test-integration
```

## 4. VM Testing (Lima — Debian & RHEL/AlmaLinux)

To test the installer, rootless Podman, `systemd --user` Quadlets, SELinux, and Caddy ingress on clean Linux hosts without touching your workstation, use the disposable Lima VM harness in `test/vm/`:

```bash
make vm-test-debian                        # Debian 13 (rootless)
make vm-test-rhel                          # AlmaLinux 9 SELinux enforcing (rootless)
./test/vm/run-vm-test.sh debian --root     # Rootful VPS simulation
./test/vm/run-vm-test.sh rhel --keep       # Keep VM running for browser/manual testing
```

When `--keep` is passed, you can inspect the instance via `limactl shell gopod-test-debian -- ...` and remove it later with `limactl delete -f gopod-test-debian`.

## 5. Security & Edge-Case Expectations

When adding or modifying parsers, validators, deployers, or HTTP handlers:

- Include negative/adversarial test cases (newline/header injection, path traversal, symlink escapes, malformed YAML/env input, unauthorized RBAC access).
- Ensure tests run cleanly under `-race`.
- Never swallow runtime errors silently — assert explicit failure behavior when image pulls, socket calls, or unit restarts fail.
