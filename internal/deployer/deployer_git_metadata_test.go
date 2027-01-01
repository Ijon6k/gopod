package deployer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func initGitCheckoutForTest(t *testing.T, dir string) (hash, msg string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Skipf("git unavailable or failed: %v: %s", err, out)
		}
		return string(out)
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-q", "-m", "feat: deploy metadata")
	hash = run("rev-parse", "--short", "HEAD")
	msg = run("log", "-1", "--pretty=%s")
	return trimSpace(hash), trimSpace(msg)
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}

func TestQuadletGitMetadataReadsSyncedComposeWorkspace(t *testing.T) {
	tmp := t.TempDir()
	svc := Service{
		ID:         "svc123",
		ProjectID:  "proj1",
		Name:       "app",
		Type:       "quadlet",
		SourceType: "git",
		GitRepo:    "https://example.com/repo.git",
	}
	workspace := filepath.Join(tmp, "compose", svc.ProjectID, svc.ID, "code")
	wantHash, wantMsg := initGitCheckoutForTest(t, workspace)
	d := &Deployer{dataDir: tmp}
	gotHash, gotMsg := d.quadletGitMetadata(context.Background(), svc)
	if gotHash != wantHash {
		t.Fatalf("commit hash = %q, want %q", gotHash, wantHash)
	}
	if gotMsg != wantMsg {
		t.Fatalf("commit message = %q, want %q", gotMsg, wantMsg)
	}
}

func TestQuadletGitMetadataIgnoresNonGitServices(t *testing.T) {
	d := &Deployer{dataDir: t.TempDir()}
	svc := Service{ID: "img1", ProjectID: "p", Name: "nginx", Type: "quadlet", Image: "nginx:latest"}
	if h, m := d.quadletGitMetadata(context.Background(), svc); h != "" || m != "" {
		t.Fatalf("expected empty metadata, got %q %q", h, m)
	}
}
