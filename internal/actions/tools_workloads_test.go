package actions

import (
	"errors"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/podman"
)

func TestResolveServiceLogContainer(t *testing.T) {
	containers := []podman.ContainerItem{
		{ID: "aaaa1111bbbb", Names: []string{"/codeva-codeva-4fe3db-admin"}, Labels: map[string]string{"io.gopod.service": "codeva-codeva-4fe3db"}},
		{ID: "cccc2222dddd", Names: []string{"/codeva-codeva-4fe3db-api"}, Labels: map[string]string{"io.gopod.service": "codeva-codeva-4fe3db"}},
		{ID: "eeee3333ffff", Names: []string{"/other-service"}, Labels: map[string]string{"io.gopod.service": "other"}},
	}

	if _, members, err := resolveServiceLogContainer("codeva-codeva-4fe3db", "", containers); err == nil {
		t.Fatal("expected multi-member default to require containerId")
	} else if !errors.Is(err, ErrBadInput) || !strings.Contains(err.Error(), "codeva-codeva-4fe3db-admin") {
		t.Fatalf("error should list available members, got: %v", err)
	} else if len(members) != 2 {
		t.Fatalf("expected 2 members, got %v", members)
	}

	if got, _, err := resolveServiceLogContainer("codeva-codeva-4fe3db", "codeva-codeva-4fe3db-api", containers); err != nil || got != "codeva-codeva-4fe3db-api" {
		t.Fatalf("explicit member failed: got %q err=%v", got, err)
	}
	// Short container ID prefix resolves to the member name.
	if got, _, err := resolveServiceLogContainer("codeva-codeva-4fe3db", "aaaa1111bbbb", containers); err != nil || got != "codeva-codeva-4fe3db-admin" {
		t.Fatalf("id prefix failed: got %q err=%v", got, err)
	}
	// Cross-service container must be rejected.
	if _, _, err := resolveServiceLogContainer("codeva-codeva-4fe3db", "other-service", containers); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected cross-service forbidden, got: %v", err)
	}

	// Single-container service auto-selects without containerId.
	single := []podman.ContainerItem{{ID: "1111", Names: []string{"/solo-svc"}, Labels: map[string]string{"io.gopod.service": "solo-svc"}}}
	if got, _, err := resolveServiceLogContainer("solo-svc", "", single); err != nil || got != "solo-svc" {
		t.Fatalf("single member auto-select failed: got %q err=%v", got, err)
	}

	// Compose services label containers by compose project/service rather than io.gopod.service.
	compose := []podman.ContainerItem{
		{ID: "comp1111", Names: []string{"/demo-api"}, Labels: map[string]string{"com.docker.compose.project": "compose-demo", "com.docker.compose.service": "api"}},
		{ID: "comp2222", Names: []string{"/demo-web"}, Labels: map[string]string{"com.docker.compose.project": "compose-demo", "com.docker.compose.service": "web"}},
	}
	if got, _, err := resolveServiceLogContainer("compose-demo", "demo-api", compose); err != nil || got != "demo-api" {
		t.Fatalf("compose member resolution failed: got %q err=%v", got, err)
	}
	if _, members, err := resolveServiceLogContainer("compose-demo", "", compose); !errors.Is(err, ErrBadInput) || len(members) != 2 {
		t.Fatalf("compose multi-member should list both members, got members=%v err=%v", members, err)
	}
}
