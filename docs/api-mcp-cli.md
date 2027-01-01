# Scoped API Tokens, MCP Server, and CLI Guide

GOPOD follows a **single-core, multi-client** architecture: the Web UI, CLI, and MCP server all execute against the same HTTP(S) control plane, domain services, RBAC rules, secret redaction, and audit log.

## 1. Scoped API Tokens

Manage tokens in **Settings → API Tokens & MCP**.

- Tokens use the `gp_` prefix and are stored at rest as **SHA-256 hex hashes** (`api_tokens.token_hash`). The plaintext secret is displayed once at creation.
- **Presets** (templates for the 12 fine-grained capabilities):
  - **Observer**: read-only (`canViewMonitoring`, `canViewActivity`, `canAccessRuntime`). Lists projects, services, deployments, domains, redacted logs, metrics, runtime inventory, credentials metadata, and audit logs.
  - **Operator**: Observer + `canDeployServices`, `canControlRuntime`, `canManageDomains`, `canManageBackups`. Can deploy, start/stop/restart/rollback, edit env vars, manage quadlets/pods, routes, and backups — **no project/service deletion and no secret reveal**.
  - **Sysadmin**: Full management permissions, with **`canRevealSecrets` OFF by default** (must be explicitly enabled).
- **Project Scope**: optionally restrict a token to one or more project IDs.
- **Live Mode Switching**: change a token's preset or permissions from the table without rotating or re-pasting the token. Changes apply on the next request.
- **Token Management Isolation**: API tokens cannot create, update, or revoke other API tokens (`/api/auth/tokens` requires a browser session).

## 2. MCP Server (Streamable HTTP)

GOPOD exposes a single stateless Streamable HTTP MCP endpoint at:

```text
POST https://<your-gopod-host>/api/mcp
Authorization: Bearer gp_...
```

- **Dynamic Tool Filtering**: `tools/list` only returns tools permitted by the active token. An `Observer` token never sees mutating or destructive tools, and `env_reveal` is hidden unless `canRevealSecrets` is checked.
- **No Arbitrary Shell Tool**: there is no `exec_bash` or arbitrary host shell tool. Controlled container command execution is available only through `container_exec`, gated by the opt-in `canExecContainers` permission (OFF by default for every preset, admin accounts, and sysadmin tokens).
- **Container Exec Security Model**: `container_exec` accepts an `argv` array (never a shell string), runs non-interactively with a 15–30 second timeout, enforces project scope, rejects control-plane (`gopod`, `gopod-caddy`, `gopod-infra`, `gopod-server`) and unlabeled containers, caps stdout/stderr at 24 KB per stream, redacts secret values from the command/output, and records a full audit entry with container, exit code, redacted command, and caller IP.
- **Client Tracking**: `clientInfo.name` and `clientInfo.version` from the MCP `initialize` handshake are stored on the token so you can see which IDE or AI assistant is connected.
- **Rate Limiting**: per-token request throttling protects the control plane.

### Client Configuration Examples

**Claude Code** (`~/.claude.json` or `.mcp.json`):

```json
{
  "mcpServers": {
    "gopod": {
      "type": "http",
      "url": "https://gopod.example.com/api/mcp",
      "headers": {
        "Authorization": "Bearer gp_YOUR_SCOPED_TOKEN"
      }
    }
  }
}
```

**Cursor** (`.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "gopod": {
      "url": "https://gopod.example.com/api/mcp",
      "headers": {
        "Authorization": "Bearer gp_YOUR_SCOPED_TOKEN"
      }
    }
  }
}
```

**Antigravity**:

```json
{
  "mcpServers": {
    "gopod": {
      "serverUrl": "https://gopod.example.com/api/mcp",
      "headers": {
        "Authorization": "Bearer gp_YOUR_SCOPED_TOKEN"
      }
    }
  }
}
```

### Transport Security (HTTP vs HTTPS)

- Plain HTTP is permitted for `localhost` and trusted private LAN testing.
- For any remote VPS or untrusted network, always front GOPOD with **HTTPS** (Caddy automatic TLS, Cloudflare Tunnel, or Tailscale) so `Authorization: Bearer gp_...` headers are encrypted in transit.

### Available MCP Tools (44 Total)

Tool counts are computed dynamically from the action registry and exposed by `GET /api/auth/tool-counts` (session-auth only) for the settings UI. Sysadmin tokens expose **42** tools by default: `env_reveal` stays hidden unless `canRevealSecrets` is explicitly enabled, and `container_exec` stays hidden unless `canExecContainers` is explicitly enabled in Custom permissions. Observer preset exposes 17 read-only tools; Operator preset exposes 30 tools.

- **Projects (5)**: `projects_list`, `projects_get`, `projects_create`, `projects_update`, `projects_delete`
- **Services & Deployments (11)**: `services_list`, `services_get`, `services_create`, `services_update`, `services_delete`, `services_lifecycle`, `deployments_list`, `deployment_logs`, `service_logs`, `service_diagnose`, `service_validate`
  - `services_create` / `services_update` accept GitHub App sources (`githubAppId`, `githubOwner`, `githubRepo`, `branch`, `composePath`) for private repositories; GitHub App sources normalize to `sourceType: "git"` and preserve `source`/`gitRepo` compatibility.
  - `services_get` / `services_update` include webhook status and `webhookUrl` metadata plus the `autoDeploy` toggle.
  - `services_lifecycle(action="deploy")` accepts an optional `ref` branch/tag/commit override for Git-backed services.
  - `service_diagnose` is read-only and returns status, latest deployment error and log tail, brief container logs, domain/DNS status, and `gopod-net` connectivity.
- **Environment & Secrets (3)**: `env_list`, `env_set`, `env_reveal` (requires `canRevealSecrets`)
  - `env_list(format="file")` returns the full `.env` content with comments, blank lines, and ordering preserved while masking secret values as `••••••`.
  - `env_set(rawContent, dryRun)` stores raw `.env` text (runtime still extracts `KEY=VALUE` pairs, validates malformed lines, and marks secret-looking keys). `dryRun: true` returns the added/changed/removed key diff without saving. Deploys validate Compose `${VAR:?...}` requirements before rollout.
- **Quadlet & Pods (4)**: `quadlet_preview_validate`, `quadlet_lifecycle`, `quadlet_unit_edit`, `pod_membership`
- **Domains & Ingress (5)**: `domains_list`, `domains_upsert`, `domains_delete`, `domains_revalidate_dns`, `caddy_config`
- **Runtime & Monitoring (4)**: `runtime_inventory`, `runtime_action`, `monitoring_summary`, `container_exec` (requires explicit `canExecContainers`)
- **Notifications (1)**: `notifications_manage` (`list` channels or `test` a channel; requires `canManageBackups`, blocked for project-scoped tokens)
- **Backups, DR & Storage (7)**: `backups_manage`, `backup_verify`, `backup_destinations`, `backup_schedules`, `db_backup_restore`, `storage_gc`, `system_health`
- **Repository Source (1)**: `repo_read` (read-only GitHub App `apps`/`repos`/`branches`/`compose`/`tree`/`file` discovery)
- **Credentials & Audit (3)**: `credentials_list`, `credentials_manage`, `audit_query` (supports action/actor/status/time filters and offset pagination)

## 3. Single-Binary CLI (`gopod`)

The same `gopod` binary runs both the control-plane server and the HTTP API client:

- `gopod` or `gopod serve [flags]` starts the server.
- `gopod <command> [args] [flags]` calls a GOPOD server over HTTP(S).

Download cross-platform binaries (`linux/amd64`, `linux/arm64`, `darwin/arm64`, `windows/amd64`) from GitHub Releases.

### Authentication & Profiles

Credentials are saved in `~/.config/gopod/config.json` with `0600` permissions (override path with `GOPOD_CONFIG` or `XDG_CONFIG_HOME`). Environment variables `GOPOD_URL`, `GOPOD_TOKEN`, and `GOPOD_PROFILE` override saved profiles.

```bash
gopod login --url https://gopod.example.com --token gp_YOUR_TOKEN
gopod login --url http://127.0.0.1:8085 --token gp_LAB_TOKEN --profile lab
gopod whoami
gopod logout --profile lab
```

### Global Flags & Exit Codes

- `--url <url>` — server URL (`GOPOD_URL`)
- `--token <gp_...>` — scoped API token (`GOPOD_TOKEN`)
- `--profile <name>` — named server profile (`GOPOD_PROFILE`)
- `--json` — machine-readable JSON output
- `-h`, `--help` — command help with examples
- Exit codes: `0` success, `1` error, `2` authentication or permission failure

### Command Reference

```bash
# Health & identity
gopod status
gopod whoami

# Projects
gopod projects list
gopod projects get <projectId>
gopod projects create "Web Shop" --id shop
gopod projects delete <projectId>

# Services & lifecycle
gopod services list [--project <id>]
gopod services get <serviceId>
gopod services create --project <id> --name web --type application --image nginx:alpine --port 80
gopod services update <serviceId> --image nginx:1.27-alpine
gopod services deploy|start|stop|restart|cancel <serviceId>
gopod services rollback <serviceId> --deployment <deploymentId>
gopod services delete <serviceId> [--volumes]

# Deployments & logs
gopod deployments list <serviceId>
gopod deployments logs <deploymentId>
gopod logs <serviceId> [--tail 200] [--journal] [--follow]

# Environment variables (write-only secrets by default)
gopod env list <serviceId>
gopod env set <serviceId> KEY=VALUE [--secret]
gopod env remove <serviceId> KEY
gopod env reveal <serviceId> [KEY...]

# Quadlet
gopod quadlet status|preview|promote|demote <serviceId>
gopod quadlet validate ./app.container
gopod quadlet reload

# Domains, backups, GC, runtime, audit
gopod domains list|add|update|delete|revalidate ...
gopod backups list|create|delete|restore ...
gopod gc preview|run [--volumes]
gopod runtime containers|images|volumes|networks|pods|quadlets
gopod audit list [--activity] [--category security] [--limit 50]
```

## 4. Coexistence with Server Wrapper (`/usr/local/bin/gopod`)

On hosts installed via `scripts/install.sh`, `/usr/local/bin/gopod` preserves all host-operations shortcuts (`gopod ps`, `gopod status`, `gopod logs`, `gopod restart`, `gopod update`, `gopod doctor`, `gopod units`, `gopod caddy`).

API subcommands (`login`, `logout`, `whoami`, `projects`, `services`, `deployments`, `env`, `quadlet`, `domains`, `backups`, `gc`, `runtime`, `audit`, `actions`) are automatically forwarded to the Go client binary. To invoke the API variants of `status` or `logs` on the host, prefix with `api`:

```bash
gopod api status
gopod api logs <serviceId> --tail 100
```
