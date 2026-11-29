package githubapp

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cachedInstallToken struct {
	token     string
	expiresAt time.Time
}

// Client handles GitHub App JWT signing, manifest conversion, installation
// access tokens, and repository/branch discovery.
type Client struct {
	apiBase    string
	webBase    string
	httpClient *http.Client

	mu         sync.Mutex
	tokenCache map[string]cachedInstallToken
}

// NewClient creates a GitHub App API client targeting api.github.com.
func NewClient() *Client {
	return &Client{
		apiBase:    "https://api.github.com",
		webBase:    "https://github.com",
		httpClient: &http.Client{Timeout: 20 * time.Second},
		tokenCache: make(map[string]cachedInstallToken),
	}
}

// SignAppJWT builds an RS256 JWT signed by the GitHub App's RSA private key.
// Uses ClientID as `iss` when present, falling back to numeric AppID per GitHub docs.
func SignAppJWT(appID int64, clientID, pemKey string) (string, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemKey)))
	if block == nil {
		return "", errors.New("invalid PEM private key")
	}

	var rsaKey *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		rsaKey = k
	} else if anyKey, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if k, ok := anyKey.(*rsa.PrivateKey); ok {
			rsaKey = k
		} else {
			return "", errors.New("private key is not RSA")
		}
	} else {
		return "", fmt.Errorf("parse RSA private key: %w", err)
	}

	issuer := strings.TrimSpace(clientID)
	if issuer == "" {
		issuer = strconv.FormatInt(appID, 10)
	}
	now := time.Now().Unix()
	headerB64 := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{
		"iat": now - 60,
		"exp": now + 540, // 9 minutes (GitHub maximum is 10m)
		"iss": issuer,
	})
	if err != nil {
		return "", err
	}
	claimsB64 := base64.RawURLEncoding.EncodeToString(claims)
	signingInput := headerB64 + "." + claimsB64

	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign app JWT: %w", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

type manifestConversionResponse struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	WebhookSecret string `json:"webhook_secret"`
	PEM           string `json:"pem"`
	HTMLURL       string `json:"html_url"`
	Owner         struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"owner"`
}

// ExchangeManifestCode converts the temporary GitHub App manifest `code`
// into permanent App credentials via POST /app-manifests/{code}/conversions.
func (c *Client) ExchangeManifestCode(ctx context.Context, code string) (*GitHubApp, error) {
	cleanCode := strings.TrimSpace(code)
	if cleanCode == "" {
		return nil, errors.New("missing manifest code")
	}
	u := fmt.Sprintf("%s/app-manifests/%s/conversions", strings.TrimRight(c.apiBase, "/"), url.PathEscape(cleanCode))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GoPod-GitHubApp")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("github manifest conversion failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed manifestConversionResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode manifest conversion response: %w", err)
	}
	if parsed.ID == 0 || parsed.PEM == "" {
		return nil, errors.New("incomplete GitHub App credentials returned by GitHub")
	}

	return &GitHubApp{
		Name:             parsed.Name,
		Slug:             parsed.Slug,
		AppID:            parsed.ID,
		ClientID:         parsed.ClientID,
		ClientSecret:     parsed.ClientSecret,
		WebhookSecret:    parsed.WebhookSecret,
		PrivateKey:       parsed.PEM,
		HTMLURL:          parsed.HTMLURL,
		OwnerLogin:       parsed.Owner.Login,
		OwnerType:        parsed.Owner.Type,
		HasPrivateKey:    true,
		HasWebhookSecret: parsed.WebhookSecret != "",
	}, nil
}

type githubInstallation struct {
	ID      int64 `json:"id"`
	Account struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"account"`
}

// GetInstallations fetches the installations for a GitHub App using an App JWT.
func (c *Client) GetInstallations(ctx context.Context, app *GitHubApp) ([]githubInstallation, error) {
	jwtToken, err := SignAppJWT(app.AppID, app.ClientID, app.PrivateKey)
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("%s/app/installations", strings.TrimRight(c.apiBase, "/"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GoPod-GitHubApp")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch app installations failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out []githubInstallation
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetInstallationToken returns a short-lived `ghs_...` installation access token,
// using a short in-memory cache so burst builds/fetches avoid extra roundtrips.
func (c *Client) GetInstallationToken(ctx context.Context, app *GitHubApp) (string, error) {
	if app == nil {
		return "", errors.New("github app is nil")
	}
	if app.SecretError || app.PrivateKey == "" {
		return "", errors.New("github app private key is unavailable")
	}
	if app.InstallationID <= 0 {
		return "", errors.New("github app is not installed on any account yet")
	}

	cacheKey := fmt.Sprintf("%s:%d", app.ID, app.InstallationID)
	c.mu.Lock()
	if entry, ok := c.tokenCache[cacheKey]; ok && time.Now().Add(2*time.Minute).Before(entry.expiresAt) {
		c.mu.Unlock()
		return entry.token, nil
	}
	c.mu.Unlock()

	jwtToken, err := SignAppJWT(app.AppID, app.ClientID, app.PrivateKey)
	if err != nil {
		return "", err
	}
	u := fmt.Sprintf("%s/app/installations/%d/access_tokens", strings.TrimRight(c.apiBase, "/"), app.InstallationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GoPod-GitHubApp")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("create installation token failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	if parsed.Token == "" {
		return "", errors.New("empty installation token returned by GitHub")
	}
	exp := parsed.ExpiresAt
	if exp.IsZero() {
		exp = time.Now().Add(45 * time.Minute)
	}
	c.mu.Lock()
	c.tokenCache[cacheKey] = cachedInstallToken{token: parsed.Token, expiresAt: exp}
	c.mu.Unlock()
	return parsed.Token, nil
}

// ListRepositories lists repositories accessible to the GitHub App's installation.
func (c *Client) ListRepositories(ctx context.Context, app *GitHubApp) ([]GitHubRepository, error) {
	token, err := c.GetInstallationToken(ctx, app)
	if err != nil {
		return nil, err
	}
	var all []GitHubRepository
	for page := 1; page <= 5; page++ {
		u := fmt.Sprintf("%s/installation/repositories?per_page=100&page=%d", strings.TrimRight(c.apiBase, "/"), page)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "GoPod-GitHubApp")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("list installation repositories failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		var payload struct {
			Repositories []struct {
				ID            int64  `json:"id"`
				Name          string `json:"name"`
				FullName      string `json:"full_name"`
				Private       bool   `json:"private"`
				CloneURL      string `json:"clone_url"`
				SSHURL        string `json:"ssh_url"`
				DefaultBranch string `json:"default_branch"`
				Owner         struct {
					Login string `json:"login"`
				} `json:"owner"`
			} `json:"repositories"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, err
		}
		for _, r := range payload.Repositories {
			all = append(all, GitHubRepository{
				ID:            r.ID,
				Name:          r.Name,
				FullName:      r.FullName,
				Owner:         r.Owner.Login,
				Private:       r.Private,
				CloneURL:      r.CloneURL,
				SSHURL:        r.SSHURL,
				DefaultBranch: r.DefaultBranch,
			})
		}
		if len(payload.Repositories) < 100 {
			break
		}
	}
	if all == nil {
		all = []GitHubRepository{}
	}
	return all, nil
}

// ListBranches lists branches of a repository accessible to the GitHub App installation.
func (c *Client) ListBranches(ctx context.Context, app *GitHubApp, owner, repo string) ([]GitHubBranch, error) {
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(repo) == "" {
		return nil, errors.New("owner and repo are required")
	}
	token, err := c.GetInstallationToken(ctx, app)
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("%s/repos/%s/%s/branches?per_page=100", strings.TrimRight(c.apiBase, "/"), url.PathEscape(owner), url.PathEscape(repo))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GoPod-GitHubApp")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("list branches failed (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var branches []GitHubBranch
	if err := json.Unmarshal(raw, &branches); err != nil {
		return nil, err
	}
	if branches == nil {
		branches = []GitHubBranch{}
	}
	return branches, nil
}
