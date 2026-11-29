package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveBuildContextDir(t *testing.T) {
	tmp := t.TempDir()
	appDir := filepath.Join(tmp, "apps", "web")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}

	got, err := resolveBuildContextDir(tmp, "/")
	if err != nil || got != tmp {
		t.Fatalf("expected root tmpDir %q, got %q err=%v", tmp, got, err)
	}

	got, err = resolveBuildContextDir(tmp, "/apps/web")
	if err != nil || got != appDir {
		t.Fatalf("expected %q, got %q err=%v", appDir, got, err)
	}

	if _, err := resolveBuildContextDir(tmp, "../etc"); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	if _, err := resolveBuildContextDir(tmp, "missing/sub"); err == nil {
		t.Fatal("expected missing directory to fail")
	}
}

func TestResolvePublishDir(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "index.html"), []byte("<h1>hi</h1>"), 0644); err != nil {
		t.Fatal(err)
	}

	// Default "dist" falls back to root when index.html sits at root.
	got, err := resolvePublishDir(tmp, "dist")
	if err != nil || got != tmp {
		t.Fatalf("expected fallback to root %q, got %q err=%v", tmp, got, err)
	}

	if _, err := resolvePublishDir(tmp, "../../secret"); err == nil {
		t.Fatal("expected traversal publish dir to be rejected")
	}

	distDir := filepath.Join(tmp, "dist")
	if err := os.MkdirAll(distDir, 0755); err != nil {
		t.Fatal(err)
	}
	got, err = resolvePublishDir(tmp, "dist")
	if err != nil || !strings.HasSuffix(got, "/dist") {
		t.Fatalf("expected dist dir, got %q err=%v", got, err)
	}
}

