package quadlet

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateContainerImage(t *testing.T) {
	valid := []string{"nginx:alpine", "docker.io/library/postgres:16", "ghcr.io/org/app@sha256:abc"}
	for _, img := range valid {
		if err := ValidateContainerImage(img); err != nil {
			t.Errorf("expected valid image %q, got error: %v", img, err)
		}
	}

	invalid := []string{"", " ", "-privileged", "docker-compose.yml", "./compose.yaml", "nginx alpine", "nginx\nPrivileged=true"}
	for _, img := range invalid {
		if err := ValidateContainerImage(img); err == nil {
			t.Errorf("expected invalid image %q to be rejected", img)
		}
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "app.container")
	content := []byte("[Container]\nImage=alpine:latest\n")
	if err := WriteFileAtomic(target, content, 0600); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != string(content) {
		t.Fatalf("unexpected content: %q (err=%v)", got, err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected mode 0600, got %v (err=%v)", info.Mode().Perm(), err)
	}
}

// FuzzParseQuadlet ensures arbitrary malformed unit files never panic.
func FuzzParseQuadlet(f *testing.F) {
	f.Add("[Container]\nImage=nginx:alpine\nPublishPort=8080:80\n")
	f.Add("# File: web.container\n[Container]\nEnvironment=\"FOO=bar\"\n")
	f.Add("")
	f.Add("[Pod]\nPodName=demo\n---\n\x00\xff")

	f.Fuzz(func(t *testing.T, input string) {
		_ = ParseQuadlet(input)
		_ = SplitQuadletUnits(input, "default")
		_ = SanitizeQuadletSlug(input)
	})
}
