package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/credentials"
)

func buildPlatformCredentialsActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "credentials_list",
			Category:    "credentials",
			Description: "List configured SSH keys, Git tokens, container registries, secrets, and GitHub Apps (metadata only, no secret values).",
			InputSchema: objSchema(nil),
			Permission:  auth.PermissionViewMonitoring,
			RiskLevel:   RiskRead,
			Run: func(ctx context.Context, _ Caller, _ json.RawMessage) (any, error) {
				out := map[string]any{}
				if deps.Credentials != nil {
					if keys, err := deps.Credentials.ListSSHKeys(ctx); err == nil {
						meta := make([]map[string]any, 0, len(keys))
						for _, k := range keys {
							meta = append(meta, map[string]any{"id": k.ID, "name": k.Name, "type": k.Type, "fingerprint": k.Fingerprint, "createdAt": formatTimeISO(k.CreatedAt)})
						}
						out["sshKeys"] = meta
					}
					if tokens, err := deps.Credentials.ListGitTokens(ctx); err == nil {
						meta := make([]map[string]any, 0, len(tokens))
						for _, t := range tokens {
							meta = append(meta, map[string]any{"id": t.ID, "name": t.Name, "provider": t.Provider, "username": t.Username, "createdAt": formatTimeISO(t.CreatedAt)})
						}
						out["gitTokens"] = meta
					}
					if regs, err := deps.Credentials.ListRegistries(ctx); err == nil {
						meta := make([]map[string]any, 0, len(regs))
						for _, reg := range regs {
							meta = append(meta, map[string]any{"id": reg.ID, "name": reg.Name, "url": reg.URL, "username": reg.Username, "createdAt": formatTimeISO(reg.CreatedAt)})
						}
						out["registries"] = meta
					}
					if secs, err := deps.Credentials.ListSecrets(ctx); err == nil {
						meta := make([]map[string]any, 0, len(secs))
						for _, s := range secs {
							meta = append(meta, map[string]any{"id": s.ID, "name": s.Name, "driver": s.Driver, "createdAt": formatTimeISO(s.CreatedAt)})
						}
						out["secrets"] = meta
					}
				}
				if deps.GitHubApps != nil {
					if apps, err := deps.GitHubApps.List(ctx); err == nil {
						meta := make([]map[string]any, 0, len(apps))
						for _, a := range apps {
							meta = append(meta, map[string]any{"id": a.ID, "name": a.Name, "slug": a.Slug, "ownerLogin": a.OwnerLogin, "installationId": a.InstallationID})
						}
						out["githubApps"] = meta
					}
				}
				return out, nil
			},
		},
		{
			Name:        "credentials_manage",
			Category:    "credentials",
			Description: "Create, rotate, or delete SSH keys, Git tokens, container registries, or Podman secrets. Responses are metadata-only and never include secret values.",
			InputSchema: objSchema(map[string]any{
				"action":      enumProp("Credential action", "create", "rotate", "delete"),
				"kind":        enumProp("Credential kind", "sshKey", "gitToken", "registry", "secret"),
				"id":          strProp("Credential ID (required for rotate/delete)"),
				"name":        strProp("Credential name"),
				"publicKey":   strProp("SSH public key (optional; pair with privateKey)"),
				"privateKey":  strProp("SSH private key PEM (optional; if omitted a keypair is generated)"),
				"provider":    strProp("Git provider: github, gitlab, gitea, forgejo, or custom"),
				"baseUrl":     strProp("Optional self-hosted Git instance base URL (e.g. https://git.example.com)"),
				"username":    strProp("Git/registry username"),
				"url":         strProp("Registry URL"),
				"token":       strProp("Git access token or registry token"),
				"secretValue": strProp("Podman secret value"),
				"driver":      strProp("Podman secret driver (default file)"),
			}, "action", "kind"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: false,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot manage global credentials", ErrForbidden)
				}
				if deps.Credentials == nil {
					return nil, errors.New("credentials service unavailable")
				}
				var in struct {
					Action      string `json:"action"`
					Kind        string `json:"kind"`
					ID          string `json:"id"`
					Name        string `json:"name"`
					PublicKey   string `json:"publicKey"`
					PrivateKey  string `json:"privateKey"`
					Provider    string `json:"provider"`
					BaseURL     string `json:"baseUrl"`
					Username    string `json:"username"`
					URL         string `json:"url"`
					Token       string `json:"token"`
					SecretValue string `json:"secretValue"`
					Driver      string `json:"driver"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				action := strings.ToLower(strings.TrimSpace(in.Action))
				kind := strings.TrimSpace(in.Kind)
				switch kind {
				case "sshKey", "gitToken", "registry", "secret":
				default:
					return nil, fmt.Errorf("%w: kind must be sshKey, gitToken, registry, or secret", ErrBadInput)
				}
				create := func(name string) (map[string]any, error) {
					name = strings.TrimSpace(name)
					switch kind {
					case "sshKey":
						if name == "" {
							return nil, fmt.Errorf("%w: name is required", ErrBadInput)
						}
						if (strings.TrimSpace(in.PublicKey) == "") != (strings.TrimSpace(in.PrivateKey) == "") {
							return nil, fmt.Errorf("%w: publicKey and privateKey must be provided together", ErrBadInput)
						}
						var key credentials.SSHKey
						if strings.TrimSpace(in.PublicKey) != "" {
							key = credentials.SSHKey{Name: name, PublicKey: in.PublicKey, PrivateKey: in.PrivateKey}
						} else {
							generated, err := deps.Credentials.GenerateSSHKeyPair(ctx, name)
							if err != nil {
								return nil, err
							}
							key = *generated
						}
						saved, err := deps.Credentials.CreateSSHKey(ctx, key)
						if err != nil {
							return nil, err
						}
						return credentialSSHKeyMeta(*saved, true), nil
					case "gitToken":
						saved, err := deps.Credentials.CreateGitToken(ctx, credentials.GitToken{
							Name: name, Provider: in.Provider, BaseURL: in.BaseURL, Username: in.Username, Token: in.Token,
						})
						if err != nil {
							return nil, err
						}
						return credentialGitTokenMeta(*saved), nil
					case "registry":
						saved, err := deps.Credentials.CreateRegistry(ctx, credentials.ContainerRegistry{
							Name: name, URL: in.URL, Username: in.Username, Token: in.Token,
						})
						if err != nil {
							return nil, err
						}
						return credentialRegistryMeta(*saved), nil
					default:
						saved, err := deps.Credentials.CreateSecret(ctx, credentials.Secret{
							Name: name, Value: in.SecretValue, Driver: in.Driver,
						})
						if err != nil {
							return nil, err
						}
						return credentialSecretMeta(*saved), nil
					}
				}
				deleteByID := func(id string) error {
					switch kind {
					case "sshKey":
						return deps.Credentials.DeleteSSHKey(ctx, id)
					case "gitToken":
						return deps.Credentials.DeleteGitToken(ctx, id)
					case "registry":
						return deps.Credentials.DeleteRegistry(ctx, id)
					default:
						return deps.Credentials.DeleteSecret(ctx, id)
					}
				}
				findName := func(id string) (string, bool) {
					switch kind {
					case "sshKey":
						keys, err := deps.Credentials.ListSSHKeys(ctx)
						if err == nil {
							for _, k := range keys {
								if k.ID == id {
									return k.Name, true
								}
							}
						}
					case "gitToken":
						tokens, err := deps.Credentials.ListGitTokens(ctx)
						if err == nil {
							for _, t := range tokens {
								if t.ID == id {
									return t.Name, true
								}
							}
						}
					case "registry":
						regs, err := deps.Credentials.ListRegistries(ctx)
						if err == nil {
							for _, r := range regs {
								if r.ID == id {
									return r.Name, true
								}
							}
						}
					case "secret":
						secs, err := deps.Credentials.ListSecrets(ctx)
						if err == nil {
							for _, s := range secs {
								if s.ID == id {
									return s.Name, true
								}
							}
						}
					}
					return "", false
				}
				switch action {
				case "create":
					return create(in.Name)
				case "delete":
					if !caller.HasPermission(auth.PermissionDeleteServices) && !caller.HasPermission(auth.PermissionDeleteProjects) {
						return nil, fmt.Errorf("%w: deleting global credentials requires delete permissions", ErrForbidden)
					}
					id := strings.TrimSpace(in.ID)
					if id == "" {
						return nil, fmt.Errorf("%w: id is required", ErrBadInput)
					}
					if err := deleteByID(id); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "kind": kind, "id": id}, nil
				case "rotate":
					id := strings.TrimSpace(in.ID)
					if id == "" {
						return nil, fmt.Errorf("%w: id is required", ErrBadInput)
					}
					oldName, ok := findName(id)
					if !ok {
						return nil, errors.New("credential not found")
					}
					name := strings.TrimSpace(in.Name)
					if name == "" {
						name = oldName
					}
					// Preserve existing credential metadata when rotating with only a new secret.
					switch kind {
					case "gitToken":
						if old, err := deps.Credentials.GetGitToken(ctx, id); err == nil && old != nil {
							if in.Provider == "" {
								in.Provider = old.Provider
							}
							if in.Username == "" {
								in.Username = old.Username
							}
						}
					case "registry":
						if old, err := deps.Credentials.GetRegistry(ctx, id); err == nil && old != nil {
							if in.URL == "" {
								in.URL = old.URL
							}
							if in.Username == "" {
								in.Username = old.Username
							}
						}
					case "secret":
						if secs, err := deps.Credentials.ListSecrets(ctx); err == nil {
							for _, sec := range secs {
								if sec.ID == id && in.Driver == "" {
									in.Driver = sec.Driver
								}
							}
						}
					}
					// Podman secret names must be unique in the daemon store, so
					// rotate in place validates the new value before removing the old secret.
					if kind == "secret" && name == oldName {
						if strings.TrimSpace(in.SecretValue) == "" {
							return nil, fmt.Errorf("%w: secretValue is required to rotate a secret", ErrBadInput)
						}
						if err := deleteByID(id); err != nil {
							return nil, err
						}
						return create(name)
					}
					created, err := create(name)
					if err != nil {
						return nil, err
					}
					if err := deleteByID(id); err != nil {
						if newID, _ := created["id"].(string); newID != "" {
							_ = deleteByID(newID)
						}
						return nil, err
					}
					return created, nil
				default:
					return nil, fmt.Errorf("%w: action must be create, rotate, or delete", ErrBadInput)
				}
			},
		},
		{
			Name:        "git_providers_browse",
			Category:    "credentials",
			Description: "List Git providers (metadata only), test credentials (admin only), or browse repositories and branches on GitHub, GitLab, Gitea, and Forgejo.",
			InputSchema: objSchema(map[string]any{
				"action":       enumProp("Operation", "list", "test", "repos", "branches"),
				"credentialId": strProp("Git provider token ID (for test/repos/branches)"),
				"query":        strProp("Optional search filter (for repos)"),
				"repo":         strProp("Repository full name, e.g. owner/repo (for branches)"),
			}, "action"),
			Permission: auth.PermissionCreateServices,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if deps.Credentials == nil {
					return nil, errors.New("credentials service unavailable")
				}
				var in struct {
					Action       string `json:"action"`
					CredentialID string `json:"credentialId"`
					Query        string `json:"query"`
					Repo         string `json:"repo"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					tokens, err := deps.Credentials.ListGitTokens(ctx)
					if err != nil {
						return nil, err
					}
					meta := make([]map[string]any, 0, len(tokens))
					for _, t := range tokens {
						meta = append(meta, map[string]any{"id": t.ID, "name": t.Name, "provider": t.Provider, "baseUrl": t.BaseURL, "username": t.Username})
					}
					return map[string]any{"providers": meta}, nil
				case "test":
					if caller.User == nil || !caller.User.IsAdmin() || caller.IsProjectScopedToken() {
						return nil, fmt.Errorf("%w: administrator privileges required", ErrForbidden)
					}
					user, err := deps.Credentials.TestGitToken(ctx, in.CredentialID)
					if err != nil {
						return map[string]any{"ok": false, "error": err.Error()}, nil
					}
					return map[string]any{"ok": true, "username": user}, nil
				case "repos":
					repos, err := deps.Credentials.ListGitRepos(ctx, in.CredentialID, in.Query)
					if err != nil {
						return nil, err
					}
					return map[string]any{"repos": repos}, nil
				case "branches":
					branches, err := deps.Credentials.ListGitBranches(ctx, in.CredentialID, in.Repo)
					if err != nil {
						return nil, err
					}
					return map[string]any{"branches": branches}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, test, repos, or branches", ErrBadInput)
				}
			},
		},
	}
}
