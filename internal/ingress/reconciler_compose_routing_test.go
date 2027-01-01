package ingress

import (
	"context"
	"strings"
	"testing"
)

func TestGenerateCaddyfile_ComposeUpstreamUsesStackUniqueAlias(t *testing.T) {
	r := NewReconciler("http://127.0.0.1:2019", "")
	r.SetServiceResolver(func(ctx context.Context, idOrName string) (*ServiceMeta, error) {
		switch idOrName {
		case "codeva-s1", "compose-demo":
			return &ServiceMeta{ID: "codeva-s1", Name: "compose-demo", Type: "compose"}, nil
		case "legacy-svc":
			return &ServiceMeta{ID: "legacy-svc", Name: "legacy", Type: "compose"}, nil
		case "standalone-app":
			return &ServiceMeta{ID: "standalone-app", Name: "standalone-app", Type: "container"}, nil
		}
		return nil, nil
	})

	out := r.GenerateCaddyfile([]Domain{
		{ID: "d1", Hostname: "admin.example.com", ServiceID: "codeva-s1", TargetContainer: "admin", ContainerPort: 80, TLS: true},
		{ID: "d2", Hostname: "explicit.example.com", ServiceID: "codeva-s1", TargetContainer: "custom-admin", ContainerPort: 80, TLS: true},
		{ID: "d3", Hostname: "idempotent.example.com", ServiceID: "codeva-s1", TargetContainer: "codeva-s1-web", ContainerPort: 80, TLS: true},
		{ID: "d4", Hostname: "legacy.example.com", ServiceID: "legacy-svc", TargetContainer: "legacy-svc-admin-1", ContainerPort: 80, TLS: true},
		{ID: "d5", Hostname: "standalone.example.com", ServiceID: "standalone-app", TargetContainer: "standalone-app", ContainerPort: 80, TLS: true},
	})

	for _, want := range []string{
		"reverse_proxy codeva-s1-admin:80",
		"reverse_proxy codeva-s1-custom-admin:80",
		"reverse_proxy codeva-s1-web:80",
		"reverse_proxy legacy-svc-admin-1:80",
		"reverse_proxy standalone-app:80",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in Caddyfile:\n%s", want, out)
		}
	}
	if strings.Contains(out, "reverse_proxy admin:80") {
		t.Fatalf("short compose service alias must not be emitted:\n%s", out)
	}
	if strings.Count(out, "codeva-s1-web") != 1 {
		t.Fatalf("canonical target must not be double-prefixed:\n%s", out)
	}
}
