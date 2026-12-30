package deployer

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/credentials"
)

type fakeComposeGitTokenProvider struct {
	tok string
}

func (f fakeComposeGitTokenProvider) GetGitToken(context.Context, string) (*credentials.GitToken, error) {
	return &credentials.GitToken{
		ID:       "cred-1",
		Name:     "ci-pat",
		Provider: "github",
		Username: "x-access-token",
		Token:    f.tok,
	}, nil
}

// initTestBareGitRepo creates a bare git repo on disk with a single commit on "main"
// containing the supplied relative files, ready for HTTP dumb clone via httptest.
func initTestBareGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not installed")
	}

	workDir := t.TempDir()
	bareDir := filepath.Join(t.TempDir(), "stack.git")

	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=tester@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=tester@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	run(t.TempDir(), "init", "--bare", bareDir)
	run(workDir, "init", "-b", "main")
	for rel, content := range files {
		dst := filepath.Join(workDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dst, err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
	run(workDir, "add", ".")
	run(workDir, "commit", "-m", "feat: add compose stack")
	run(workDir, "push", bareDir, "main")
	run(bareDir, "symbolic-ref", "HEAD", "refs/heads/main")
	run(bareDir, "update-server-info")
	return bareDir
}

func TestResolveSafeComposePath(t *testing.T) {
	codeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(codeDir, "docker-compose.yml"), []byte("services:\n  web:\n    image: nginx:alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(codeDir, "deploy")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "compose.prod.yml"), []byte("services:\n  api:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideSecret := filepath.Join(t.TempDir(), "secret.yml")
	if err := os.WriteFile(outsideSecret, []byte("secret: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSecret, filepath.Join(codeDir, "escape.yml")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		path    string
		wantEnd string
		wantErr bool
	}{
		{name: "empty defaults to docker-compose.yml", path: "", wantEnd: "docker-compose.yml"},
		{name: "nested compose path", path: "./deploy/compose.prod.yml", wantEnd: filepath.Join("deploy", "compose.prod.yml")},
		{name: "traversal rejected", path: "../../etc/passwd", wantErr: true},
		{name: "absolute rejected", path: "/etc/passwd", wantErr: true},
		{name: "backslash rejected", path: `deploy\compose.yml`, wantErr: true},
		{name: "directory rejected", path: "deploy", wantErr: true},
		{name: "symlink escape rejected", path: "escape.yml", wantErr: true},
		{name: "missing file error", path: "nope.yml", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveSafeComposePath(codeDir, tc.path)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %q", tc.path, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.path, err)
			}
			if !strings.HasSuffix(got, tc.wantEnd) {
				t.Fatalf("got %q, want suffix %q", got, tc.wantEnd)
			}
		})
	}
}

func TestFetchComposeFromGitRedactsTokenAndResolvesRuntimeFile(t *testing.T) {
	const secretToken = "ghs_supersecretcompose123"
	composeContent := `services:
  web:
    build: ./web
    ports:
      - "8080:80"
    volumes:
      - ./data:/usr/share/nginx/html
  db:
    image: postgres:16-alpine
`
	bareDir := initTestBareGitRepo(t, map[string]string{
		"deploy/compose.prod.yml": composeContent,
		"deploy/web/Dockerfile":   "FROM nginx:alpine\n",
	})

	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git binary not installed")
	}
	gitHandler := &cgi.Handler{
		Path: gitBin,
		Args: []string{"http-backend"},
		Env: []string{
			"GIT_PROJECT_ROOT=" + filepath.Dir(bareDir),
			"GIT_HTTP_EXPORT_ALL=1",
		},
	}

	var authSeen bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+secretToken))
		if r.Header.Get("Authorization") != wantAuth {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		authSeen = true
		gitHandler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	t.Setenv("GIT_SSL_NO_VERIFY", "true")

	d := NewDeployer(nil, nil, NewLogManager(t.TempDir()), t.TempDir())
	d.SetGitTokenProvider(fakeComposeGitTokenProvider{tok: secretToken})

	svc := Service{
		ID:              "svc-gc-1",
		ProjectID:       "proj-gc",
		Name:            "my-stack",
		Type:            "compose",
		SourceType:      "git",
		Source:          srv.URL + "/" + filepath.Base(bareDir),
		Branch:          "main",
		ComposePath:     "deploy/compose.prod.yml",
		ComposeYaml:     composeContent,
		GitCredentialID: "cred-1",
	}

	var logBuf strings.Builder
	_, workingDir, _, commitHash, commitMsg, err := d.fetchComposeFromGit(context.Background(), svc, func(line string) {
		logBuf.WriteString(line + "\n")
	})
	if err != nil {
		t.Fatalf("fetchComposeFromGit: %v", err)
	}
	if !authSeen {
		t.Fatalf("expected authenticated git clone via GIT_ASKPASS")
	}
	if commitHash == "" || !strings.Contains(commitMsg, "feat: add compose stack") {
		t.Fatalf("expected commit metadata, got hash=%q msg=%q", commitHash, commitMsg)
	}
	if strings.Contains(logBuf.String(), secretToken) {
		t.Fatalf("git clone token leaked into logs:\n%s", logBuf.String())
	}
	if filepath.Base(workingDir) != "deploy" {
		t.Fatalf("expected workingDir in nested deploy/, got %q", workingDir)
	}

	runtimeFile := filepath.Join(workingDir, ".gopod.compose.yml")
	if err := os.WriteFile(runtimeFile, []byte(svc.ComposeYaml), 0o600); err != nil {
		t.Fatal(err)
	}
	resolved, ok := d.resolveComposeRuntimeFile(svc, svc.ID)
	if !ok || resolved != runtimeFile {
		t.Fatalf("expected resolveComposeRuntimeFile -> %q (found=%v), got %q", runtimeFile, ok, resolved)
	}
}

type fakeComposeGitHubAppTokenProvider struct {
	tok string
}

func (f fakeComposeGitHubAppTokenProvider) GetCloneToken(context.Context, string) (string, error) {
	return f.tok, nil
}

func TestDeployComposeFromGitWritesRuntimeAndRunsPodmanCompose(t *testing.T) {
	const ghAppToken = "ghs_githubappinstalltok999"
	composeContent := `services:
  api:
    build: ./api
    ports:
      - "3000:3000"
    volumes:
      - ./data:/app/data
`
	bareDir := initTestBareGitRepo(t, map[string]string{
		"stack/docker-compose.yml": composeContent,
		"stack/api/Dockerfile":     "FROM alpine:3.21\n",
	})

	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git binary not installed")
	}
	gitHandler := &cgi.Handler{
		Path: gitBin,
		Args: []string{"http-backend"},
		Env: []string{
			"GIT_PROJECT_ROOT=" + filepath.Dir(bareDir),
			"GIT_HTTP_EXPORT_ALL=1",
		},
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+ghAppToken))
		if r.Header.Get("Authorization") != wantAuth {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		gitHandler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	t.Setenv("GIT_SSL_NO_VERIFY", "true")

	// Stub compose runners (docker-compose and podman-compose) to record invocation args & working dir.
	binDir := t.TempDir()
	argvLog := filepath.Join(t.TempDir(), "podman-compose.args")
	stubScript := "#!/bin/sh\necho \"PWD=$PWD ARGS=$*\" > \"" + argvLog + "\"\nexit 0\n"
	for _, bin := range []string{"docker-compose", "podman-compose"} {
		if err := os.WriteFile(filepath.Join(binDir, bin), []byte(stubScript), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	dataDir := t.TempDir()
	d := NewDeployer(nil, nil, NewLogManager(t.TempDir()), dataDir)
	d.SetGitHubAppTokenProvider(fakeComposeGitHubAppTokenProvider{tok: ghAppToken})

	svc := Service{
		ID:          "svc-gh-comp-1",
		ProjectID:   "proj-1",
		Name:        "gh-stack",
		Type:        "compose",
		SourceType:  "git",
		Source:      srv.URL + "/" + filepath.Base(bareDir),
		Branch:      "main",
		ComposePath: "stack/docker-compose.yml",
		GithubAppID: "app-1",
		GithubOwner: "acme",
		GithubRepo:  "private-stack",
		EnvVars:     []EnvVar{{Key: "API_SECRET", Value: "topsecret", Secret: true}},
	}

	var logs strings.Builder
	res, err := d.deployCompose(context.Background(), svc, "dep-gh-1", "manual", func(line string) {
		logs.WriteString(line + "\n")
	})
	if err != nil {
		t.Fatalf("deployCompose failed: %v\nlogs:\n%s", err, logs.String())
	}
	if res.CommitHash == "" || !strings.Contains(res.CommitMessage, "feat: add compose stack") {
		t.Fatalf("unexpected commit info in DeployResult: %+v", res)
	}
	if strings.TrimSpace(res.SyncedComposeYaml) != strings.TrimSpace(composeContent) {
		t.Fatalf("SyncedComposeYaml mismatch:\ngot:\n%s\nwant:\n%s", res.SyncedComposeYaml, composeContent)
	}
	if strings.Contains(logs.String(), ghAppToken) {
		t.Fatalf("GitHub App token leaked into deploy logs")
	}

	rawArgs, err := os.ReadFile(argvLog)
	if err != nil {
		t.Fatalf("read stub argv: %v", err)
	}
	argLine := string(rawArgs)
	for _, want := range []string{"up -d --build --remove-orphans", ".gopod.compose.yml", "/stack "} {
		if !strings.Contains(argLine, want) {
			t.Fatalf("expected podman-compose call to contain %q, got: %s", want, argLine)
		}
	}

	envPath := filepath.Join(dataDir, "compose", "proj-1", "svc-gh-comp-1", "code", "stack", ".env")
	info, err := os.Stat(envPath)
	if err != nil {
		t.Fatalf("stat .env: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected .env mode 0600, got %o", info.Mode().Perm())
	}
}

func TestComposeGitEdgeCases_SwitchRaw_SourcePrecedence_DotVolume(t *testing.T) {
	// 1. Inline/Raw sourceType overrides leftover GithubAppID or git URL fields
	if isGitCompose(Service{Type: "compose", SourceType: "compose", GithubAppID: "app-1", Source: "https://github.com/a/b.git"}) {
		t.Fatalf("expected sourceType='compose' to disable Git Compose routing even with leftover Git fields")
	}
	if !isGitCompose(Service{Type: "compose", SourceType: "git", Source: "https://github.com/a/b.git"}) {
		t.Fatalf("expected sourceType='git' on compose service to route to Git Compose")
	}

	// 2. Newer UI Source/Branch overrides stale GitRepo/GitBranch
	repo, branch, err := resolveGitRepoAndBranch(Service{
		Source:    "https://github.com/new/repo.git",
		Branch:    "release",
		GitRepo:   "https://github.com/old/repo.git",
		GitBranch: "legacy",
	})
	if err != nil {
		t.Fatalf("resolveGitRepoAndBranch: %v", err)
	}
	if repo != "https://github.com/new/repo.git" || branch != "release" {
		t.Fatalf("expected UI Source/Branch precedence, got repo=%q branch=%q", repo, branch)
	}

	// 3. "." bind mount inside Git repo workspace stays allowed and rewrites to HOST_DATA_DIR
	ws := t.TempDir()
	yamlDoc := "services:\n  web:\n    image: alpine\n    volumes:\n      - .:/app\n"
	if err := prepareComposeVolumes(ws, yamlDoc, nil); err != nil {
		t.Fatalf("prepareComposeVolumes should allow '.' bind mount: %v", err)
	}
	t.Setenv("HOST_DATA_DIR", "/srv/gopod/data")
	rewritten := resolveHostComposeContent("/app/data", "/app/data/compose/p1/s1/code/stack", yamlDoc)
	if !strings.Contains(rewritten, "/srv/gopod/data/compose/p1/s1/code/stack:/app") {
		t.Fatalf("expected '.' volume mount rewritten to HOST_DATA_DIR, got:\n%s", rewritten)
	}
}

func TestComposeVolumeSecurityAndWorkspacePreservation(t *testing.T) {
	workDir := filepath.Join(t.TempDir(), "proj", "svc", "code")
	_ = os.MkdirAll(workDir, 0755)

	// 1. Relative traversal and ${VAR} interpolation must be rejected
	for _, badYAML := range []string{
		"services:\n  web:\n    image: alpine\n    volumes:\n      - ../../../../gopod.db:/mnt/db\n",
		"services:\n  web:\n    image: alpine\n    volumes:\n      - ../secret.env:/mnt/.env\n",
		"services:\n  web:\n    image: alpine\n    volumes:\n      - ${HOST_DIR}:/host\n",
	} {
		if err := prepareComposeVolumes(workDir, badYAML, nil); err == nil {
			t.Fatalf("expected unsafe compose volume YAML to be rejected:\n%s", badYAML)
		}
	}

	// 2. swapGitComposeWorkspace preserves non-repo relative ./data across redeploy
	composeDir := t.TempDir()
	codeDir := filepath.Join(composeDir, "code")
	dataFile := filepath.Join(codeDir, "data", "user.db")
	_ = os.MkdirAll(filepath.Dir(dataFile), 0755)
	_ = os.WriteFile(dataFile, []byte("persisted-bytes"), 0600)

	stagingDir := filepath.Join(composeDir, ".clone-tmp")
	_ = os.MkdirAll(stagingDir, 0755)
	_ = os.WriteFile(filepath.Join(stagingDir, "docker-compose.yml"), []byte("services:\n  app:\n    image: alpine\n    volumes:\n      - ./data:/data\n"), 0644)

	if err := swapGitComposeWorkspace(composeDir, codeDir, stagingDir, ".", "services:\n  app:\n    image: alpine\n    volumes:\n      - ./data:/data\n", false); err != nil {
		t.Fatalf("swapGitComposeWorkspace failed: %v", err)
	}
	got, err := os.ReadFile(dataFile)
	if err != nil || string(got) != "persisted-bytes" {
		t.Fatalf("expected persisted bind mount to survive redeploy, got %q err=%v", string(got), err)
	}
}
