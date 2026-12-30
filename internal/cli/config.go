package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Profile stores connection details for one GOPOD server.
type Profile struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// Config is the on-disk CLI configuration (~/.config/gopod/config.json, mode 0600).
type Config struct {
	CurrentProfile string             `json:"currentProfile"`
	Profiles       map[string]Profile `json:"profiles"`
}

// ConfigPath returns the CLI config file path, honoring GOPOD_CONFIG and XDG_CONFIG_HOME.
func ConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("GOPOD_CONFIG")); p != "" {
		return p, nil
	}
	base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "gopod", "config.json"), nil
}

// LoadConfig reads the config file; a missing file yields an empty config.
func LoadConfig() (*Config, error) {
	cfg := &Config{Profiles: map[string]Profile{}}
	path, err := ConfigPath()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(path) //nolint:gosec // path is the user's own config location
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return cfg, err
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	return cfg, nil
}

// SaveConfig writes the config with 0600 permissions (directory 0700).
func SaveConfig(cfg *Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// resolveProfileName picks the profile: flag, then GOPOD_PROFILE, then current, then "default".
func resolveProfileName(flagProfile string, cfg *Config) string {
	if p := strings.TrimSpace(flagProfile); p != "" {
		return p
	}
	if p := strings.TrimSpace(os.Getenv("GOPOD_PROFILE")); p != "" {
		return p
	}
	if cfg != nil && cfg.CurrentProfile != "" {
		return cfg.CurrentProfile
	}
	return "default"
}

// resolveConnection merges flags > env > profile.
func resolveConnection(g *globalFlags, cfg *Config) (url, token string) {
	prof := cfg.Profiles[resolveProfileName(g.profile, cfg)]
	url, token = prof.URL, prof.Token
	if v := strings.TrimSpace(os.Getenv("GOPOD_URL")); v != "" {
		url = v
	}
	if v := strings.TrimSpace(os.Getenv("GOPOD_TOKEN")); v != "" {
		token = v
	}
	if g.url != "" {
		url = g.url
	}
	if g.token != "" {
		token = g.token
	}
	return strings.TrimRight(url, "/"), token
}
