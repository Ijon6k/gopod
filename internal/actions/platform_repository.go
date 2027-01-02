package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
)

func buildPlatformRepositoryActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "repo_read",
			Category:    "repository",
			Description: "Read repository source through the configured GitHub App (read-only): mode=apps lists configured GitHub Apps, mode=repos lists accessible (including private) repositories, mode=branches lists branches, mode=compose lists Compose manifest paths in a repo ref, mode=tree lists files, mode=file returns file content. appId defaults to the sole configured GitHub App.",
			InputSchema: objSchema(map[string]any{
				"mode":  enumProp("Read mode (default file)", "apps", "file", "tree", "repos", "branches", "compose"),
				"appId": strProp("Optional GitHub App ID (defaults when only one app is configured)"),
				"owner": strProp("Repository owner (required for file/tree/branches/compose)"),
				"repo":  strProp("Repository name (required for file/tree/branches/compose)"),
				"path":  strProp("File path within the repository (for mode=file)"),
				"ref":   strProp("Optional branch, tag, or commit SHA (defaults to HEAD)"),
			}),
			Permission: auth.PermissionCreateServices,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot browse global GitHub App repositories", ErrForbidden)
				}
				var in struct {
					Mode  string `json:"mode"`
					AppID string `json:"appId"`
					Owner string `json:"owner"`
					Repo  string `json:"repo"`
					Path  string `json:"path"`
					Ref   string `json:"ref"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if deps.GitHubApps == nil {
					return nil, errors.New("github app service unavailable")
				}
				mode := strings.ToLower(strings.TrimSpace(in.Mode))
				if mode == "" {
					mode = "file"
				}
				if mode == "apps" {
					apps, err := deps.GitHubApps.List(ctx)
					if err != nil {
						return nil, err
					}
					out := make([]map[string]any, 0, len(apps))
					for _, a := range apps {
						out = append(out, map[string]any{
							"id":             a.ID,
							"name":           a.Name,
							"slug":           a.Slug,
							"appId":          a.AppID,
							"ownerLogin":     a.OwnerLogin,
							"installationId": a.InstallationID,
							"connected":      a.Connected,
							"htmlUrl":        a.HTMLURL,
							"installUrl":     a.InstallURL,
							"createdAt":      formatTimeISO(a.CreatedAt),
						})
					}
					return map[string]any{"mode": "apps", "apps": out}, nil
				}
				appID := strings.TrimSpace(in.AppID)
				if appID == "" {
					apps, err := deps.GitHubApps.List(ctx)
					if err != nil {
						return nil, err
					}
					switch len(apps) {
					case 0:
						return nil, errors.New("no GitHub App is configured")
					case 1:
						appID = apps[0].ID
					default:
						ids := make([]string, 0, len(apps))
						for _, a := range apps {
							ids = append(ids, a.ID+"="+a.Name)
						}
						return nil, fmt.Errorf("%w: multiple GitHub Apps configured (%s); pass appId", ErrBadInput, strings.Join(ids, ", "))
					}
				}
				switch mode {
				case "repos":
					repos, err := deps.GitHubApps.ListRepositories(ctx, appID)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "repos", "appId": appID, "repositories": repos}, nil
				case "branches":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=branches", ErrBadInput)
					}
					branches, err := deps.GitHubApps.ListBranches(ctx, appID, in.Owner, in.Repo)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "branches", "appId": appID, "owner": in.Owner, "repo": in.Repo, "branches": branches}, nil
				case "compose":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=compose", ErrBadInput)
					}
					tree, err := deps.GitHubApps.GetRepositoryTree(ctx, appID, in.Owner, in.Repo, in.Ref)
					if err != nil {
						return nil, err
					}
					paths := make([]string, 0)
					for _, entry := range tree.Entries {
						if entry.Type != "" && entry.Type != "blob" && entry.Type != "file" {
							continue
						}
						if isComposeManifestPath(entry.Path) {
							paths = append(paths, entry.Path)
						}
					}
					sort.Strings(paths)
					return map[string]any{
						"mode":         "compose",
						"appId":        appID,
						"owner":        in.Owner,
						"repo":         in.Repo,
						"ref":          tree.Ref,
						"truncated":    tree.Truncated,
						"composeFiles": paths,
					}, nil
				case "tree":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=tree", ErrBadInput)
					}
					tree, err := deps.GitHubApps.GetRepositoryTree(ctx, appID, in.Owner, in.Repo, in.Ref)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "tree", "appId": appID, "owner": in.Owner, "repo": in.Repo, "tree": tree}, nil
				case "file":
					if strings.TrimSpace(in.Owner) == "" || strings.TrimSpace(in.Repo) == "" {
						return nil, fmt.Errorf("%w: owner and repo are required for mode=file", ErrBadInput)
					}
					if strings.TrimSpace(in.Path) == "" {
						return nil, fmt.Errorf("%w: path is required for mode=file", ErrBadInput)
					}
					file, err := deps.GitHubApps.GetRepositoryFile(ctx, appID, in.Owner, in.Repo, in.Path, in.Ref)
					if err != nil {
						return nil, err
					}
					return map[string]any{"mode": "file", "appId": appID, "owner": in.Owner, "repo": in.Repo, "file": file}, nil
				default:
					return nil, fmt.Errorf("%w: mode must be apps, file, tree, repos, branches, or compose", ErrBadInput)
				}
			},
		},
	}
}
