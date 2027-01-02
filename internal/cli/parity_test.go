package cli_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/cli"
)

func runCLIWithRecorder(t *testing.T, args []string, outPayload *map[string]any, outAction *string) (int, string, string) {
	t.Helper()
	cfgPath := filepath.Join(t.TempDir(), "gopod", "config.json")
	t.Setenv("GOPOD_CONFIG", cfgPath)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/actions/") {
			*outAction = strings.TrimPrefix(r.URL.Path, "/api/actions/")
			_ = json.NewDecoder(r.Body).Decode(outPayload)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			return
		}
		switch r.URL.Path {
		case "/api/templates/preview":
			*outAction = "templates.preview"
			_ = json.NewDecoder(r.Body).Decode(outPayload)
			_ = json.NewEncoder(w).Encode(map[string]any{"compose": "services: {}", "warnings": []string{}})
		case "/api/audit-log":
			*outAction = "GET " + r.URL.RequestURI()
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}, "hasMore": false, "nextCursor": ""})
		case "/api/templates":
			*outAction = r.Method + " " + r.URL.RequestURI()
			_ = json.NewEncoder(w).Encode(map[string]any{"deleted": 1})
		case "/api/templates/restore-builtins":
			*outAction = r.Method + " " + r.URL.RequestURI()
			_ = json.NewEncoder(w).Encode(map[string]any{"restored": 52})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("GOPOD_URL", srv.URL)
	t.Setenv("GOPOD_TOKEN", "gp_testtoken")
	var out, errOut bytes.Buffer
	code := cli.Execute(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestCLINewCommandsMapToActions(t *testing.T) {
	tmp := t.TempDir()
	composePath := filepath.Join(tmp, "compose.yaml")
	if err := os.WriteFile(composePath, []byte("services:\n  web:\n    image: nginx:alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tokenPath := filepath.Join(tmp, "token.txt")
	if err := os.WriteFile(tokenPath, []byte("ghp_secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		args   []string
		action string
		check  func(t *testing.T, p map[string]any)
	}{
		{
			name: "projects update", args: []string{"projects", "update", "shop", "--name", "Shop", "--description", "web"},
			action: "projects_update",
			check: func(t *testing.T, p map[string]any) {
				if p["projectId"] != "shop" || p["name"] != "Shop" || p["description"] != "web" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "services create compose file", args: []string{"services", "create", "--project", "shop", "--name", "stack", "--type", "compose", "--compose-file", composePath},
			action: "services_create",
			check: func(t *testing.T, p map[string]any) {
				if p["composeYaml"] != "services:\n  web:\n    image: nginx:alpine\n" {
					t.Fatalf("composeYaml = %#v", p["composeYaml"])
				}
			},
		},
		{
			name: "services update flags", args: []string{"services", "update", "svc-1", "--image", "nginx:1", "--branch", "dev", "--auto-deploy=false", "--command", "serve"},
			action: "services_update",
			check: func(t *testing.T, p map[string]any) {
				if p["serviceId"] != "svc-1" || p["image"] != "nginx:1" || p["gitBranch"] != "dev" || p["command"] != "serve" || p["autoDeploy"] != false {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "services exec keeps command flags", args: []string{"services", "exec", "svc-1", "--container", "web", "--timeout", "25", "--", "ls", "-la", "/app"},
			action: "container_exec",
			check: func(t *testing.T, p map[string]any) {
				if p["serviceId"] != "svc-1" || p["containerId"] != "web" || p["timeoutSeconds"] != float64(25) {
					t.Fatalf("unexpected payload: %#v", p)
				}
				argv, _ := p["argv"].([]any)
				if len(argv) != 3 || argv[0] != "ls" || argv[1] != "-la" || argv[2] != "/app" {
					t.Fatalf("argv = %#v", p["argv"])
				}
			},
		},
		{
			name: "services validate", args: []string{"services", "validate", composePath, "--type", "compose"},
			action: "service_validate",
			check: func(t *testing.T, p map[string]any) {
				if p["type"] != "compose" || !strings.Contains(p["content"].(string), "nginx:alpine") {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "services diagnose", args: []string{"services", "diagnose", "svc-1"},
			action: "service_diagnose",
			check: func(t *testing.T, p map[string]any) {
				if p["serviceId"] != "svc-1" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "quadlet unit edit", args: []string{"quadlet", "unit", "svc-1", "app.container", "--file", composePath},
			action: "quadlet_unit_edit",
			check: func(t *testing.T, p map[string]any) {
				if p["serviceId"] != "svc-1" || p["unitName"] != "app.container" || p["action"] != "upsert" || !strings.Contains(p["content"].(string), "nginx:alpine") {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "backup destination create", args: []string{"backups", "destinations", "create", "--name", "S3", "--endpoint", "https://s3.example.com", "--bucket", "b", "--access-key", "ak", "--secret-key", "sk", "--path-style"},
			action: "backup_destinations",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "create" || p["endpoint"] != "https://s3.example.com" || p["forcePathStyle"] != true || p["bucket"] != "b" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "backup schedule create", args: []string{"backups", "schedules", "create", "--project", "shop", "--volume", "shop_data", "--cron", "0 2 * * *", "--destination", "dest-1", "--retention", "3"},
			action: "backup_schedules",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "create" || p["volumeName"] != "shop_data" || p["cron"] != "0 2 * * *" || p["retentionCount"] != float64(3) || p["enabled"] != true {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "backup verify", args: []string{"backups", "verify", "snap-1"},
			action: "backup_verify",
			check: func(t *testing.T, p map[string]any) {
				if p["snapshotId"] != "snap-1" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "db dump", args: []string{"backups", "db", "dump", "--project", "shop", "--service", "svc-db", "--engine", "postgres", "--database", "app", "--username", "app", "--password", "pw"},
			action: "db_backup_restore",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "dump" || p["engine"] != "postgres" || p["database"] != "app" || p["password"] != "pw" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "runtime action", args: []string{"runtime", "remove", "volumes", "old_data", "--force"},
			action: "runtime_action",
			check: func(t *testing.T, p map[string]any) {
				if p["kind"] != "volume" || p["id"] != "old_data" || p["action"] != "remove" || p["force"] != true {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "monitoring summary", args: []string{"monitoring", "summary", "--scope", "service", "--target", "svc-1", "--range", "24h"},
			action: "monitoring_summary",
			check: func(t *testing.T, p map[string]any) {
				if p["scope"] != "service" || p["targetId"] != "svc-1" || p["range"] != "24h" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "caddy set custom", args: []string{"caddy", "set-custom", "--file", composePath},
			action: "caddy_config",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "set_custom" || !strings.Contains(p["customCaddyfile"].(string), "nginx:alpine") {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "credentials create token file", args: []string{"credentials", "create", "gitToken", "--name", "gh", "--provider", "github", "--username", "bot", "--token-file", tokenPath},
			action: "credentials_manage",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "create" || p["kind"] != "gitToken" || p["token"] != "ghp_secret" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "domains uptime", args: []string{"domains", "uptime", "dom-1"},
			action: "uptime_status",
			check: func(t *testing.T, p map[string]any) {
				if p["domainId"] != "dom-1" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "notifications test", args: []string{"notifications", "test", "chan-1"},
			action: "notifications_manage",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "test" || p["channelId"] != "chan-1" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "notifications create webhook", args: []string{"notifications", "create", "--name", "ops-hook", "--provider", "webhook", "--webhook-url", "https://hooks.example.com/gopod", "--events", "uptime.down,uptime.recovered"},
			action: "notifications_manage",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "create" || p["provider"] != "webhook" || p["name"] != "ops-hook" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "mfa reset", args: []string{"mfa", "reset", "usr_1"},
			action: "auth_mfa_manage",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "admin_disable" || p["userId"] != "usr_1" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "pod attach", args: []string{"pod", "attach", "svc-1", "--pod", "mypod", "--ports", "8080:80,8443:443"},
			action: "pod_membership",
			check: func(t *testing.T, p map[string]any) {
				if p["action"] != "attach" || p["podName"] != "mypod" || len(p["ports"].([]any)) != 2 {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "repo file", args: []string{"repo", "file", "acme", "infra", "compose.yaml", "--ref", "main"},
			action: "repo_read",
			check: func(t *testing.T, p map[string]any) {
				if p["mode"] != "file" || p["owner"] != "acme" || p["repo"] != "infra" || p["path"] != "compose.yaml" || p["ref"] != "main" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
		{
			name: "audit list filters", args: []string{"audit", "list", "--actor", "alex", "--action", "login", "--status", "denied", "--from", "2026-01-01"},
			action: "audit_query",
			check: func(t *testing.T, p map[string]any) {
				if p["actor"] != "alex" || p["action"] != "login" || p["status"] != "denied" || p["source"] != "audit" {
					t.Fatalf("unexpected payload: %#v", p)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var payload map[string]any
			var action string
			code, out, errOut := runCLIWithRecorder(t, tc.args, &payload, &action)
			if code != cli.ExitOK {
				t.Fatalf("exit=%d out=%s err=%s", code, out, errOut)
			}
			if action != tc.action {
				t.Fatalf("action = %q, want %q", action, tc.action)
			}
			tc.check(t, payload)
		})
	}
}

func TestCLITemplatePreviewAndAuditTrailREST(t *testing.T) {
	var payload map[string]any
	var action string
	code, _, errOut := runCLIWithRecorder(t, []string{"templates", "preview", "builtin-uptime-kuma", "--env", "TZ=UTC", "--env", "PORT=3001"}, &payload, &action)
	if code != cli.ExitOK || action != "templates.preview" {
		t.Fatalf("preview exit=%d action=%q err=%s", code, action, errOut)
	}
	env, _ := payload["env"].(map[string]any)
	if payload["templateId"] != "builtin-uptime-kuma" || env["TZ"] != "UTC" || env["PORT"] != "3001" {
		t.Fatalf("unexpected preview payload: %#v", payload)
	}

	payload = map[string]any{}
	action = ""
	code, _, errOut = runCLIWithRecorder(t, []string{"audit", "trail", "--source", "mcp", "--actor", "alex", "--limit", "25", "--cursor", "abc"}, &payload, &action)
	if code != cli.ExitOK {
		t.Fatalf("trail exit=%d err=%s", code, errOut)
	}
	for _, part := range []string{"/api/audit-log?", "source=mcp", "actor=alex", "limit=25", "cursor=abc"} {
		if !strings.Contains(action, part) {
			t.Fatalf("trail request %q missing %q", action, part)
		}
	}
}

func TestCLITemplatesTrafficOverviewAndBatch(t *testing.T) {
	var payload map[string]any
	var action string

	code, _, errOut := runCLIWithRecorder(t, []string{"templates", "deploy", "tpl-1", "--project", "proj-1", "--name", "web", "--env", "PORT=8080", "--no-deploy"}, &payload, &action)
	if code != cli.ExitOK || action != "templates_manage" || payload["action"] != "deploy" || payload["deployNow"] != false {
		t.Fatalf("templates deploy code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	action = ""
	code, _, errOut = runCLIWithRecorder(t, []string{"templates", "clear-builtins"}, &payload, &action)
	if code != cli.ExitOK || action != "DELETE /api/templates?source=builtin" {
		t.Fatalf("clear-builtins code=%d action=%q err=%s", code, action, errOut)
	}

	action = ""
	code, _, errOut = runCLIWithRecorder(t, []string{"templates", "delete-origin", "my-feed"}, &payload, &action)
	if code != cli.ExitOK || action != "DELETE /api/templates?origin=my-feed" {
		t.Fatalf("delete-origin code=%d action=%q err=%s", code, action, errOut)
	}

	action = ""
	code, _, errOut = runCLIWithRecorder(t, []string{"templates", "restore-builtins"}, &payload, &action)
	if code != cli.ExitOK || action != "POST /api/templates/restore-builtins" {
		t.Fatalf("restore-builtins code=%d action=%q err=%s", code, action, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"traffic", "--host", "app.example.com", "--status", "5xx", "--range", "1h", "--limit", "10"}, &payload, &action)
	if code != cli.ExitOK || action != "traffic_summary" || payload["statusGroup"] != "5xx" {
		t.Fatalf("traffic code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"overview"}, &payload, &action)
	if code != cli.ExitOK || action != "cluster_overview" {
		t.Fatalf("overview code=%d action=%q err=%s", code, action, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"batch", "inspect", "--services", "s1,s2", "--include", "status,logs", "--tail", "20"}, &payload, &action)
	if code != cli.ExitOK || action != "batch_service_inspect" {
		t.Fatalf("batch inspect code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"batch", "lifecycle", "restart", "--project", "proj-1", "--dry-run"}, &payload, &action)
	if code != cli.ExitOK || action != "batch_service_lifecycle" || payload["dryRun"] != true {
		t.Fatalf("batch lifecycle code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"projects", "env", "get", "proj-1"}, &payload, &action)
	if code != cli.ExitOK || action != "projects_env_get" || payload["projectId"] != "proj-1" {
		t.Fatalf("projects env get code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"projects", "env", "set", "proj-1", "APP_ENV=prod", "PORT=3000"}, &payload, &action)
	if code != cli.ExitOK || action != "projects_env_set" || payload["projectId"] != "proj-1" || !strings.Contains(payload["envRaw"].(string), "APP_ENV=prod") {
		t.Fatalf("projects env set code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"backups", "recovery-key", "status"}, &payload, &action)
	if code != cli.ExitOK || action != "system_backup_recovery_key" || payload["action"] != "status" {
		t.Fatalf("backups recovery-key status code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"backups", "recovery-key", "test-decrypt", "sys-1", "--secret", "GOPOD-RK-SECRET-V1:abc"}, &payload, &action)
	if code != cli.ExitOK || action != "system_backup_recovery_key" || payload["action"] != "test_decrypt" || payload["snapshotId"] != "sys-1" {
		t.Fatalf("backups recovery-key test-decrypt code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"services", "clone", "svc-1", "--name", "svc-staging", "--project", "proj-2", "--no-env"}, &payload, &action)
	if code != cli.ExitOK || action != "services_clone" || payload["serviceId"] != "svc-1" || payload["name"] != "svc-staging" || payload["targetProjectId"] != "proj-2" || payload["copyEnv"] != false {
		t.Fatalf("services clone code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"dns", "list"}, &payload, &action)
	if code != cli.ExitOK || action != "dns_providers_manage" || payload["action"] != "list" {
		t.Fatalf("dns list code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"dns", "test", "dns-1"}, &payload, &action)
	if code != cli.ExitOK || action != "dns_providers_manage" || payload["action"] != "test" || payload["id"] != "dns-1" {
		t.Fatalf("dns test code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"domains", "delete", "dom-1", "--delete-dns"}, &payload, &action)
	if code != cli.ExitOK || action != "domains_delete" || payload["domainId"] != "dom-1" || payload["deleteDnsRecord"] != true {
		t.Fatalf("domains delete --delete-dns code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"domains", "maintenance", "dom-1", "--enable"}, &payload, &action)
	if code != cli.ExitOK || action != "domains_maintenance" || payload["domainId"] != "dom-1" || payload["enabled"] != true {
		t.Fatalf("domains maintenance --enable code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"git-providers", "repos", "git-1", "--query", "api"}, &payload, &action)
	if code != cli.ExitOK || action != "git_providers_browse" || payload["action"] != "repos" || payload["credentialId"] != "git-1" || payload["query"] != "api" {
		t.Fatalf("git-providers repos code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"services", "schedules", "create", "svc-1", "--name", "nightly", "--cron", "0 3 * * *", "--", "echo", "ok"}, &payload, &action)
	if code != cli.ExitOK || action != "services_schedules" || payload["action"] != "create" || payload["serviceId"] != "svc-1" || payload["name"] != "nightly" || payload["cron"] != "0 3 * * *" {
		t.Fatalf("services schedules create code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"runtime", "network", "create", "app-net", "--internal", "--subnet", "10.89.9.0/24"}, &payload, &action)
	if code != cli.ExitOK || action != "runtime_action" || payload["kind"] != "network" || payload["action"] != "create" || payload["id"] != "app-net" || payload["internal"] != true || payload["subnet"] != "10.89.9.0/24" {
		t.Fatalf("runtime network create code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"runtime", "network", "connect", "app-net", "--container", "api-1"}, &payload, &action)
	if code != cli.ExitOK || action != "runtime_action" || payload["kind"] != "network" || payload["action"] != "connect" || payload["id"] != "app-net" || payload["container"] != "api-1" {
		t.Fatalf("runtime network connect code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}

	payload = map[string]any{}
	code, _, errOut = runCLIWithRecorder(t, []string{"invite", "create", "dev@example.com", "--role", "member", "--hours", "48"}, &payload, &action)
	if code != cli.ExitOK || action != "auth_invitations_manage" || payload["action"] != "create" || payload["email"] != "dev@example.com" || payload["role"] != "member" || payload["expiresInHours"] != float64(48) {
		t.Fatalf("invite create code=%d action=%q payload=%#v err=%s", code, action, payload, errOut)
	}
}
