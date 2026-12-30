package deployer

import (
	"context"
	"strings"
	"testing"
)

func TestGetServiceJournalHintUsesQuadletMemberUnits(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	svc := Service{
		ID:   "codeva-codeva-4fe3db",
		Name: "codeva",
		Type: "quadlet",
		QuadletConfig: `# File: codeva-codeva-4fe3db-admin.container
[Container]
ContainerName=codeva-codeva-4fe3db-admin
Image=ghcr.io/example/admin:latest

---
# File: codeva-codeva-4fe3db-portal.container
[Container]
ContainerName=codeva-codeva-4fe3db-portal
Image=ghcr.io/example/portal:latest
`,
	}
	out, err := (&Deployer{}).GetServiceJournal(context.Background(), svc, 30)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "journalctl --user -u codeva-codeva-4fe3db-admin.service -n 30 --no-pager") {
		t.Fatalf("hint should target real member unit, got:\n%s", out)
	}
	if strings.Contains(out, "-u portal.service") {
		t.Fatalf("hint must not point to bare compose member unit, got:\n%s", out)
	}
	if !strings.Contains(out, "Member units:") {
		t.Fatalf("hint should list member units, got:\n%s", out)
	}

	pref := preferredJournalUnitNames(svc)
	if len(pref) != 2 || pref[0] != "codeva-codeva-4fe3db-admin.service" || pref[1] != "codeva-codeva-4fe3db-portal.service" {
		t.Fatalf("unexpected preferred units: %#v", pref)
	}
}

func TestGetServiceJournalHintDerivesUnitsFromComposeYaml(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	svc := Service{
		ID:   "codeva-codeva-4fe3db",
		Name: "codeva",
		Type: "quadlet",
		ComposeYaml: `name: codeva-prod
services:
  caddy:
    image: caddy:2-alpine
  portal:
    image: ghcr.io/example/portal:latest
  admin:
    image: ghcr.io/example/admin:latest
`,
	}
	pref := preferredJournalUnitNames(svc)
	want := []string{
		"codeva-codeva-4fe3db-admin.service",
		"codeva-codeva-4fe3db-caddy.service",
		"codeva-codeva-4fe3db-portal.service",
	}
	if len(pref) != len(want) {
		t.Fatalf("expected %v, got %v", want, pref)
	}
	for i := range want {
		if pref[i] != want[i] {
			t.Fatalf("expected %v, got %v", want, pref)
		}
	}
	out, err := (&Deployer{}).GetServiceJournal(context.Background(), svc, 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "journalctl --user -u codeva-codeva-4fe3db-admin.service -n 5 --no-pager") {
		t.Fatalf("hint should target prefixed member unit, got:\n%s", out)
	}
	if strings.Contains(out, "-u caddy.service") {
		t.Fatalf("hint must not target bare compose member unit, got:\n%s", out)
	}
}
