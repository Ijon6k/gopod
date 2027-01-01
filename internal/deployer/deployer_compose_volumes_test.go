package deployer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareComposeVolumes(t *testing.T) {
	t.Run("creates relative workspace directory safely", func(t *testing.T) {
		ws := t.TempDir()
		composeYAML := `
services:
  app:
    image: docker.io/library/nginx:alpine
    volumes:
      - ./data/uploads:/app/uploads
      - app_named:/var/lib/app
      - /mnt/media:/media:ro
`
		var logs []string
		err := prepareComposeVolumes(ws, composeYAML, func(s string) { logs = append(logs, s) })
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		info, statErr := os.Stat(filepath.Join(ws, "data", "uploads"))
		if statErr != nil || !info.IsDir() {
			t.Fatalf("expected ./data/uploads dir to be created, got err=%v", statErr)
		}
		if len(logs) != 1 || !strings.Contains(logs[0], "./data/uploads") {
			t.Fatalf("unexpected logs: %v", logs)
		}
		// Never auto-create named volume name as a host folder.
		if _, err := os.Stat(filepath.Join(ws, "app_named")); !os.IsNotExist(err) {
			t.Fatalf("named volume should not be created as workspace directory")
		}
	})

	t.Run("does not create directory for missing config file extension", func(t *testing.T) {
		ws := t.TempDir()
		composeYAML := `
services:
  web:
    image: docker.io/library/nginx:alpine
    volumes:
      - ./nginx.conf:/etc/nginx/nginx.conf:ro
`
		var logs []string
		if err := prepareComposeVolumes(ws, composeYAML, func(s string) { logs = append(logs, s) }); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, err := os.Stat(filepath.Join(ws, "nginx.conf")); !os.IsNotExist(err) {
			t.Fatalf("missing config file must not be created as a directory")
		}
		if len(logs) != 1 || !strings.Contains(logs[0], "skipping auto-mkdir") {
			t.Fatalf("expected warning log for missing config file, got %v", logs)
		}
	})

	t.Run("rejects path traversal escaping workspace", func(t *testing.T) {
		ws := t.TempDir()
		composeYAML := `
services:
  app:
    image: alpine
    volumes:
      - type: bind
        source: ../../outside
        target: /data
`
		err := prepareComposeVolumes(ws, composeYAML, nil)
		if err == nil || !strings.Contains(err.Error(), "escapes service workspace") {
			t.Fatalf("expected traversal rejection, got: %v", err)
		}
	})

	t.Run("accepts runtime sockets and warns on restricted host paths", func(t *testing.T) {
		ws := t.TempDir()
		socketYAML := "services:\n  app:\n    image: alpine\n    volumes:\n      - /var/run/docker.sock:/var/run/docker.sock\n"
		if err := prepareComposeVolumes(ws, socketYAML, nil); err != nil {
			t.Fatalf("expected runtime socket mount to be accepted, got: %v", err)
		}
		for _, spec := range []string{
			"/etc/shadow:/etc/shadow:ro",
			"/:/host",
			"/run/user/1000/custom:/custom",
		} {
			ws := t.TempDir()
			composeYAML := "services:\n  app:\n    image: alpine\n    volumes:\n      - " + spec + "\n"
			var logs []string
			if err := prepareComposeVolumes(ws, composeYAML, func(s string) { logs = append(logs, s) }); err != nil {
				t.Fatalf("expected host mount %q to be accepted with warning, got: %v", spec, err)
			}
			if len(logs) == 0 || !strings.Contains(strings.Join(logs, "\n"), "[WARN]") {
				t.Fatalf("expected warning log for mount %q, got: %v", spec, logs)
			}
		}
	})

	t.Run("rejects symlink inside workspace", func(t *testing.T) {
		ws := t.TempDir()
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(ws, "linkdir")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		composeYAML := `
services:
  app:
    image: alpine
    volumes:
      - ./linkdir/sub:/data
`
		if err := prepareComposeVolumes(ws, composeYAML, nil); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlink rejection, got: %v", err)
		}
	})

	t.Run("allows relative mounts inside control-plane data dir workspace but blocks escapes", func(t *testing.T) {
		dataDir := filepath.Join(t.TempDir(), "app", "data")
		t.Setenv("GOPOD_DATA_DIR", dataDir)
		ws := filepath.Join(dataDir, "compose", "codeva", "codeva-tes", ".clone-tmp")
		if err := os.MkdirAll(filepath.Join(ws, "infra", "postgres"), 0755); err != nil {
			t.Fatalf("mkdir ws: %v", err)
		}
		if err := os.WriteFile(filepath.Join(ws, "infra", "postgres", "init.sql"), []byte("SELECT 1;"), 0644); err != nil {
			t.Fatalf("write init.sql: %v", err)
		}
		okYAML := `
services:
  db:
    image: postgres:16
    volumes:
      - ./infra/postgres/init.sql:/docker-entrypoint-initdb.d/init.sql:ro
`
		if err := validateOrPrepareComposeVolumes(ws, okYAML, false, nil); err != nil {
			t.Fatalf("expected relative mount inside compose workspace under GOPOD_DATA_DIR to pass, got: %v", err)
		}
		badEscape := `
services:
  db:
    image: postgres:16
    volumes:
      - ../../../gopod.db:/evil.db:ro
`
		if err := validateOrPrepareComposeVolumes(ws, badEscape, false, nil); err == nil {
			t.Fatalf("expected traversal outside compose workspace to be rejected")
		}
		badAbs := "services:\n  db:\n    image: postgres:16\n    volumes:\n      - " + filepath.Join(dataDir, "gopod.db") + ":/evil.db:ro\n"
		var logs []string
		if err := validateOrPrepareComposeVolumes(ws, badAbs, false, func(s string) { logs = append(logs, s) }); err != nil {
			t.Fatalf("expected direct control-plane data dir mount to be accepted with warning, got: %v", err)
		}
		if len(logs) == 0 || !strings.Contains(strings.Join(logs, "\n"), "[WARN]") {
			t.Fatalf("expected warning log for control-plane mount, got: %v", logs)
		}
	})
}

func TestResolveHostComposeContent(t *testing.T) {
	t.Setenv("HOST_DATA_DIR", "/home/vps/gopod/data")
	composeYAML := `
services:
  memos:
    image: docker.io/neosmemo/memos:stable
    volumes:
      - ./memos-data:/var/opt/memos:Z
      - named_vol:/var/lib/other
      - /mnt/media:/media:ro
      - type: bind
        source: sub/uploads
        target: /uploads
`
	out := resolveHostComposeContent("/app/data", "/app/data/compose/proj1/svc1", composeYAML)
	if !strings.Contains(out, "/home/vps/gopod/data/compose/proj1/svc1/memos-data:/var/opt/memos:Z") {
		t.Fatalf("expected short relative mount rewritten to HOST_DATA_DIR, got:\n%s", out)
	}
	if !strings.Contains(out, "/home/vps/gopod/data/compose/proj1/svc1/sub/uploads") {
		t.Fatalf("expected long bind relative mount rewritten to HOST_DATA_DIR, got:\n%s", out)
	}
	if !strings.Contains(out, "named_vol:/var/lib/other") || !strings.Contains(out, "/mnt/media:/media:ro") {
		t.Fatalf("named and absolute host mounts must remain untouched, got:\n%s", out)
	}
}
