package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (s *Service) client() *http.Client {
	if s.httpClient != nil {
		return s.httpClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func gitProviderAPIBase(provider, baseURL string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "github":
		if base != "" {
			return base, nil
		}
		return "https://api.github.com", nil
	case "gitlab":
		if base == "" {
			base = "https://gitlab.com"
		}
		return base + "/api/v4", nil
	case "gitea", "forgejo":
		if base == "" {
			return "", fmt.Errorf("%s provider requires baseUrl", provider)
		}
		return base + "/api/v1", nil
	default:
		return "", errors.New("repository browsing is not supported for generic custom git tokens")
	}
}

func (s *Service) doGitGet(ctx context.Context, tok *GitToken, targetURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	switch strings.ToLower(strings.TrimSpace(tok.Provider)) {
	case "github":
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	case "gitlab":
		req.Header.Set("PRIVATE-TOKEN", tok.Token)
	case "gitea", "forgejo":
		req.Header.Set("Authorization", "token "+tok.Token)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("git provider returned HTTP %d: %s", resp.StatusCode, msg)
	}
	return json.Unmarshal(body, out)
}

// TestGitToken validates stored credentials against the provider API and returns the authenticated username.
func (s *Service) TestGitToken(ctx context.Context, id string) (string, error) {
	tok, err := s.GetGitToken(ctx, strings.TrimSpace(id))
	if err != nil {
		return "", err
	}
	if tok == nil {
		return "", errors.New("git provider token not found")
	}
	apiBase, err := gitProviderAPIBase(tok.Provider, tok.BaseURL)
	if err != nil {
		return "", err
	}
	var res struct {
		Login    string `json:"login"`
		Username string `json:"username"`
	}
	if err := s.doGitGet(ctx, tok, apiBase+"/user", &res); err != nil {
		return "", err
	}
	if res.Login != "" {
		return res.Login, nil
	}
	return res.Username, nil
}

// ListGitRepos lists accessible repositories from GitHub, GitLab, Gitea, or Forgejo.
func (s *Service) ListGitRepos(ctx context.Context, id, query string) ([]GitRepoSummary, error) {
	tok, err := s.GetGitToken(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if tok == nil {
		return nil, errors.New("git provider token not found")
	}
	apiBase, err := gitProviderAPIBase(tok.Provider, tok.BaseURL)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]GitRepoSummary, 0)

	switch strings.ToLower(strings.TrimSpace(tok.Provider)) {
	case "github", "gitea", "forgejo":
		endpoint := apiBase + "/user/repos?per_page=50&sort=updated"
		if tok.Provider != "github" {
			endpoint = apiBase + "/user/repos?limit=50"
		}
		var rows []struct {
			FullName      string `json:"full_name"`
			CloneURL      string `json:"clone_url"`
			DefaultBranch string `json:"default_branch"`
			Private       bool   `json:"private"`
			HTMLURL       string `json:"html_url"`
		}
		if err := s.doGitGet(ctx, tok, endpoint, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			if q != "" && !strings.Contains(strings.ToLower(r.FullName), q) {
				continue
			}
			out = append(out, GitRepoSummary{
				FullName:      r.FullName,
				CloneURL:      r.CloneURL,
				DefaultBranch: r.DefaultBranch,
				Private:       r.Private,
				HTMLURL:       r.HTMLURL,
			})
		}
	case "gitlab":
		endpoint := apiBase + "/projects?membership=true&per_page=50&order_by=updated_at"
		if q != "" {
			endpoint += "&search=" + url.QueryEscape(q)
		}
		var rows []struct {
			PathWithNamespace string `json:"path_with_namespace"`
			HTTPURLToRepo     string `json:"http_url_to_repo"`
			DefaultBranch     string `json:"default_branch"`
			Visibility        string `json:"visibility"`
			WebURL            string `json:"web_url"`
		}
		if err := s.doGitGet(ctx, tok, endpoint, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, GitRepoSummary{
				FullName:      r.PathWithNamespace,
				CloneURL:      r.HTTPURLToRepo,
				DefaultBranch: r.DefaultBranch,
				Private:       r.Visibility != "public",
				HTMLURL:       r.WebURL,
			})
		}
	}
	return out, nil
}

// ListGitBranches lists branches for a repository (owner/repo) using stored provider credentials.
func (s *Service) ListGitBranches(ctx context.Context, id, repo string) ([]GitBranchSummary, error) {
	tok, err := s.GetGitToken(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if tok == nil {
		return nil, errors.New("git provider token not found")
	}
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return nil, errors.New("repo is required")
	}
	apiBase, err := gitProviderAPIBase(tok.Provider, tok.BaseURL)
	if err != nil {
		return nil, err
	}
	var endpoint string
	switch strings.ToLower(strings.TrimSpace(tok.Provider)) {
	case "github":
		endpoint = fmt.Sprintf("%s/repos/%s/branches?per_page=50", apiBase, repo)
	case "gitlab":
		endpoint = fmt.Sprintf("%s/projects/%s/repository/branches?per_page=50", apiBase, url.PathEscape(repo))
	case "gitea", "forgejo":
		endpoint = fmt.Sprintf("%s/repos/%s/branches?limit=50", apiBase, repo)
	}
	var rows []struct {
		Name   string `json:"name"`
		Commit struct {
			SHA string `json:"sha"`
			ID  string `json:"id"`
		} `json:"commit"`
	}
	if err := s.doGitGet(ctx, tok, endpoint, &rows); err != nil {
		return nil, err
	}
	out := make([]GitBranchSummary, 0, len(rows))
	for _, r := range rows {
		sha := r.Commit.SHA
		if sha == "" {
			sha = r.Commit.ID
		}
		out = append(out, GitBranchSummary{Name: r.Name, CommitSHA: sha})
	}
	return out, nil
}
