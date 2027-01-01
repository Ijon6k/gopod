package deployer

import (
	"testing"

	"github.com/ijon6k/gopod/internal/podman"
)

func TestValidateVolumeMount(t *testing.T) {
	valid := [][2]string{
		{"mydata", "/app/data"},
		{"/srv/uploads", "/app/uploads"},
		{"./local", "/app/local"},
		{"/run/user/1000/podman/podman.sock", "/run/podman/podman.sock"},
		{"/proc", "/host/proc"},
		{"/", "/host"},
		{"/etc", "/app/etc"},
		{"/root", "/app/root"},
		{"~/.ssh", "/app/ssh"},
	}
	for _, pair := range valid {
		if err := ValidateVolumeMount(pair[0], pair[1]); err != nil {
			t.Errorf("ValidateVolumeMount(%q, %q) unexpectedly rejected: %v", pair[0], pair[1], err)
		}
	}

	invalid := [][2]string{
		{"", "/app/x"},
		{"/srv/x", ""},
		{"/srv/x\n", "/app/x"},
		{"/srv/data:extra", "/app/data"},
		{"/srv/data", "/app/data:extra"},
		{"/srv/data", "relative/target"},
	}
	for _, pair := range invalid {
		if err := ValidateVolumeMount(pair[0], pair[1]); err == nil {
			t.Errorf("ValidateVolumeMount(%q, %q) unexpectedly accepted", pair[0], pair[1])
		}
	}
}

func TestVolumePolicyDelegation(t *testing.T) {
	// Keep the services wrapper and the engine choke point in lockstep: risky
	// host paths are accepted with a warning instead of being rejected.
	if err := ValidateVolumeMount("/run/monitor.sock", "/tmp/monitor.sock"); err != nil {
		t.Fatalf("services wrapper rejected a runtime path mount: %v", err)
	}
	if podman.VolumeSourceWarning("/run/monitor.sock") == "" {
		t.Fatal("expected a warning for a reserved runtime path mount")
	}
	if err := ValidateVolumeMount("/run/user/1000/podman/podman.sock", "/tmp/podman.sock"); err != nil {
		t.Fatalf("services wrapper rejected a runtime socket mount: %v", err)
	}
	if err := podman.ValidateRunVolumeSpec("/run/user/1000/podman/podman.sock:/tmp/podman.sock"); err != nil {
		t.Fatalf("engine choke point rejected a runtime socket mount: %v", err)
	}
}
