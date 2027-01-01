package actions

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/ijon6k/gopod/internal/services"
)

type gitSourceUpdate struct {
	sourceChanged     bool
	gitRepoChanged    bool
	ownerChanged      bool
	repoChanged       bool
	appChanged        bool
	branchChanged     bool
	gitBranchChanged  bool
	sourceTypeChanged bool
}

func parseGitHubRepoReference(raw string) (string, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", false
	}
	var rest string
	if strings.HasPrefix(strings.ToLower(s), "git@github.com:") {
		rest = s[len("git@github.com:"):]
	} else {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return "", "", false
		}
		if !strings.EqualFold(u.Hostname(), "github.com") {
			return "", "", false
		}
		rest = strings.TrimPrefix(u.Path, "/")
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	owner := parts[0]
	repo := strings.TrimSuffix(parts[1], ".git")
	if owner == "" || repo == "" || strings.Contains(repo, "..") {
		return "", "", false
	}
	return owner, repo, true
}

func normalizeOwnerRepo(owner, repo string) (string, string) {
	o := strings.TrimSpace(owner)
	r := strings.TrimSpace(repo)
	if o == "" && strings.Contains(r, "/") {
		if parsedOwner, parsedRepo, ok := parseGitHubRepoReference("https://github.com/" + strings.TrimPrefix(r, "/")); ok {
			o, r = parsedOwner, parsedRepo
		}
	}
	if strings.Contains(r, "/") && o != "" && strings.HasPrefix(r, o+"/") {
		r = strings.TrimPrefix(r, o+"/")
	}
	r = strings.TrimSuffix(strings.Trim(r, "/"), ".git")
	return o, r
}

func githubRepoCloneURL(owner, repo string) string {
	return fmt.Sprintf("https://github.com/%s/%s.git", owner, repo)
}

// normalizeServiceGitSource keeps GitHub App and manual Git source fields in
// sync so MCP callers can deploy a repository without knowing legacy aliases.
func normalizeServiceGitSource(ctx context.Context, deps Deps, svc *services.Service, update *gitSourceUpdate) error {
	if svc == nil {
		return fmt.Errorf("%w: service is required", ErrBadInput)
	}
	sourceType := strings.ToLower(strings.TrimSpace(svc.SourceType))
	appID := strings.TrimSpace(svc.GithubAppID)
	relevant := appID != "" || sourceType == "git" || sourceType == "github" ||
		strings.TrimSpace(svc.Source) != "" || strings.TrimSpace(svc.GitRepo) != "" ||
		strings.TrimSpace(svc.GithubOwner) != "" || strings.TrimSpace(svc.GithubRepo) != "" ||
		strings.TrimSpace(svc.Branch) != "" || strings.TrimSpace(svc.GitBranch) != ""
	if update != nil {
		relevant = update.sourceChanged || update.gitRepoChanged || update.ownerChanged || update.repoChanged ||
			update.appChanged || update.branchChanged || update.gitBranchChanged || update.sourceTypeChanged || relevant
	}
	if !relevant {
		return nil
	}

	branch := strings.TrimSpace(svc.Branch)
	gitBranch := strings.TrimSpace(svc.GitBranch)
	if update != nil {
		if update.gitBranchChanged && !update.branchChanged {
			branch = gitBranch
		} else if update.branchChanged && !update.gitBranchChanged {
			gitBranch = branch
		}
	}
	if branch == "" {
		branch = gitBranch
	}
	if gitBranch == "" {
		gitBranch = branch
	}
	svc.Branch = branch
	svc.GitBranch = gitBranch

	owner, repo := normalizeOwnerRepo(svc.GithubOwner, svc.GithubRepo)
	svc.GithubOwner = owner
	svc.GithubRepo = repo

	urlStr := strings.TrimSpace(svc.Source)
	if urlStr == "" {
		urlStr = strings.TrimSpace(svc.GitRepo)
	}
	preferRepoURL := false
	deriveOwner := false
	if update != nil {
		if (update.ownerChanged || update.repoChanged) && !update.sourceChanged && !update.gitRepoChanged {
			preferRepoURL = true
		}
		if (update.sourceChanged || update.gitRepoChanged) && !update.ownerChanged && !update.repoChanged {
			deriveOwner = true
		}
	}
	if preferRepoURL && owner != "" && repo != "" {
		urlStr = githubRepoCloneURL(owner, repo)
	}
	if parsedOwner, parsedRepo, ok := parseGitHubRepoReference(urlStr); ok {
		if deriveOwner || owner == "" || repo == "" {
			owner, repo = parsedOwner, parsedRepo
		}
	}
	owner, repo = normalizeOwnerRepo(owner, repo)
	svc.GithubOwner = owner
	svc.GithubRepo = repo

	if appID != "" {
		if deps.GitHubApps == nil {
			return fmt.Errorf("%w: GitHub App service is unavailable", ErrBadInput)
		}
		if owner == "" || repo == "" {
			return fmt.Errorf("%w: githubOwner and githubRepo (or a github.com repository URL) are required with githubAppId", ErrBadInput)
		}
		apps, err := deps.GitHubApps.List(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, app := range apps {
			if app.ID == appID || app.Slug == appID || strconv.FormatInt(app.AppID, 10) == appID {
				if !app.Connected {
					return fmt.Errorf("%w: GitHub App %q is not connected; finish installation first", ErrBadInput, appID)
				}
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: GitHub App %q not found", ErrBadInput, appID)
		}
		urlStr = githubRepoCloneURL(owner, repo)
		if err := services.ValidateGitURL(urlStr); err != nil {
			return fmt.Errorf("%w: invalid repository URL: %w", ErrBadInput, err)
		}
		svc.GithubOwner = owner
		svc.GithubRepo = repo
		svc.SourceType = "git"
		svc.Source = urlStr
		svc.GitRepo = urlStr
		return nil
	}

	if owner != "" && repo != "" && urlStr == "" {
		urlStr = githubRepoCloneURL(owner, repo)
	}
	if urlStr == "" {
		return nil
	}
	if strings.TrimSpace(svc.ComposeYaml) == "" && (sourceType == "" || sourceType == "compose" || sourceType == "github") &&
		(svc.Type == "compose" || sourceType == "github" || sourceType == "") {
		svc.SourceType = "git"
		sourceType = "git"
	}
	if sourceType != "git" && sourceType != "github" {
		return nil
	}
	if err := services.ValidateGitURL(urlStr); err != nil {
		return fmt.Errorf("%w: invalid repository URL: %w", ErrBadInput, err)
	}
	svc.SourceType = "git"
	svc.Source = urlStr
	svc.GitRepo = urlStr
	return nil
}

func isComposeManifestPath(p string) bool {
	base := strings.ToLower(strings.TrimSpace(p))
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	if base == "" {
		return false
	}
	switch base {
	case "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml", "podman-compose.yml", "podman-compose.yaml":
		return true
	}
	if strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml") {
		stem := strings.TrimSuffix(strings.TrimSuffix(base, ".yaml"), ".yml")
		return strings.HasPrefix(stem, "docker-compose.") || strings.HasPrefix(stem, "compose.") || strings.HasPrefix(stem, "podman-compose.")
	}
	return false
}
