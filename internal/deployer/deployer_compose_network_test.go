package deployer

import (
	"reflect"
	"testing"

	"github.com/ijon6k/gopod/internal/compose"
	"github.com/ijon6k/gopod/internal/podman"
)

func TestComposeServiceNameFromContainerFallsBackToName(t *testing.T) {
	c := podman.ContainerItem{Names: []string{"/codeva-s1-web-1"}}
	if got := composeServiceNameFromContainer(c, "codeva-s1"); got != "web" {
		t.Fatalf("expected web, got %q", got)
	}
	c = podman.ContainerItem{Names: []string{"/codeva-s1_admin_1"}}
	if got := composeServiceNameFromContainer(c, "codeva-s1"); got != "admin" {
		t.Fatalf("expected admin, got %q", got)
	}
	c = podman.ContainerItem{Labels: map[string]string{"com.docker.compose.service": "worker"}}
	if got := composeServiceNameFromContainer(c, "codeva-s1"); got != "worker" {
		t.Fatalf("expected label worker, got %q", got)
	}
}

func TestComposeMemberAliasesUniqueAndCoverExplicitContainerName(t *testing.T) {
	services := []compose.ExtractedCompose{
		{ServiceName: "admin", ContainerName: "custom-admin"},
		{ServiceName: "web", ContainerName: "web"},
	}
	admin := podman.ContainerItem{
		Names:  []string{"/stack_admin_1"},
		Labels: map[string]string{"com.docker.compose.service": "admin"},
	}
	aliases := composeMemberAliases("stack", "stack", admin, services)
	want := []string{"stack-admin", "stack-custom-admin"}
	if !reflect.DeepEqual(aliases, want) {
		t.Fatalf("expected aliases %v, got %v", want, aliases)
	}
	otherStack := composeMemberAliases("other", "other", podman.ContainerItem{
		Names:  []string{"/other_admin_1"},
		Labels: map[string]string{"com.docker.compose.service": "admin"},
	}, services)
	if otherStack[0] == aliases[0] {
		t.Fatalf("expected stack-unique aliases, both were %q", aliases[0])
	}
	if len([]rune(otherStack[0])) > 63 {
		t.Fatalf("alias exceeds DNS label limit: %q", otherStack[0])
	}
}

func TestComposeNetworkAliasMerging(t *testing.T) {
	merged := mergeNetworkAliases([]string{"legacy", " stack-web ", "legacy"}, []string{"stack-web", "stack-admin"})
	want := []string{"legacy", "stack-web", "stack-admin"}
	if !reflect.DeepEqual(merged, want) {
		t.Fatalf("expected %v, got %v", want, merged)
	}
	if !hasAllAliases(merged, []string{"stack-web", "stack-admin"}) {
		t.Fatal("expected merged aliases to contain all desired aliases")
	}
	if hasAllAliases(merged, []string{"stack-missing"}) {
		t.Fatal("missing alias should be detected")
	}
	if !hasAllAliases(nil, nil) {
		t.Fatal("empty desired set should be satisfied")
	}
}

func TestComposeStackMembershipAndRunningDetection(t *testing.T) {
	project := "stack-id"
	cases := []struct {
		name    string
		item    podman.ContainerItem
		member  bool
		running bool
	}{
		{name: "docker label", item: podman.ContainerItem{Labels: map[string]string{"com.docker.compose.project": project}, State: "running"}, member: true, running: true},
		{name: "podman label", item: podman.ContainerItem{Labels: map[string]string{"io.podman.compose.project": project}, Status: "Up 3 minutes"}, member: true, running: true},
		{name: "gopod label", item: podman.ContainerItem{Labels: map[string]string{"io.gopod.service": project}}, member: true},
		{name: "name prefix dash", item: podman.ContainerItem{Names: []string{"/stack-id-web-1"}, State: "exited"}, member: true},
		{name: "name prefix underscore", item: podman.ContainerItem{Names: []string{"/stack-id_web_1"}, State: "exited"}, member: true},
		{name: "unrelated", item: podman.ContainerItem{Names: []string{"/other-web-1"}, Labels: map[string]string{"com.docker.compose.project": "other"}}, member: false},
		{name: "other prefix only", item: podman.ContainerItem{Names: []string{"/stack-id2-web-1"}}, member: false},
	}
	for _, tc := range cases {
		if got := isComposeStackMember(tc.item, project, project); got != tc.member {
			t.Errorf("%s: membership got %v, want %v", tc.name, got, tc.member)
		}
		if got := composeContainerIsRunning(tc.item); got != tc.running {
			t.Errorf("%s: running got %v, want %v", tc.name, got, tc.running)
		}
	}
	if containerLabel(podman.ContainerItem{Names: []string{"/stack-web-1"}}) != "stack-web-1" {
		t.Fatal("expected stripped container label")
	}
	if containerLabel(podman.ContainerItem{ID: "0123456789abcdef"}) != "0123456789ab" {
		t.Fatal("expected short container ID fallback")
	}
}
