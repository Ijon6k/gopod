package quadlet

import (
	"path/filepath"
	"testing"
)

func TestDirAndResolveDirs(t *testing.T) {
	customDir := t.TempDir()
	t.Setenv("QUADLET_DIR", customDir)
	t.Setenv("QUADLET_HOST_DIR", "")

	if got := Dir(); got != customDir {
		t.Fatalf("Dir() = %q, want %q", got, customDir)
	}
	sysDir, hostDir := ResolveDirs()
	if sysDir != customDir || hostDir != customDir {
		t.Fatalf("ResolveDirs() = (%q, %q), want (%q, %q)", sysDir, hostDir, customDir, customDir)
	}

	t.Setenv("QUADLET_HOST_DIR", "/home/alice/.config/containers/systemd")
	if got := HostDir(); got != "/home/alice/.config/containers/systemd" {
		t.Fatalf("HostDir() = %q, want /home/alice/.config/containers/systemd", got)
	}
	if got := EnvFilePath("my-app"); got != "/home/alice/.config/containers/systemd/my-app.env" {
		t.Fatalf("EnvFilePath(my-app) = %q", got)
	}
	if got := EnvFilePath(""); got != "" {
		t.Fatalf("EnvFilePath(\"\") = %q, want empty", got)
	}
}

func TestDirFallsBackToUserHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("QUADLET_DIR", "")

	want := filepath.Join(home, ".config", "containers", "systemd")
	if got := Dir(); got != want {
		t.Fatalf("Dir() = %q, want %q", got, want)
	}
}
