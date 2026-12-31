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
