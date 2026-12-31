package cli_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/cli"
)

func TestCLIHelpConfigModeJSONAndExitCodes(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "gopod", "config.json")
	t.Setenv("GOPOD_CONFIG", cfgPath)
	t.Setenv("GOPOD_URL", "")
	t.Setenv("GOPOD_TOKEN", "")

	// 1. --help returns exit 0 and documents commands.
	var out, errOut bytes.Buffer
	if code := cli.Execute([]string{"--help"}, &out, &errOut); code != cli.ExitOK {
		t.Fatalf("--help exit=%d, want 0", code)
	}
	if !strings.Contains(out.String(), "projects") || !strings.Contains(out.String(), "--json") {
		t.Fatalf("unexpected help output: %s", out.String())
	}

	// 2. Unauthenticated call exits with ExitAuth (2).
	out.Reset()
	errOut.Reset()
	if code := cli.Execute([]string{"whoami"}, &out, &errOut); code != cli.ExitAuth {
		t.Fatalf("unauthenticated whoami exit=%d, want %d", code, cli.ExitAuth)
	}

	// Mock server.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gp_validtoken1234" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid token"})
			return
		}
		switch r.URL.Path {
		case "/api/auth/whoami":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"authType": "token",
				"user":     map[string]any{"name": "Admin", "email": "admin@example.com"},
				"token":    map[string]any{"name": "CLI", "prefix": "gp_valid", "preset": "observer"},
			})
		case "/api/actions/projects_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"projects": []map[string]any{{"id": "demo", "name": "Demo", "status": "healthy"}},
			})
		case "/api/actions/projects_create":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "demo", "name": "Demo", "description": "", "services": []any{},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 3. Invalid token returns exit code 2.
	out.Reset()
	errOut.Reset()
	if code := cli.Execute([]string{"login", "--url", srv.URL, "--token", "gp_badtoken"}, &out, &errOut); code != cli.ExitAuth {
		t.Fatalf("invalid login exit=%d, want %d (err=%s)", code, cli.ExitAuth, errOut.String())
	}

	// 4. Valid login writes config with mode 0600.
	out.Reset()
	errOut.Reset()
	if code := cli.Execute([]string{"login", "--url", srv.URL, "--token", "gp_validtoken1234"}, &out, &errOut); code != cli.ExitOK {
		t.Fatalf("valid login exit=%d, err=%s", code, errOut.String())
	}
	st, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := st.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected config mode 0600, got %#o", perm)
		}
	}

	// 5. --json projects list outputs valid JSON.
	out.Reset()
	errOut.Reset()
	if code := cli.Execute([]string{"--json", "projects", "list"}, &out, &errOut); code != cli.ExitOK {
		t.Fatalf("projects list --json exit=%d, err=%s", code, errOut.String())
	}
	var parsed map[string]any
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("expected valid JSON output, got %q: %v", out.String(), err)
	}
	if _, ok := parsed["projects"]; !ok {
		t.Fatalf("missing projects key in JSON: %v", parsed)
	}

	// 6. A single-resource response with an empty nested list prints the resource, not "(none)".
	out.Reset()
	errOut.Reset()
	if code := cli.Execute([]string{"projects", "create", "Demo"}, &out, &errOut); code != cli.ExitOK {
		t.Fatalf("projects create exit=%d, err=%s", code, errOut.String())
	}
	if strings.Contains(out.String(), "(none)") || !strings.Contains(out.String(), "demo") {
		t.Fatalf("expected project fields, got %q", out.String())
	}
}

func TestCLIDomainsUpdatePreservesExistingSettings(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "gopod", "config.json")
	t.Setenv("GOPOD_CONFIG", cfgPath)

	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/actions/domains_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"domains": []map[string]any{{
					"id": "dom-1", "projectId": "proj-1", "serviceId": "svc-1",
					"hostname": "old.example.com", "containerPort": 8081, "pathPrefix": "/api",
					"tls": false, "httpsRedirect": false, "websocket": true,
					"stripPathPrefix": true, "cors": true, "hsts": true,
					"basicAuth": true, "basicAuthUser": "admin", "targetContainer": "web",
				}},
			})
		case "/api/actions/domains_upsert":
			_ = json.NewDecoder(r.Body).Decode(&payload)
			_ = json.NewEncoder(w).Encode(payload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("GOPOD_URL", srv.URL)
	t.Setenv("GOPOD_TOKEN", "gp_testtoken")

	var out, errOut bytes.Buffer
	code := cli.Execute([]string{"domains", "update", "dom-1", "--project", "proj-1", "--service", "svc-1", "--hostname", "new.example.com"}, &out, &errOut)
	if code != cli.ExitOK {
		t.Fatalf("domains update exit=%d err=%s", code, errOut.String())
	}
	want := map[string]any{
		"hostname": "new.example.com", "containerPort": float64(8081), "pathPrefix": "/api",
		"tls": false, "httpsRedirect": false, "websocket": true,
		"stripPathPrefix": true, "cors": true, "hsts": true,
		"basicAuth": true, "basicAuthUser": "admin", "targetContainer": "web",
	}
	for k, v := range want {
		if payload[k] != v {
			t.Errorf("payload[%q] = %#v, want %#v", k, payload[k], v)
		}
	}
}

func TestCLIHumanOutputListEnvelopesAndNestedMaps(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "gopod", "config.json")
	t.Setenv("GOPOD_CONFIG", cfgPath)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/actions/runtime_inventory":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"name": "web-1", "status": "running"}}, "kind": "containers",
			})
		case "/api/actions/audit_query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entries": []map[string]any{{"id": "evt-1", "action": "login", "actor": "alex"}},
				"hasMore": false, "limit": 50, "offset": 0, "total": 1, "source": "audit",
			})
		case "/api/actions/domains_revalidate_dns":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"domain": map[string]any{"id": "dom-1", "hostname": "app.example.com", "dnsStatus": "valid"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("GOPOD_URL", srv.URL)
	t.Setenv("GOPOD_TOKEN", "gp_testtoken")

	cases := []struct {
		args []string
		want []string
		deny []string
	}{
		{[]string{"runtime", "containers"}, []string{"NAME", "web-1", "running"}, []string{"items"}},
		{[]string{"audit", "list"}, []string{"ID", "evt-1", "login", "alex"}, []string{"entries"}},
		{[]string{"domains", "revalidate"}, []string{`"hostname": "app.example.com"`, `"dnsStatus": "valid"`}, []string{"..."}},
	}
	for _, tc := range cases {
		var out, errOut bytes.Buffer
		if code := cli.Execute(tc.args, &out, &errOut); code != cli.ExitOK {
			t.Fatalf("%v exit=%d err=%s", tc.args, code, errOut.String())
		}
		for _, w := range tc.want {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%v output missing %q: %q", tc.args, w, out.String())
			}
		}
		for _, d := range tc.deny {
			if strings.Contains(out.String(), d) {
				t.Errorf("%v output unexpectedly contains %q: %q", tc.args, d, out.String())
			}
		}
	}
}
