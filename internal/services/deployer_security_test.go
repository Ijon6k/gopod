package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatComposeEnvFileRejectsInjection(t *testing.T) {
	// Invalid keys and null bytes must be rejected outright.
	badCases := [][]EnvVar{
		{{Key: "BAD KEY", Value: "1"}},
		{{Key: "FOO=BAR", Value: "1"}},
		{{Key: "123ABC", Value: "1"}},
		{{Key: "VALID_KEY", Value: "abc\x00def"}},
		{{Key: "# comment\nEVIL=1", Value: ""}},
	}
	for _, vars := range badCases {
		if _, _, err := formatComposeEnvFile(vars); err == nil {
			t.Errorf("expected invalid env vars %+v to be rejected", vars)
		}
	}

	// Special values must be safely quoted and escaped so no extra lines appear.
	out, count, err := formatComposeEnvFile([]EnvVar{
		{Key: "SIMPLE", Value: "hello"},
		{Key: "MULTILINE", Value: "ok\nEVIL=pwned"},
		{Key: "WITH_DOLLAR", Value: "$SECRET"},
		{Key: "WITH_QUOTES", Value: `say "hi"`},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 4 {
		t.Fatalf("expected 4 env vars, got %d", count)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected exactly 4 lines (no newline injection), got %d:\n%s", len(lines), out)
	}
	if !strings.Contains(lines[1], `MULTILINE="ok\nEVIL=pwned"`) {
		t.Fatalf("expected escaped multiline value, got %q", lines[1])
	}
	if !strings.Contains(lines[2], `WITH_DOLLAR="\$SECRET"`) {
		t.Fatalf("expected escaped dollar sign, got %q", lines[2])
	}
}

func TestWriteFileAtomicPermissions(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "unit.container")
	payload := []byte("[Container]\nImage=alpine:latest\n")

	if err := writeFileAtomic(target, payload, 0600); err != nil {
		t.Fatalf("writeFileAtomic failed: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("content mismatch: got %q want %q", got, payload)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected mode 0600, got %o", info.Mode().Perm())
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected no leftover temp files, found %d entries", len(entries))
	}
}
