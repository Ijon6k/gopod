# GOPOD Template Catalog & Schema

This directory holds the single source of truth for GOPOD's optional built-in template catalog (`catalog.json`). It is embedded into the binary via `embed.go` so there is no duplicate copy inside `internal/`.

The built-in catalog is **optional**: administrators can delete individual built-in templates, clear the entire built-in catalog from **Templates → Manage sources**, import third-party JSON collections side-by-side, or explicitly restore the built-in catalog at any time.

---

## Supported JSON Formats

GOPOD's URL importer (`POST /api/templates/import-url`) and file uploader accept:

1. **Single template object**: `{ "name": "...", "compose": "..." }`
2. **Array of templates**: `[ { ... }, { ... } ]`
3. **Wrapped catalog object**: `{ "templates": [ { ... }, { ... } ] }` (including Portainer v2/v3 catalogs)

Each imported collection is stored under its **Origin** label so multiple sources coexist cleanly without overwriting one another.

---

## Template Object Schema

```json
{
  "name": "My App",
  "description": "Short summary shown on the template card.",
  "category": "Development",
  "origin": "My Collection",
  "iconUrl": "https://cdn.example.com/my-app.svg",
  "tags": ["web", "utility"],
  "version": "1.0.0",
  "compose": "services:\n  app:\n    image: docker.io/library/nginx:alpine\n    restart: unless-stopped\n    ports:\n      - \"${APP_PORT:-8085}:80\"\n",
  "env": [
    {
      "key": "APP_PORT",
      "label": "Host port",
      "description": "External port mapped to container port 80.",
      "default": "8085",
      "placeholder": "8085",
      "required": false,
      "secret": false
    }
  ],
  "notes": "Post-deploy setup instructions displayed in the deploy modal."
}
```

### Supported Field Aliases

| Field | Accepted Aliases | Notes |
| --- | --- | --- |
| `name` | `title` | Required |
| `description` | `summary`, `note` | Optional |
| `compose` | `composeYaml`, `compose_yaml`, `yaml` | Required for native GOPOD entries |
| `iconUrl` | `icon_url`, `logo`, `logoUrl` | Must be `https://...` or root-relative `/template-icons/...` |
| `icon` | `iconName` | Fallback icon key |
| `origin` | `collection`, `sourceName` | Defaults to the import hostname or `"Custom"` |
| `category` | `category`, `categories[]` | One of: `Monitoring`, `Media`, `Networking`, `Database`, `Productivity`, `Development`, `AI`, `Security`, `Automation`, `Gaming`, `Other` (auto-inferred when omitted) |
| `env` | `env[]` or `env{}` map | Array supports `key`/`name`/`variable`, `label`/`title`, `description`/`desc`/`help`, `default`/`defaultValue`/`value`, `placeholder`, `required`, `secret` |

---

## Portainer v2 / v3 Auto-Conversion

When importing a Portainer v2/v3 JSON catalog (`{ "version": "2"|"3", "templates": [...] }`):

- **`type: 1` (Container)** entries with `image` are automatically converted into clean Compose YAML, mapping `name`, `image`, `restart_policy`, `ports`, `volumes` (`container` + `bind`), `command`, and `env` (`name`, `label`, `default`, `description`).
- **`type: 2` / `type: 3` (Stack / Compose)** entries that include inline `compose` are imported directly. Entries that only reference an external repository without inline Compose YAML are gracefully skipped and reported in the import summary (`skipped` count).
- Catalogs larger than **100** templates import the first **100** valid entries and report the remaining count under `truncated`.

---

## Rootless Podman Normalization Notes

Before creating a service from any template, GOPOD runs the Podman normalizer:

- Strips obsolete top-level `version:` keys.
- Rewrites `/var/run/docker.sock` mounts to the active rootless Podman socket (`/run/user/$UID/podman/podman.sock`).
- Flags privileged ports below `1024` and warns about sensitive host mounts.
- Validates required environment variables before creating the service.

---

## Managing the Built-In Catalog

- **Edit `catalog.json`**: Add, modify, or remove objects and rebuild GOPOD.
- **Delete individually**: Click the trash icon on any card/row (requires Administrator role for built-in entries).
- **Clear all built-ins**: Open **Templates → Manage sources → Clear built-in catalog**. Deleted built-ins stay deleted across server restarts.
- **Restore built-ins**: Open **Templates → Manage sources → Restore built-in catalog** to re-insert missing built-in entries without affecting custom or imported collections.
