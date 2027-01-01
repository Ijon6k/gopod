package podman

import (
	"testing"
)

func TestValidateRunVolumeSpec(t *testing.T) {
	valid := []string{
		"mydata:/data",
		"mydata:/data:ro",
		"/srv/app/uploads:/app/uploads:Z",
		"/srv/db:/app/db",
		"./data:/app/data",
		"../shared:/app/shared:ro",
		"/var/lib/other/pgdata:/var/lib/postgresql/data:Z,rslave",
		// Runtime sockets are permitted for trusted power-user workloads.
		"/run/user/1000/podman/podman.sock:/run/podman/podman.sock",
		"/tmp/XDG/podman/podman.sock:/run/podman/podman.sock",
		"/var/run/docker.sock:/var/run/docker.sock",
		"/tmp/storage/docker.sock:/c/docker.sock",
		"/run/containerd/containerd.sock:/x",
		"/some/dir/containerd-containerd.sock:/x",
		"/tmp/probe.podman.sock:/x",
		// Host system paths are allowed with a warning (no rejection).
		"/proc:/host/proc",
		"/proc/kcore:/x",
		"/sys:/host/sys",
		"/sys/kernel:/x:ro",
		"/dev:/tmp/dev",
		"/dev/input:/x",
		"/boot:/host/boot",
		"/run/host:/x",
		"/var/run:/x",
		"/:/host",
		"/etc:/app/etc",
		"/etc/shadow:/app/shadow:ro",
		"/root:/app/root",
		"~/.ssh:/app/ssh",
	}
	for _, in := range valid {
		if err := ValidateRunVolumeSpec(in); err != nil {
			t.Errorf("ValidateRunVolumeSpec(%q) unexpectedly rejected: %v", in, err)
		}
	}

	invalid := []string{
		// Malformed.
		"",
		"   ",
		"/only-source",
		// Newline injection.
		"/tmp/nul\n/var/run:/x",
		// Colon injection in source.
		"/srv/app:evil:/app/data",
	}
	for _, in := range invalid {
		if err := ValidateRunVolumeSpec(in); err == nil {
			t.Errorf("ValidateRunVolumeSpec(%q) unexpectedly accepted", in)
		}
	}
}

func TestValidateVolumeSource(t *testing.T) {
	if err := ValidateVolumeSource("/procinfo/data"); err != nil {
		t.Errorf("adjacent-name path /procinfo unexpectedly rejected: %v", err)
	}
	if err := ValidateVolumeSource("/rundeck/jobs"); err != nil {
		t.Errorf("adjacent-name path /rundeck unexpectedly rejected: %v", err)
	}
	if err := ValidateVolumeSource("/var/www/html"); err != nil {
		t.Errorf("ordinary path /var/www/html unexpectedly rejected: %v", err)
	}
	// Control-plane paths are allowed with a non-blocking warning.
	for _, warned := range []string{
		"/app/data",
		"/app/data/gopod.db",
		"/home/user/.local/share/gopod",
		"/home/user/.local/share/gopod/keys",
		"/home/user/.config/containers/systemd",
		"/home/user/.config/gopod/caddy",
	} {
		if err := ValidateVolumeSource(warned); err != nil {
			t.Errorf("control-plane path %q unexpectedly rejected: %v", warned, err)
		}
		if VolumeSourceWarning(warned) == "" {
			t.Errorf("control-plane path %q should produce a warning", warned)
		}
	}
}

func TestValidateVolumeSourceAllowsRuntimeSockets(t *testing.T) {
	for _, socket := range []string{"/run/user/1000/podman/podman.sock", "/var/run/docker.sock", "/tmp/probe.podman.sock"} {
		if err := ValidateVolumeSource(socket); err != nil {
			t.Fatalf("runtime socket %q should be allowed, got: %v", socket, err)
		}
	}
}

func TestVolumeSourceWarningForSystemPaths(t *testing.T) {
	for _, path := range []string{"/etc/shadow", "/proc/kcore", "/run/user/1000/podman/podman.sock", "/", "~/secret"} {
		if warn := VolumeSourceWarning(path); warn == "" {
			t.Errorf("expected warning for %q", path)
		}
	}
	for _, path := range []string{"mydata", "./uploads", "/srv/apps/data"} {
		if warn := VolumeSourceWarning(path); warn != "" {
			t.Errorf("unexpected warning for %q: %s", path, warn)
		}
	}
}
