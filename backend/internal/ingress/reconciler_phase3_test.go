package ingress

import (
	"context"
	"strings"
	"testing"
)

func TestPhase3_BasicAuthFailureDoesNotCorruptCaddyfile(t *testing.T) {
	t.Setenv("CADDY_ADMIN_HOST", "")
	t.Setenv("CADDY_ADMIN_URL", "")

	r := NewReconciler("http://127.0.0.1:2019", "")
	over72 := strings.Repeat("a", 80)

	out := r.GenerateCaddyfile([]Domain{
		{
			ID:            "bad-bcrypt",
			Hostname:      "broken-auth.example.com",
			ServiceID:     "svc-1",
			ContainerPort: 80,
			TLS:           true,
			BasicAuth:     true,
			BasicAuthUser: "admin",
			BasicAuthPass: over72,
		},
		{
			ID:            "good-next",
			Hostname:      "healthy.example.com",
			ServiceID:     "svc-2",
			ContainerPort: 3000,
			TLS:           true,
		},
	})

	if strings.Contains(out, "broken-auth.example.com") {
		t.Fatalf("expected unhashable BasicAuth domain to be skipped:\n%s", out)
	}
	if !strings.Contains(out, "healthy.example.com {") || !strings.Contains(out, "reverse_proxy svc-2:3000") {
		t.Fatalf("expected subsequent healthy domain to render cleanly:\n%s", out)
	}
	if opens, closes := strings.Count(out, "{"), strings.Count(out, "}"); opens != closes {
		t.Fatalf("unbalanced braces in Caddyfile (open=%d close=%d):\n%s", opens, closes, out)
	}
}

func TestPhase3_GroupsMultiPathRoutesIntoSingleSiteBlock(t *testing.T) {
	t.Setenv("CADDY_ADMIN_HOST", "")
	t.Setenv("CADDY_ADMIN_URL", "")

	r := NewReconciler("http://127.0.0.1:2019", "")
	out := r.GenerateCaddyfile([]Domain{
		{
			ID:            "web-root",
			Hostname:      "app.example.com",
			PathPrefix:    "/",
			ServiceID:     "svc-web",
			ContainerPort: 3000,
			TLS:           true,
		},
		{
			ID:              "api-subpath",
			Hostname:        "app.example.com",
			PathPrefix:      "/api",
			StripPathPrefix: true,
			ServiceID:       "svc-api",
			ContainerPort:   8080,
			TLS:             true,
		},
	})

	if count := strings.Count(out, "app.example.com {"); count != 1 {
		t.Fatalf("expected exactly 1 grouped site block for app.example.com, got %d:\n%s", count, out)
	}
	apiIdx := strings.Index(out, "handle_path /api* {")
	rootIdx := strings.Index(out, "handle {")
	if apiIdx == -1 || rootIdx == -1 || apiIdx > rootIdx {
		t.Fatalf("expected specific path handle_path /api* before catch-all handle block:\n%s", out)
	}
	if !strings.Contains(out, "reverse_proxy svc-api:8080") || !strings.Contains(out, "reverse_proxy svc-web:3000") {
		t.Fatalf("expected both upstreams inside grouped site block:\n%s", out)
	}
}

func TestPhase3_PodWithPopulatedPodIDResolvesCanonicalPodHost(t *testing.T) {
	r := NewReconciler("http://127.0.0.1:2019", "")
	r.SetServiceResolver(func(ctx context.Context, idOrName string) (*ServiceMeta, error) {
		if idOrName == "svc-pod-123" {
			return &ServiceMeta{
				ID:    "svc-pod-123",
				Name:  "my-pod",
				Type:  "pod",
				PodID: "pod_svc-pod-123",
			}, nil
		}
		return nil, nil
	})

	out := r.GenerateCaddyfile([]Domain{
		{
			ID:            "dom-pod",
			Hostname:      "pod.example.com",
			ServiceID:     "svc-pod-123",
			ContainerPort: 8080,
			TLS:           true,
		},
	})

	if !strings.Contains(out, "reverse_proxy pod_svc-pod-123:8080") {
		t.Fatalf("expected Pod with PodID to resolve to pod_svc-pod-123:8080, got:\n%s", out)
	}
}
