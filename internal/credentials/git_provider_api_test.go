package credentials

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitProviderBrowseAndTest(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	svc := NewService(NewSQLiteRepository(db))
	ctx := context.Background()

	// Mock self-hosted GitLab server
	glSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "glpat-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/v4/user":
			_, _ = w.Write([]byte(`{"username":"alice"}`))
		case r.URL.Path == "/api/v4/projects":
			_, _ = w.Write([]byte(`[{"path_with_namespace":"team/app","http_url_to_repo":"https://git.local/team/app.git","default_branch":"main","visibility":"private","web_url":"https://git.local/team/app"}]`))
		case strings.Contains(r.URL.Path, "/repository/branches"):
			_, _ = w.Write([]byte(`[{"name":"main","commit":{"id":"abc123"}}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer glSrv.Close()
	svc.SetHTTPClient(glSrv.Client())

	tok, err := svc.CreateGitToken(ctx, GitToken{
		Name:     "Self-hosted GitLab",
		Provider: "gitlab",
		BaseURL:  glSrv.URL + "/",
		Token:    "glpat-secret",
	})
	if err != nil {
		t.Fatalf("CreateGitToken: %v", err)
	}
	if tok.BaseURL != glSrv.URL {
		t.Fatalf("expected trailing slash stripped from baseUrl, got %q", tok.BaseURL)
	}

	user, err := svc.TestGitToken(ctx, tok.ID)
	if err != nil || user != "alice" {
		t.Fatalf("TestGitToken: user=%q err=%v", user, err)
	}
	repos, err := svc.ListGitRepos(ctx, tok.ID, "")
	if err != nil || len(repos) != 1 || repos[0].FullName != "team/app" || !repos[0].Private {
		t.Fatalf("ListGitRepos: repos=%+v err=%v", repos, err)
	}
	branches, err := svc.ListGitBranches(ctx, tok.ID, "team/app")
	if err != nil || len(branches) != 1 || branches[0].Name != "main" || branches[0].CommitSHA != "abc123" {
		t.Fatalf("ListGitBranches: branches=%+v err=%v", branches, err)
	}

	// Forgejo self-hosted mock
	fjSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token fj-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/v1/user" {
			_, _ = w.Write([]byte(`{"login":"bob"}`))
			return
		}
		if r.URL.Path == "/api/v1/user/repos" {
			_, _ = w.Write([]byte(`[{"full_name":"bob/demo","clone_url":"https://fj.local/bob/demo.git","default_branch":"main","private":false}]`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer fjSrv.Close()
	svc.SetHTTPClient(fjSrv.Client())

	fjTok, err := svc.CreateGitToken(ctx, GitToken{
		Name:     "Forgejo",
		Provider: "forgejo",
		BaseURL:  fjSrv.URL,
		Token:    "fj-tok",
	})
	if err != nil {
		t.Fatalf("CreateGitToken(forgejo): %v", err)
	}
	fjUser, err := svc.TestGitToken(ctx, fjTok.ID)
	if err != nil || fjUser != "bob" {
		t.Fatalf("TestGitToken(forgejo): user=%q err=%v", fjUser, err)
	}
}
