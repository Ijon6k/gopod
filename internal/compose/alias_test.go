package compose

import (
	"strings"
	"testing"
)

func TestCanonicalServiceAliasNamespacesAndIsIdempotent(t *testing.T) {
	got := CanonicalServiceAlias("codeva-s1", "admin")
	if got != "codeva-s1-admin" {
		t.Fatalf("expected namespaced alias, got %q", got)
	}
	if again := CanonicalServiceAlias("codeva-s1", got); again != got {
		t.Fatalf("canonical alias must be idempotent, got %q -> %q", got, again)
	}
	if got := CanonicalServiceAlias("", "web"); got != "web" {
		t.Fatalf("missing service ID should preserve sanitized name, got %q", got)
	}
	if got := CanonicalServiceAlias("svc_1", "my Custom Service"); got != "svc_1-my-custom-service" {
		t.Fatalf("unexpected sanitized alias %q", got)
	}
}

func TestCanonicalServiceAliasBoundsLengthAndAvoidsCollisions(t *testing.T) {
	longID := strings.Repeat("a", 50)
	one := CanonicalServiceAlias(longID, "frontend-api")
	two := CanonicalServiceAlias(longID, "frontend-web")
	if len(one) > 63 || len(two) > 63 {
		t.Fatalf("aliases must fit DNS label limit: %d %d", len(one), len(two))
	}
	if one == two {
		t.Fatalf("distinct long service names collided: %q", one)
	}
	if strings.HasPrefix(one, "-") || strings.HasPrefix(one, ".") {
		t.Fatalf("invalid alias start: %q", one)
	}
}
