package deployer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase5_StaticBuildRejectsSymlinksAndEscapes(t *testing.T) {
	root := t.TempDir()
	secretFile := filepath.Join(t.TempDir(), "master.key")
	if err := os.WriteFile(secretFile, []byte("super-secret-key"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	pubDir := filepath.Join(root, "dist")
	if err := os.MkdirAll(pubDir, 0o755); err != nil {
		t.Fatalf("mkdir dist: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pubDir, "index.html"), []byte("<h1>ok</h1>"), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	if err := os.Symlink(secretFile, filepath.Join(pubDir, "leak.txt")); err != nil {
		t.Fatalf("symlink file: %v", err)
	}

	dst := t.TempDir()
	if err := copyDirContents(pubDir, dst); err == nil {
		t.Fatalf("expected copyDirContents to reject symlink in static publish directory")
	}

	escapeDir := filepath.Join(root, "escape-dist")
	if err := os.Symlink(filepath.Dir(secretFile), escapeDir); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}
	if _, err := resolvePublishDir(root, "escape-dist"); err == nil {
		t.Fatalf("expected resolvePublishDir to reject directory symlink escaping build context")
	}
}

func TestPhase5_PodMemberDirectivesEscapeAndKeepBindMountAnd0600(t *testing.T) {
	adv := &ServiceAdvancedConfig{}
	adv.Storage.Volumes = []VolumeMountConfig{
		{Source: "/data/postgres", Target: "/var/lib/postgresql/data"},
		{Source: "pg_data", Target: "/var/lib/pg2"},
	}
	member := Service{
		ID:        "svc-mem-1",
		ProjectID: "proj-1",
		Name:      "api",
		Image:     "postgres:16",
		EnvVars: []EnvVar{
			{Key: "API_SECRET", Value: "val\"with\nExecStart=/bin/evil"},
		},
		Advanced: adv,
	}

	extra := podMemberExtraDirectives(member)
	if strings.Contains(extra, "\nExecStart=") {
		t.Fatalf("env newline injected raw INI directive:\n%s", extra)
	}
	if !strings.Contains(extra, `Volume=/data/postgres:/var/lib/postgresql/data:Z`) {
		t.Fatalf("absolute host bind mount was mangled:\n%s", extra)
	}
	if !strings.Contains(extra, `Volume=pg_data:/var/lib/pg2:Z`) {
		t.Fatalf("named volume directive missing:\n%s", extra)
	}

	dataDir := t.TempDir()
	quadletDir := t.TempDir()
	t.Setenv("QUADLET_DIR", quadletDir)
	d := NewDeployer(nil, nil, nil, dataDir)
	pod := Service{ID: "svc-pod-0600", ProjectID: "proj-1", Name: "mypod", Type: "pod"}
	d.writePodQuadletArtifacts(context.Background(), pod, "pod_svc-pod-0600", []string{"8080:80"}, nil)

	unitPath := filepath.Join(quadletDir, "pod_svc-pod-0600.pod")
	info, err := os.Stat(unitPath)
	if err != nil {
		t.Fatalf("stat unit file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected pod quadlet artifact perm 0600, got %o", perm)
	}
}
