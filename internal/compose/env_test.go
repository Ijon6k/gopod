package compose

import (
	"strings"
	"testing"
)

func TestFormatEnvFileRejectsInjection(t *testing.T) {
	bad := [][]EnvEntry{
		{{Key: "BAD KEY", Value: "1"}},
		{{Key: "FOO=BAR", Value: "1"}},
		{{Key: "123ABC", Value: "1"}},
		{{Key: "VALID_KEY", Value: "abc\x00def"}},
		{{Key: "# comment\nEVIL=1", Value: ""}},
	}
	for _, vars := range bad {
		if _, _, err := FormatEnvFile(vars); err == nil {
			t.Errorf("expected invalid env entries %+v to be rejected", vars)
		}
	}

	out, count, err := FormatEnvFile([]EnvEntry{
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
		t.Fatalf("expected exactly 4 lines, got %d:\n%s", len(lines), out)
	}
}

// FuzzFormatEnvFile asserts that any arbitrary value without null bytes is
// serialized as strictly one physical line (preventing newline injection).
func FuzzFormatEnvFile(f *testing.F) {
	f.Add("APP_KEY", "simple")
	f.Add("MULTI", "a\nb\r\nEVIL=1")
	f.Add("DOLLAR", "${PATH}:$(whoami)")
	f.Add("QUOTE", `"quoted" \ backslash # hash`)

	f.Fuzz(func(t *testing.T, key, val string) {
		if !validEnvKeyRe.MatchString(key) || strings.ContainsRune(val, '\x00') {
			return
		}
		out, count, err := FormatEnvFile([]EnvEntry{{Key: key, Value: val}})
		if err != nil {
			t.Fatalf("unexpected error for valid key %q: %v", key, err)
		}
		if count != 1 {
			t.Fatalf("expected count=1, got %d", count)
		}
		trimmed := strings.TrimSuffix(out, "\n")
		if strings.ContainsAny(trimmed, "\r\n") {
			t.Fatalf("env serialization injected newline for value %q: %q", val, out)
		}
	})
}
