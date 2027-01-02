<div align="center">
  <img src="web/static/logo.png" width="72" height="72" alt="GOPOD logo" />
  <h1>GOPOD</h1>
  <p><strong>Self-hosted, Podman-native PaaS for Linux.</strong><br/>
  Rootless containers, systemd Quadlets, and Caddy ingress behind a single Go binary.</p>

[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](LICENSE)
[![Podman 5](https://img.shields.io/badge/Podman-rootless%20%7C%20pods%20%7C%20Quadlet-892CA0)](https://podman.io)
[![Go 1.27](https://img.shields.io/badge/Backend-Go_1.27-00ADD8)](https://go.dev)
[![Svelte 5](https://img.shields.io/badge/Frontend-SvelteKit_2_%2B_Svelte_5-FF3E00)](https://svelte.dev)
[![Caddy 2](https://img.shields.io/badge/Ingress-Caddy_2-005B94)](https://caddyserver.com)
</div>

## Screenshots

| Projects                                                                                                            | Service (compose stack)                                                                                            |
| ------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| <img src="preview/projects.png" width="100%" alt="Project view: services, status, domains and recent deployments"/> | <img src="preview/service-compose.png" width="100%" alt="Service view: deploy actions and inline compose editor"/> |
| <img src="preview/topology.png" width="100%" alt="Topology graph: pods, containers and Caddy ingress"/>             | <img src="preview/monitoring.png" width="100%" alt="Monitoring: host metrics and the workload tree"/>              |

## Credits & Background

Self-hosted PaaS exists today because projects like [Dokploy](https://github.com/Dokploy/dokploy) proved that deploying and managing your own servers can feel genuinely effortless. GOPOD draws heavily on Dokploy as a reference for product workflows, session ergonomics, RBAC concepts, and self-hosted UX — full respect to the Dokploy team and community. To be transparent: GOPOD is an independent, ground-up Go + Svelte implementation; it shares no code, runtime, or build with Dokploy, and there is no affiliation or endorsement in either direction.

The user interface is built on [Kumo](https://github.com/cloudflare/kumo-svelte), Cloudflare's open-source design system. Credit where it belongs — the visual language is theirs, the application code is not.

The technical reason GOPOD exists: most self-hosted PaaS platforms depend on the rootful Docker daemon (`/var/run/docker.sock`), which brings a root-privileged daemon, a single point of failure in `dockerd`, and an idle memory footprint that is heavy on a 1–2 GB VPS. GOPOD talks directly to the rootless Podman socket as its primary runtime and uses `systemd --user` (Quadlet) as the supervisor of record.

## What GOPOD does

- **Rootless Podman as the engine** — everything goes through the libpod REST API on the user socket (`/run/user/$UID/podman/podman.sock`). No root daemon, no `dockerd`.
- **Quadlet, first-class** — services can be declarative `.container` / `.pod` units supervised by `systemd --user`, edited from a structured UI, with restart-on-boot built in.
- **Podman pods & networking** — group related containers into real pods sharing a network namespace and localhost, plus manage custom Podman networks (create, connect, disconnect).
- **Docker Compose stacks** — inline compose editor and Git-backed compose deployment, with Netavark networking on `gopod-net` or optional Podman pod encapsulation.
- **Kube manifests** — `podman kube play` for declarative YAML workloads.
- **Git-based & static applications** — build from Git repos with Dockerfile, Railpack, Nixpacks, or Static SPA builders, or upload Static Drop (`.zip`) bundles, with GitHub App / Git provider integration, signed webhooks, rollback snapshots, and optional fresh-volume rollouts.
- **Curated templates catalog** — 200+ ready-to-deploy Compose templates with preserved `${VAR}` environment references, plus support for adding or removing your own external template sources.
- **Managed databases & scheduled jobs** — templated engine images (Postgres, MySQL, MariaDB, MongoDB, Redis) with native dump/restore, plus per-service cron jobs for scheduled in-container commands.
- **Storage & disaster recovery** — volume snapshots, scheduled backups, S3-compatible destinations, and encrypted instance self-backups.
- **Caddy ingress & DNS** — per-service domains with automatic Let's Encrypt TLS (or HTTP-only for Cloudflare Tunnel / LAN setups), custom path prefixes, basic auth, WebSocket pass-through, vendor-agnostic DNS providers, and DNS validation through the Caddy admin socket.
- **Operate, watch, debug** — live CPU/RAM/storage telemetry over SSE, 7-day SQLite historical metrics, per-workload resource tree, interactive HTML5 Canvas (pan, pinch-to-zoom, drag, and multi-domain route tracing), streaming build and container logs, browser exec/terminal, Discord/Telegram notifications, self-updater, and an audit log.
- **Centralized credentials, invitations & strict RBAC** — reusable Git SSH deploy keys, PATs, registry credentials, single-use invitation links, 3-day sliding sessions, optional TOTP MFA, and strict backend-enforced project/service scoping across runtime APIs, metrics, and logs.
- **Scoped API tokens, MCP server & CLI** — manage everything from the Web UI, a single-binary cross-platform CLI (`gopod`), or AI clients over Streamable HTTP MCP (`/api/mcp`), backed by SHA-256 hashed scoped tokens and live permission switching. See [docs/api-mcp-cli.md](docs/api-mcp-cli.md).
- **Small by construction** — one Go binary with embedded SQLite plus Caddy; it idles well under ~100 MB, which makes a 1–2 GB VPS realistic.

## Known limitations

Stated plainly, because marketing-driven READMEs are exhausting:

- Systemd Quadlet supervision uses the host `systemd --user` manager via rootless Podman; `--allow-root` installations fall back to managing Podman containers directly.

## Requirements

- Linux with systemd and cgroups v2 (Debian, Ubuntu, Arch, Rocky, Alpine — anything with a systemd user manager).
- Podman 5.x rootless, user socket enabled:
  ```bash
  systemctl --user enable --now podman.socket
  ```
- Internet access for Let's Encrypt if you want real certificates through Caddy.

## Quick start

### One-Liner Quick Install (Recommended)

Install GOPOD directly on your Linux host with a single command. The installer detects your distribution, configures rootless Podman and unprivileged ports, sets up storage, and brings up the services with a live visual progress indicator:

```bash
# Production Stable (Default: ghcr.io/ijon6k/gopod:latest)
curl -fsSL https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/install.sh | bash

# Rolling Edge Preview (ghcr.io/ijon6k/gopod:edge)
curl -fsSL https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/install-beta.sh | bash

# Interactive Custom Installation Wizard (Tag, Port, and Mode selection)
curl -fsSL https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/custom-install.sh | bash
```

### Security and Privilege Context

GOPOD runs 100% rootless by default. Containers execute within an isolated user namespace (`/run/user/$UID/podman/podman.sock`) with no root daemon and zero container-escape access to the host filesystem.

| Mode | Workloads | Installation Command |
| :--- | :--- | :--- |
| **Rootless (Default)** | Web applications, APIs, databases, background workers, reverse proxy | `curl -fsSL https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/install.sh \| bash` |
| **Rootful (Advanced)** | Kernel networking (WireGuard host TUN/TAP), raw block storage, eBPF probes | `curl -fsSL https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/install.sh \| bash -s -- --allow-root` |

When executed as `root` on a fresh machine, the default installer automatically provisions a dedicated unprivileged `gopod` service user and installs the `/usr/local/bin/gopod` CLI wrapper. Operators can run management commands (`gopod ps`, `gopod logs`, `gopod restart`) directly without switching users or configuring environment variables.

### Manual Installation from Git

If you prefer to clone the repository and run locally:

```bash
git clone https://github.com/ijon6k/gopod.git
cd gopod
./scripts/install.sh                   # Container stack (Default, Recommended)
./scripts/install.sh --mode=quadlet    # Systemd Quadlet user units (Experimental)
./scripts/install.sh --channel=edge   # Rolling edge channel
./scripts/install.sh --tag=sha-xxxx    # Specific commit SHA or release tag
./test/vm/run-vm-test.sh debian        # Disposable Debian Lima VM test
./test/vm/run-vm-test.sh rhel          # Disposable AlmaLinux (RHEL/SELinux) Lima VM test
```

For detailed documentation on flags, storage layout, Quadlet vs Container architecture, and troubleshooting, see the [Scripts Documentation](scripts/README.md).

Prefer doing it by hand:

```bash
cp deploy/gopod-net.network ~/.config/containers/systemd/
# ...or simply:
podman compose up -d --build
```

After that:

- Dashboard: `http://<host>:8085` (first visit opens the setup wizard to create the initial admin account; additional users and roles can be configured later in Access Control).
- Caddy ingress: `:80` / `:443` for your service domains.

### CLI Installer (Linux, macOS, Windows)

Install the standalone `gopod` CLI binary to manage remote GOPOD instances with a scoped API token (`gp_...`):

```bash
# Linux & macOS (defaults to latest release)
curl -fsSL https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/install-cli.sh | bash

# Pin a specific version
curl -fsSL https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/install-cli.sh | GOPOD_VERSION=v0.2.1 bash
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/ijon6k/gopod/main/scripts/install-cli.ps1 | iex
```

Then authenticate:

```bash
gopod login --url https://gopod.example.com --token gp_YOUR_TOKEN
gopod status
```

See [docs/api-mcp-cli.md](docs/api-mcp-cli.md) for the full command reference and MCP client configuration snippets.

## Development

Day-to-day development does not need the container path. The backend is a plain Go server; the web UI is SvelteKit with Vite HMR proxying `/api` and WebSockets to it.

```bash
# optional, only if you need Caddy locally (admin API + access logs):
podman compose -f compose.dev.yml up -d caddy

make dev-backend   # or: go run ./cmd/gopod  (or `air` using .air.toml)
make dev-web       # cd web && bun install && bun run dev (http://localhost:5173, HMR to :8085)
```

Quality gates expected on every change:

```bash
make check   # go vet + svelte-check
make test    # go test -race ./... + web unit tests
make lint    # gofmt + golangci-lint + prettier + eslint + bash -n
make vuln    # govulncheck ./...
```

See [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) and [docs/TESTING.md](docs/TESTING.md) for details.

Frontend work must follow the [UI standards](AGENTS.md): semantic tokens from `web/src/app.css` only, no hardcoded colors, English copy.

## Architecture

```mermaid
graph TD
    User([Browser / Developer]) -->|HTTPS :80 / :443| Caddy[Caddy Reverse Proxy]
    User -->|HTTP :8085 / WebSockets| GoBackend[GOPOD Go Backend]

    subgraph Host["Linux Host (cgroups v2, rootless)"]
        GoBackend -->|Podman REST API| PodmanSocket["/run/user/$UID/podman/podman.sock"]
        GoBackend -->|Dynamic Routes / Caddyfile| CaddyAPI["/run/gopod-caddy/admin.sock"]
        GoBackend -->|Persistent State| SQLite[(Embedded SQLite)]

        PodmanSocket --> PodmanEngine[Podman Engine]
        PodmanEngine --> Pod1[Podman Pods]
        PodmanEngine --> Quadlet["Quadlet units (~/.config/containers/systemd)"]
        PodmanEngine --> Compose[Podman Compose Stacks]
    end

    Caddy -->|Reverse Proxy| Pod1
    Caddy -->|Reverse Proxy| Quadlet
    Caddy -->|Reverse Proxy| Compose
```

## Repository layout

```
gopod/
├── cmd/
│   └── gopod/                # unified server + CLI entrypoint
├── internal/
│   ├── actions/              # unified action / tool registry (MCP + CLI)
│   ├── activity/             # engine events
│   ├── audit/                # request audit trails
│   ├── auth/                 # sessions, scoped API tokens, RBAC, rate limiting
│   ├── cli/                  # HTTP API CLI client & profiles
│   ├── compose/              # Compose parsing & env interpolation
│   ├── credentials/          # deploy keys, PATs, registry auth
│   ├── db/                   # SQLite connection, migrations, seed
│   ├── deployer/             # deployment engine (image, compose, pod, quadlet, buildpacks)
│   ├── deploylog/            # streaming deployment log manager
│   ├── dns/                  # vendor-agnostic DNS provider integrations
│   ├── gc/                   # garbage collection preview & execution
│   ├── githubapp/            # GitHub App manifest & installation tokens
│   ├── ingress/              # Caddy route generation + reconciliation
│   ├── mcp/                  # Streamable HTTP MCP server (/api/mcp)
│   ├── notifications/        # Discord & Telegram alert channels
│   ├── podman/               # libpod REST client (containers, images, volumes, networks)
│   ├── projects/             # project CRUD & RBAC
│   ├── quadlet/              # Quadlet unit parser, validator & path helpers
│   ├── runtime/              # exec/streams, metrics, runtime inventory
│   ├── schedules/            # per-service cron job scheduler
│   ├── server/               # router, middleware, static SPA
│   ├── services/             # service CRUD, handlers, webhooks
│   ├── storage/              # volume snapshots, DB dumps, S3 & self-backups
│   ├── systemd/              # systemd user D-Bus & journal helpers
│   ├── templates/            # curated Compose catalog & external sources
│   └── updater/              # self-update executor (Quadlet, container, binary)
├── pkg/                      # reusable crypto & HTTP utilities
├── web/                      # SvelteKit 2 + Svelte 5 (runes), Tailwind 4, Bun (embedded via web/embed.go)
│   └── src/lib/components/   # UI primitives + GOPOD feature components
├── test/
│   ├── integration/          # API-level integration suite
│   ├── e2e/                  # end-to-end workload lifecycle suites
│   └── tools/                # helper binaries for testing
├── caddy/                    # Caddyfile template, TLS storage, access logs
├── deploy/                   # first-party Quadlet units for installing GOPOD itself
├── docs/                     # development and testing guides
├── scripts/                  # distro/SELinux-aware installer & helpers
├── go.mod                    # module github.com/ijon6k/gopod
├── Makefile                  # unified dev, build, lint, and test tasks
├── compose.yml               # production container definition
└── compose.dev.yml           # development stack (dashboard + Caddy)
```

## Security

Security reports should go through [SECURITY.md](SECURITY.md) — private advisories, coordinated disclosure, please do not open a public issue.

Where your data and credentials live:

- All application state is in a local SQLite file (`./data/gopod.db` by default).
- Git keys, PATs, and registry credentials are stored server-side and encrypted at rest.
- Runtime APIs enforce strict project/service scoping for non-admin users; host-level endpoints (images, networks, disk usage, control-plane containers) are admin-only.
- The server maintains a strict query-token policy: session tokens are accepted only from headers, except where a browser API cannot set headers (two SSE endpoints and the exec websocket).

### Host-side administrator password recovery

If an administrator is locked out, reset the password directly against the local SQLite database (no API token required; all active sessions are revoked immediately):

```bash
# Inside the GOPOD container (interactive hidden prompt)
podman exec -it gopod gopod reset-password --email admin@example.com

# Direct binary or generate a one-time random password
gopod reset-password --email admin@example.com --generate
```

## License

Copyright 2026 Ijon6k.

GoPod is licensed under the [GNU Affero General Public License v3.0](LICENSE) — SPDX identifier `AGPL-3.0-only`. The LICENSE file is a byte-identical copy of the official text published by GNU.

Releases prior to the AGPL-3.0 relicense were distributed under the MIT License ("Copyright (c) 2026 gopod contributors" — a single-author project). That grant remains in effect for those historical releases; this repository does not revoke previously-granted MIT permissions.

Official repository: https://github.com/ijon6k/gopod, maintained by Ijon6k. Forks must carry their own project identity and must not present modified builds as the official GoPod release.

GoPod serves users over a network. Operators running modified builds must offer every user of that deployment the Corresponding Source of their version, as required by AGPL-3.0 section 13. To make this practical, the server exposes `GET /api/about`, which reports the license identifier, the upstream source location, and the VCS revision of the running build.
