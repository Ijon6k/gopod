package deployer

import (
	"context"
	"strings"
	"testing"
)

func TestIsNamedVolumeSource(t *testing.T) {
	named := []string{"data", "gopod-web_data", "app.db"}
	for _, s := range named {
		if !isNamedVolumeSource(s) {
			t.Errorf("%q should be a named volume", s)
		}
	}
	binds := []string{"", "/var/lib/data", "./rel", "../up", "~/home", "/srv/x", "a/b"}
	for _, s := range binds {
		if isNamedVolumeSource(s) {
			t.Errorf("%q should be treated as a host bind, not a named volume", s)
		}
	}
	if got := volumeSourceOf("data:/var/lib/data:Z"); got != "data" {
		t.Errorf("volumeSourceOf = %q, want data", got)
	}
}

func TestBuildPodQuadletBundleCarriesOwnershipLabels(t *testing.T) {
	s := Service{ID: "proj-web-abc123", Name: "web", ProjectID: "proj"}
	bundle := buildPodQuadletBundle(s, "pod_proj-web-abc123", []string{"18401:80"}, nil)

	podChunk := bundle
	if idx := strings.Index(bundle, "\n---"); idx >= 0 {
		podChunk = bundle[:idx]
	}
	if strings.Contains(podChunk, "\nLabel=") {
		t.Errorf(".pod unit must not contain unsupported Label= key in [Pod]:\n%s", podChunk)
	}
	if !strings.Contains(podChunk, "--label=io.gopod.service=proj-web-abc123") {
		t.Errorf(".pod unit must carry the service ownership label via PodmanArgs:\n%s", podChunk)
	}
	if !strings.Contains(podChunk, "--label=io.gopod.project=proj") {
		t.Errorf(".pod unit must carry the project ownership label via PodmanArgs:\n%s", podChunk)
	}
}

func TestGenerateDefaultQuadletContentPodCarriesOwnershipLabels(t *testing.T) {
	d := NewDeployer(nil, nil, nil, t.TempDir())
	s := Service{
		ID:          "svc-multi-1",
		ProjectID:   "proj-multi",
		Name:        "stack",
		InPod:       true,
		ComposeYaml: "services:\n  web:\n    image: nginx:alpine\n  db:\n    image: postgres:16\n",
	}
	content := d.generateDefaultQuadletContent(context.Background(), s, "stack")

	podChunk := content
	if idx := strings.Index(content, "\n---"); idx >= 0 {
		podChunk = content[:idx]
	}
	if strings.Contains(podChunk, "\nLabel=") {
		t.Errorf("generated .pod unit must not contain unsupported Label= key in [Pod]:\n%s", podChunk)
	}
	if !strings.Contains(podChunk, "--label=io.gopod.service=svc-multi-1") {
		t.Errorf("generated .pod unit must carry the service ownership label via PodmanArgs:\n%s", podChunk)
	}
	if !strings.Contains(podChunk, "--label=io.gopod.project=proj-multi") {
		t.Errorf("generated .pod unit must carry the project ownership label via PodmanArgs:\n%s", podChunk)
	}
}
