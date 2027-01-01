package actions

import (
	"context"
	"testing"

	"github.com/ijon6k/gopod/internal/services"
)

func TestParseGitHubRepoReference(t *testing.T) {
	cases := []struct {
		raw, owner, repo string
		ok               bool
	}{
		{"https://github.com/acme/infra-compose.git", "acme", "infra-compose", true},
		{"https://github.com/acme/infra-compose", "acme", "infra-compose", true},
		{"git@github.com:acme/infra-compose.git", "acme", "infra-compose", true},
		{"ssh://git@github.com/acme/infra-compose.git", "acme", "infra-compose", true},
		{"https://gitlab.com/acme/infra-compose.git", "", "", false},
		{"not-a-url", "", "", false},
	}
	for _, tc := range cases {
		owner, repo, ok := parseGitHubRepoReference(tc.raw)
		if ok != tc.ok || owner != tc.owner || repo != tc.repo {
			t.Fatalf("parse %q = (%q,%q,%v), want (%q,%q,%v)", tc.raw, owner, repo, ok, tc.owner, tc.repo, tc.ok)
		}
	}
}

func TestIsComposeManifestPath(t *testing.T) {
	good := []string{
		"docker-compose.yml", "docker-compose.yaml", "deploy/compose.yml", "compose.yaml",
		"infra/docker-compose.prod.yml", "compose.override.yaml", "podman-compose.yml",
	}
	for _, p := range good {
		if !isComposeManifestPath(p) {
			t.Fatalf("expected %q to be detected as compose manifest", p)
		}
	}
	bad := []string{"README.md", "Dockerfile", "compose.go", "config.yml", ""}
	for _, p := range bad {
		if isComposeManifestPath(p) {
			t.Fatalf("expected %q not to be detected as compose manifest", p)
		}
	}
}

func TestNormalizeManualGitComposeSource(t *testing.T) {
	svc := &services.Service{
		Type:        "compose",
		ComposePath: "deploy/compose.yaml",
		GitRepo:     "https://github.com/acme/app.git",
		GitBranch:   "dev",
	}
	if err := normalizeServiceGitSource(context.Background(), Deps{}, svc, nil); err != nil {
		t.Fatalf("normalize manual git compose: %v", err)
	}
	if svc.SourceType != "git" {
		t.Fatalf("expected manual git compose sourceType git, got %q", svc.SourceType)
	}
	if svc.Source != svc.GitRepo || svc.Source != "https://github.com/acme/app.git" {
		t.Fatalf("expected source and gitRepo synced, got source=%q gitRepo=%q", svc.Source, svc.GitRepo)
	}
	if svc.Branch != "dev" || svc.GitBranch != "dev" {
		t.Fatalf("expected branch synced, got branch=%q gitBranch=%q", svc.Branch, svc.GitBranch)
	}
	if svc.GithubOwner != "acme" || svc.GithubRepo != "app" {
		t.Fatalf("expected owner/repo parsed from URL, got %q/%q", svc.GithubOwner, svc.GithubRepo)
	}
}
