package githubapp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// PushTarget describes a service that should be evaluated on a GitHub App push event.
type PushTarget struct {
	ServiceID   string
	ServiceName string
	GithubAppID string
	Repo        string // clone URL or owner/repo
	GithubOwner string
	GithubRepo  string
	Branch      string
	AutoDeploy  bool
	WatchPaths  string
}

// PushDispatcher abstracts service discovery & deploy queueing so githubapp
// stays decoupled from the services package.
type PushDispatcher interface {
	ListGitHubAppTargets(ctx context.Context, appID string) ([]PushTarget, error)
	TriggerGitHubAppDeploy(ctx context.Context, serviceID, branch, commit string) error
}

// Service manages GitHub App lifecycle, manifest registration, installation tokens,
// and incoming GitHub App webhook verification.
type Service struct {
	repo       Repository
	client     *Client
	dispatcher PushDispatcher

	stateMu sync.Mutex
	states  map[string]time.Time

	dedupeMu sync.Mutex
	seen     map[string]time.Time
}

// NewService constructs a GitHub App service.
func NewService(repo Repository, client *Client) *Service {
	if client == nil {
		client = NewClient()
	}
	return &Service{
		repo:   repo,
		client: client,
		states: make(map[string]time.Time),
		seen:   make(map[string]time.Time),
	}
}

// SetDispatcher configures the push webhook deploy dispatcher.
func (s *Service) SetDispatcher(d PushDispatcher) {
	s.dispatcher = d
}

// List returns all registered GitHub Apps (secrets omitted).
func (s *Service) List(ctx context.Context) ([]GitHubApp, error) {
	return s.repo.List(ctx)
}

// Delete removes a registered GitHub App.
func (s *Service) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

// GetCloneToken mints an installation token for cloning a private Git repository.
func (s *Service) GetCloneToken(ctx context.Context, appID string) (string, error) {
	app, err := s.repo.Get(ctx, appID)
	if err != nil {
		return "", err
	}
	if app == nil {
		return "", fmt.Errorf("github app %s not found", appID)
	}
	return s.client.GetInstallationToken(ctx, app)
}

var orgSlugRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isPrivateLANIP(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return false
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

// CreateManifest generates the GitHub App Manifest payload and
// CSRF state token for submitting to GitHub's manifest registration page.
func (s *Service) CreateManifest(origin, appName, org string) (*ManifestSetup, error) {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("valid public or local origin URL is required")
	}
	baseOrigin := u.Scheme + "://" + u.Host

	name := strings.TrimSpace(appName)
	if name == "" {
		name = fmt.Sprintf("gopod-%s", time.Now().Format("20060102-1504"))
	}

	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	state := hex.EncodeToString(b[:])

	now := time.Now().UTC()
	expiresAt := now.Add(20 * time.Minute)
	if ss, ok := s.repo.(StateStore); ok {
		if err := ss.SaveState(context.Background(), state, expiresAt); err != nil {
			return nil, fmt.Errorf("persist manifest state: %w", err)
		}
	} else {
		s.stateMu.Lock()
		for k, exp := range s.states {
			if now.After(exp) {
				delete(s.states, k)
			}
		}
		s.states[state] = expiresAt
		s.stateMu.Unlock()
	}

	callbackURL := baseOrigin + "/api/github-app/callback"
	manifest := map[string]any{
		"name":            name,
		"url":             baseOrigin,
		"redirect_url":    callbackURL,
		"callback_urls":   []string{callbackURL},
		"setup_url":       baseOrigin + "/api/github-app/install-callback",
		"setup_on_update": true,
		"public":          false,
		"default_permissions": map[string]string{
			"contents": "read",
			"metadata": "read",
		},
	}
	// GitHub rejects unreachable hook_attributes.url values (e.g. localhost), and
	// private LAN IPs cannot receive webhooks from GitHub servers anyway. Omit
	// webhooks on loopback/private-LAN origins so manifest registration works
	// immediately for repo browsing and cloning; public domains/tunnels get active
	// push webhooks.
	if !isLoopbackHost(u.Hostname()) && !isPrivateLANIP(u.Hostname()) {
		manifest["hook_attributes"] = map[string]any{
			"url":    baseOrigin + "/api/webhooks/github-app",
			"active": true,
		}
		manifest["default_events"] = []string{"push"}
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}

	actionBase := strings.TrimRight(s.client.webBase, "/")
	actionURL := fmt.Sprintf("%s/settings/apps/new?state=%s", actionBase, url.QueryEscape(state))
	cleanOrg := strings.TrimSpace(org)
	if cleanOrg != "" {
		if !orgSlugRe.MatchString(cleanOrg) {
			return nil, errors.New("invalid GitHub organization name")
		}
		actionURL = fmt.Sprintf("%s/organizations/%s/settings/apps/new?state=%s", actionBase, url.PathEscape(cleanOrg), url.QueryEscape(state))
	}

	return &ManifestSetup{
		ActionURL: actionURL,
		Manifest:  string(rawManifest),
		State:     state,
	}, nil
}

func (s *Service) consumeState(ctx context.Context, state string) bool {
	clean := strings.TrimSpace(state)
	if clean == "" {
		return false
	}
	if ss, ok := s.repo.(StateStore); ok {
		valid, err := ss.ConsumeState(ctx, clean)
		return err == nil && valid
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	exp, ok := s.states[clean]
	if !ok {
		return false
	}
	delete(s.states, clean)
	return time.Now().Before(exp)
}

// CompleteManifestCallback validates CSRF state, exchanges GitHub's manifest `code`,
// persists encrypted credentials, and returns the created GitHubApp.
func (s *Service) CompleteManifestCallback(ctx context.Context, code, state string) (*GitHubApp, error) {
	if !s.consumeState(ctx, state) {
		return nil, errors.New("invalid or expired GitHub App registration state")
	}
	app, err := s.client.ExchangeManifestCode(ctx, code)
	if err != nil {
		return nil, err
	}
	var idBytes [6]byte
	_, _ = rand.Read(idBytes[:])
	app.ID = "ghapp-" + hex.EncodeToString(idBytes[:])
	if err := s.repo.Create(ctx, *app); err != nil {
		return nil, err
	}
	return s.repo.Get(ctx, app.ID)
}

// SyncInstallations queries GitHub for installations of the registered app
// and records the installation ID in SQLite.
func (s *Service) SyncInstallations(ctx context.Context, id string, explicitInstallationID int64) (*GitHubApp, error) {
	app, err := s.repo.Get(ctx, id)
	if err != nil || app == nil {
		return app, err
	}
	if explicitInstallationID > 0 {
		if err := s.repo.UpdateInstallation(ctx, id, explicitInstallationID, app.OwnerLogin, app.OwnerType); err != nil {
			return nil, err
		}
		return s.repo.Get(ctx, id)
	}
	installs, err := s.client.GetInstallations(ctx, app)
	if err != nil {
		return nil, err
	}
	if len(installs) > 0 {
		inst := installs[0]
		if err := s.repo.UpdateInstallation(ctx, id, inst.ID, inst.Account.Login, inst.Account.Type); err != nil {
			return nil, err
		}
	}
	return s.repo.Get(ctx, id)
}

// AttachInstallationByID associates an installation_id received via setup_url callback
// with the latest pending GitHub App or matching app.
func (s *Service) AttachInstallationByID(ctx context.Context, installationID int64) error {
	if installationID <= 0 {
		return errors.New("invalid installation_id")
	}
	apps, err := s.repo.List(ctx)
	if err != nil {
		return err
	}
	for _, a := range apps {
		installs, err := s.client.GetInstallations(ctx, &a)
		if err != nil {
			continue
		}
		for _, inst := range installs {
			if inst.ID == installationID {
				return s.repo.UpdateInstallation(ctx, a.ID, installationID, inst.Account.Login, inst.Account.Type)
			}
		}
	}
	return errors.New("no registered GitHub App matches this installation")
}

// ListRepositories returns repositories accessible to the specified GitHub App.
func (s *Service) ListRepositories(ctx context.Context, id string) ([]GitHubRepository, error) {
	app, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, errors.New("github app not found")
	}
	return s.client.ListRepositories(ctx, app)
}

// ListBranches returns branches of owner/repo accessible to the specified GitHub App.
func (s *Service) ListBranches(ctx context.Context, id, owner, repo string) ([]GitHubBranch, error) {
	app, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, errors.New("github app not found")
	}
	return s.client.ListBranches(ctx, app, owner, repo)
}

// GetRepositoryFile reads a single file from owner/repo using the specified GitHub App.
func (s *Service) GetRepositoryFile(ctx context.Context, id, owner, repo, path, ref string) (*RepositoryFile, error) {
	app, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, errors.New("github app not found")
	}
	return s.client.GetRepositoryFile(ctx, app, owner, repo, path, ref)
}

// GetRepositoryTree returns the recursive file tree of owner/repo for a ref.
func (s *Service) GetRepositoryTree(ctx context.Context, id, owner, repo, ref string) (*RepositoryTree, error) {
	app, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if app == nil {
		return nil, errors.New("github app not found")
	}
	return s.client.GetRepositoryTree(ctx, app, owner, repo, ref)
}

// VerifySignature validates GitHub's `X-Hub-Signature-256: sha256=...` HMAC header.
func VerifySignature(secret, sigHeader string, body []byte) error {
	if strings.TrimSpace(secret) == "" {
		return errors.New("github app webhook secret is unavailable")
	}
	sig := strings.TrimSpace(sigHeader)
	if !strings.HasPrefix(strings.ToLower(sig), "sha256=") {
		return errors.New("missing sha256 webhook signature")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected)) {
		return errors.New("invalid GitHub App webhook signature")
	}
	return nil
}

type githubAppWebhookPayload struct {
	Action       string `json:"action"`
	Ref          string `json:"ref"`
	Before       string `json:"before"`
	After        string `json:"after"`
	Deleted      bool   `json:"deleted"`
	Installation struct {
		ID      int64 `json:"id"`
		Account struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"account"`
	} `json:"installation"`
	Repository struct {
		FullName string `json:"full_name"`
		CloneURL string `json:"clone_url"`
		HTMLURL  string `json:"html_url"`
	} `json:"repository"`
	HeadCommit *struct {
		Message  string   `json:"message"`
		Added    []string `json:"added"`
		Modified []string `json:"modified"`
		Removed  []string `json:"removed"`
	} `json:"head_commit"`
	Commits []struct {
		Message  string   `json:"message"`
		Added    []string `json:"added"`
		Modified []string `json:"modified"`
		Removed  []string `json:"removed"`
	} `json:"commits"`
}

// WebhookResult summarizes how an incoming GitHub App webhook delivery was handled.
type WebhookResult struct {
	Status    string   `json:"status"`
	Message   string   `json:"message"`
	Triggered []string `json:"triggered,omitempty"`
}

func (s *Service) firstSeenDelivery(deliveryID string) bool {
	if deliveryID == "" {
		return true
	}
	s.dedupeMu.Lock()
	defer s.dedupeMu.Unlock()
	now := time.Now()
	for k, exp := range s.seen {
		if now.After(exp) {
			delete(s.seen, k)
		}
	}
	if _, ok := s.seen[deliveryID]; ok {
		return false
	}
	s.seen[deliveryID] = now.Add(10 * time.Minute)
	return true
}

// HandleWebhook verifies the GitHub App signature, handles ping/installation updates,
// and triggers deployments for matching push-tracked services.
func (s *Service) HandleWebhook(ctx context.Context, event, deliveryID, sig256 string, targetAppID int64, body []byte) (*WebhookResult, int, error) {
	var payload githubAppWebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, 400, errors.New("invalid webhook JSON payload")
	}

	var app *GitHubApp
	var err error
	if targetAppID > 0 {
		app, err = s.repo.GetByAppID(ctx, targetAppID)
	}
	if app == nil && payload.Installation.ID > 0 {
		app, err = s.repo.GetByInstallationID(ctx, payload.Installation.ID)
	}
	if err != nil {
		return nil, 500, err
	}
	if app == nil {
		// Fall back to matching against registered apps if target header wasn't set.
		apps, listErr := s.repo.List(ctx)
		if listErr == nil {
			for i := range apps {
				if VerifySignature(apps[i].WebhookSecret, sig256, body) == nil {
					app = &apps[i]
					break
				}
			}
		}
	}
	if app == nil {
		return nil, 401, errors.New("unknown GitHub App installation")
	}
	if app.SecretError {
		return nil, 503, errors.New("GitHub App webhook secret is unavailable")
	}
	if err := VerifySignature(app.WebhookSecret, sig256, body); err != nil {
		return nil, 401, err
	}

	if !s.firstSeenDelivery(deliveryID) {
		return &WebhookResult{Status: "ignored", Message: "Duplicate webhook delivery"}, 200, nil
	}

	switch strings.ToLower(strings.TrimSpace(event)) {
	case "ping":
		return &WebhookResult{Status: "ok", Message: "GitHub App webhook active"}, 200, nil
	case "installation":
		if payload.Action == "deleted" {
			_ = s.repo.UpdateInstallation(ctx, app.ID, 0, "", "")
			return &WebhookResult{Status: "ok", Message: "Installation disconnected"}, 200, nil
		}
		if payload.Installation.ID > 0 {
			_ = s.repo.UpdateInstallation(ctx, app.ID, payload.Installation.ID, payload.Installation.Account.Login, payload.Installation.Account.Type)
		}
		return &WebhookResult{Status: "ok", Message: "Installation synced"}, 200, nil
	case "installation_repositories":
		return &WebhookResult{Status: "ok", Message: "Installation repositories updated"}, 200, nil
	case "push":
		// handled below
	default:
		return &WebhookResult{Status: "ignored", Message: fmt.Sprintf("Ignored '%s' event", event)}, 200, nil
	}

	if !strings.HasPrefix(payload.Ref, "refs/heads/") || payload.Deleted {
		return &WebhookResult{Status: "ignored", Message: "Ignored non-branch or delete push"}, 200, nil
	}
	branch := strings.TrimPrefix(payload.Ref, "refs/heads/")
	if hasSkipCommitKeyword(payload) {
		return &WebhookResult{Status: "ignored", Message: "Ignored commit with skip CI marker"}, 200, nil
	}

	if s.dispatcher == nil {
		return &WebhookResult{Status: "ok", Message: "No deploy dispatcher configured"}, 200, nil
	}

	targets, err := s.dispatcher.ListGitHubAppTargets(ctx, app.ID)
	if err != nil {
		return nil, 500, err
	}

	repoNorm := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(payload.Repository.FullName), ".git"))
	changed := collectChangedPaths(payload)
	var triggered []string
	for _, t := range targets {
		if !t.AutoDeploy {
			continue
		}
		targetBranch := strings.TrimSpace(t.Branch)
		if targetBranch == "" {
			targetBranch = "main"
		}
		if branch != targetBranch {
			continue
		}
		if !matchesTargetRepo(repoNorm, t) {
			continue
		}
		if !matchesWatchPaths(t.WatchPaths, changed) {
			continue
		}
		if err := s.dispatcher.TriggerGitHubAppDeploy(ctx, t.ServiceID, branch, payload.After); err == nil {
			triggered = append(triggered, t.ServiceName)
		}
	}

	if len(triggered) == 0 {
		return &WebhookResult{Status: "ignored", Message: fmt.Sprintf("No matching auto-deploy services for %s@%s", repoNorm, branch)}, 200, nil
	}
	return &WebhookResult{
		Status:    "accepted",
		Message:   fmt.Sprintf("Triggered %d deployment(s)", len(triggered)),
		Triggered: triggered,
	}, 202, nil
}

func hasSkipCommitKeyword(p githubAppWebhookPayload) bool {
	check := func(msg string) bool {
		m := strings.ToLower(msg)
		return strings.Contains(m, "[skip ci]") || strings.Contains(m, "[ci skip]") || strings.Contains(m, "[no ci]")
	}
	if p.HeadCommit != nil && check(p.HeadCommit.Message) {
		return true
	}
	for _, c := range p.Commits {
		if check(c.Message) {
			return true
		}
	}
	return false
}

func collectChangedPaths(p githubAppWebhookPayload) []string {
	var paths []string
	if p.HeadCommit != nil {
		paths = append(paths, p.HeadCommit.Added...)
		paths = append(paths, p.HeadCommit.Modified...)
		paths = append(paths, p.HeadCommit.Removed...)
	}
	for _, c := range p.Commits {
		paths = append(paths, c.Added...)
		paths = append(paths, c.Modified...)
		paths = append(paths, c.Removed...)
	}
	return paths
}

func matchesTargetRepo(pushFullNameLower string, t PushTarget) bool {
	if pushFullNameLower == "" {
		return false
	}
	if t.GithubOwner != "" && t.GithubRepo != "" {
		if strings.ToLower(t.GithubOwner+"/"+t.GithubRepo) == pushFullNameLower {
			return true
		}
	}
	raw := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(t.Repo), ".git"))
	return raw == pushFullNameLower || strings.HasSuffix(raw, "/"+pushFullNameLower) || strings.HasSuffix(raw, ":"+pushFullNameLower)
}

func matchesWatchPaths(watchPathsRaw string, changed []string) bool {
	raw := strings.TrimSpace(watchPathsRaw)
	if raw == "" || len(changed) == 0 {
		return true
	}
	patterns := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' })
	var clean []string
	for _, p := range patterns {
		p = strings.TrimSpace(strings.TrimPrefix(p, "/"))
		if p != "" {
			clean = append(clean, p)
		}
	}
	if len(clean) == 0 {
		return true
	}
	for _, ch := range changed {
		norm := strings.TrimPrefix(ch, "/")
		for _, pat := range clean {
			basePat := strings.TrimSuffix(strings.TrimSuffix(pat, "/**"), "/*")
			if strings.HasPrefix(norm, basePat) || norm == pat {
				return true
			}
		}
	}
	return false
}
