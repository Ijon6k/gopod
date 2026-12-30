package githubapp

import "time"

// GitHubApp represents a registered GitHub App configuration stored in GOPOD.
// Sensitive credentials (ClientSecret, WebhookSecret, PrivateKey) are encrypted
// at rest and never serialized in JSON responses.
type GitHubApp struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Slug             string    `json:"slug"`
	AppID            int64     `json:"appId"`
	ClientID         string    `json:"clientId"`
	ClientSecret     string    `json:"-"`
	WebhookSecret    string    `json:"-"`
	PrivateKey       string    `json:"-"`
	InstallationID   int64     `json:"installationId"`
	HTMLURL          string    `json:"htmlUrl"`
	OwnerLogin       string    `json:"ownerLogin"`
	OwnerType        string    `json:"ownerType"`
	HasPrivateKey    bool      `json:"hasPrivateKey"`
	HasWebhookSecret bool      `json:"hasWebhookSecret"`
	Connected        bool      `json:"connected"`
	InstallURL       string    `json:"installUrl,omitempty"`
	SecretError      bool      `json:"secretError,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// GitHubRepository summarizes a repository accessible to a GitHub App installation.
type GitHubRepository struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	FullName      string `json:"fullName"`
	Owner         string `json:"owner"`
	Private       bool   `json:"private"`
	CloneURL      string `json:"cloneUrl"`
	SSHURL        string `json:"sshUrl"`
	DefaultBranch string `json:"defaultBranch"`
}

// GitHubBranch summarizes a branch returned by GitHub's branches API.
type GitHubBranch struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
}

// RepositoryFile is a single file read through the GitHub App installation.
// Content is UTF-8 text by default; binary files return Encoding "base64" and
// base64-encoded Content.
type RepositoryFile struct {
	Path     string `json:"path"`
	Ref      string `json:"ref,omitempty"`
	SHA      string `json:"sha,omitempty"`
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
	Size     int    `json:"size"`
}

// RepositoryTreeEntry is one entry in a repository's recursive file tree.
type RepositoryTreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	SHA  string `json:"sha,omitempty"`
	Size int    `json:"size,omitempty"`
}

// RepositoryTree is a recursive git tree listing for a ref.
type RepositoryTree struct {
	Ref       string                `json:"ref"`
	SHA       string                `json:"sha,omitempty"`
	Truncated bool                  `json:"truncated"`
	Count     int                   `json:"count"`
	Entries   []RepositoryTreeEntry `json:"entries"`
}

// ManifestSetup is returned by POST /api/github-apps/manifest so the browser
// can submit the form to GitHub's manifest registration page.
type ManifestSetup struct {
	ActionURL string `json:"actionUrl"`
	Manifest  string `json:"manifest"`
	State     string `json:"state"`
}
