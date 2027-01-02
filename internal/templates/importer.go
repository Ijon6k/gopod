package templates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	maxImportBytes     = 1024 * 1024
	maxImportTemplates = 100
)

var blockedImportCIDRs = mustParseCIDRs([]string{
	"0.0.0.0/8",
	"100.64.0.0/10", // RFC 6598 CGNAT (includes Tailscale)
	"192.0.0.0/24",
	"192.0.2.0/24",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
})

func mustParseCIDRs(cidrs []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, ipNet, err := net.ParseCIDR(c)
		if err != nil {
			panic("invalid CIDR " + c + ": " + err.Error())
		}
		out = append(out, ipNet)
	}
	return out
}

// ParseImportedJSON accepts a single template object, an array, or
// {"templates": [...]}. Unknown fields are ignored and common aliases are
// mapped onto the GOPOD template schema.
func ParseImportedJSON(data []byte, defaultOrigin string) ([]Template, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, errors.New("empty template JSON")
	}
	var raw any
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, fmt.Errorf("invalid template JSON: %w", err)
	}
	var list []any
	switch v := raw.(type) {
	case []any:
		list = v
	case map[string]any:
		if nested, ok := v["templates"].([]any); ok {
			list = nested
		} else {
			list = []any{v}
		}
	default:
		return nil, errors.New("template JSON must be an object or array")
	}
	if len(list) > maxImportTemplates {
		return nil, fmt.Errorf("too many templates in import (%d, max %d)", len(list), maxImportTemplates)
	}
	out := make([]Template, 0, len(list))
	for _, entry := range list {
		obj, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		t, err := parseImportedTemplate(obj, defaultOrigin)
		if err != nil {
			if len(list) == 1 {
				return nil, err
			}
			continue
		}
		out = append(out, *t)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no importable templates found (%d entries skipped)", len(list))
	}
	return out, nil
}

func parseImportedTemplate(obj map[string]any, defaultOrigin string) (*Template, error) {
	t := &Template{
		Name:        firstString(obj, "name", "title"),
		Description: firstString(obj, "description", "summary", "note"),
		Compose:     firstString(obj, "compose", "composeYaml", "compose_yaml", "yaml"),
		Icon:        firstString(obj, "icon", "iconName"),
		IconURL:     firstString(obj, "iconUrl", "icon_url", "logo", "logoUrl", "image"),
		Origin:      firstString(obj, "origin", "collection", "sourceName"),
		Version:     firstString(obj, "version"),
		Notes:       firstString(obj, "notes", "note"),
		Source:      "custom",
	}
	if t.Name == "" || strings.TrimSpace(t.Compose) == "" {
		return nil, errors.New("imported template requires name/title and compose/composeYaml")
	}
	if t.Origin == "" {
		t.Origin = defaultOrigin
	}
	if t.Origin == "" {
		t.Origin = "Imported"
	}
	if t.IconURL != "" {
		if err := ValidateIconURL(t.IconURL); err != nil {
			// Allow bare fallback icon names (no scheme, no dots, no slashes) from external catalogs.
			if strings.Contains(t.IconURL, ".") || strings.Contains(t.IconURL, ":") || strings.Contains(t.IconURL, "/") {
				return nil, err
			}
			if t.Icon == "" {
				t.Icon = t.IconURL
			}
			t.IconURL = ""
		}
	}
	if t.Icon == "" {
		t.Icon = "cube"
	}
	t.Category = inferCategory(obj)
	if tags, ok := obj["tags"].([]any); ok {
		for _, item := range tags {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				t.Tags = append(t.Tags, strings.ToLower(strings.TrimSpace(s)))
			}
		}
	}
	if rawEnv, ok := obj["env"].([]any); ok {
		for _, entry := range rawEnv {
			ev, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			key := firstString(ev, "key", "name", "variable")
			if key == "" {
				continue
			}
			label := firstString(ev, "label", "title")
			if label == "" {
				label = key
			}
			t.Env = append(t.Env, EnvVar{
				Key:         key,
				Label:       label,
				Description: firstString(ev, "description", "desc", "help"),
				Default:     firstString(ev, "default", "defaultValue", "value"),
				Placeholder: firstString(ev, "placeholder"),
				Required:    firstBool(ev, "required"),
				Secret:      firstBool(ev, "secret"),
			})
		}
	} else if rawEnv, ok := obj["env"].(map[string]any); ok {
		keys := make([]string, 0, len(rawEnv))
		for key := range rawEnv {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			t.Env = append(t.Env, EnvVar{Key: key, Label: key, Default: fmt.Sprint(rawEnv[key])})
		}
	}
	return t, nil
}

func firstString(obj map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func firstBool(obj map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			if b, ok := v.(bool); ok {
				return b
			}
		}
	}
	return false
}

func inferCategory(obj map[string]any) string {
	raw := firstString(obj, "category")
	if raw != "" {
		for _, c := range Categories {
			if strings.EqualFold(c, raw) {
				return c
			}
		}
	}
	var parts []string
	parts = append(parts, raw)
	if cats, ok := obj["categories"].([]any); ok {
		for _, c := range cats {
			if s, ok := c.(string); ok {
				parts = append(parts, s)
			}
		}
	}
	parts = append(parts, firstString(obj, "name", "title"), firstString(obj, "tags"))
	hay := strings.ToLower(strings.Join(parts, " "))
	switch {
	case containsAny(hay, "media", "video", "music", "photo", "stream", "movie", "recipe"):
		return "Media"
	case containsAny(hay, "monitor", "metric", "uptime", "alert", "cron", "analytic", "status", "dashboard"):
		return "Monitoring"
	case containsAny(hay, "network", "dns", "proxy", "vpn", "firewall", "notification", "messaging", "email", "mail"):
		return "Networking"
	case containsAny(hay, "database", "sql", "postgres", "mysql", "mongo", "redis", "storage", "s3"):
		return "Database"
	case containsAny(hay, "development", "developer", "git", "code", "ide", "ai", "api", "devops", "automation", "tool"):
		return "Development"
	case containsAny(hay, "productivity", "document", "wiki", "note", "bookmark", "file", "cloud", "finance", "project", "security", "password", "calendar"):
		return "Productivity"
	default:
		return "Other"
	}
}

func containsAny(hay string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(hay, w) {
			return true
		}
	}
	return false
}

// FetchImportedURL downloads and parses template JSON from a public HTTPS/HTTP
// URL. Loopback, private, link-local, and multicast destinations are blocked
// at dial time to prevent SSRF, including DNS rebinding.
func FetchImportedURL(ctx context.Context, rawURL string) ([]Template, string, error) {
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: (&net.Dialer{
				Timeout: 5 * time.Second,
				Control: func(network, address string, _ syscall.RawConn) error {
					host, _, err := net.SplitHostPort(address)
					if err != nil {
						return err
					}
					ip := net.ParseIP(host)
					if ip == nil || blockedImportIP(ip) {
						return fmt.Errorf("destination IP %s is not allowed", host)
					}
					return nil
				},
			}).DialContext,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return validateImportURL(req.URL)
		},
	}
	return fetchImportedURLWithClient(ctx, rawURL, client)
}

func fetchImportedURLWithClient(ctx context.Context, rawURL string, client *http.Client) ([]Template, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, "", errors.New("invalid URL")
	}
	if err := validateImportURL(u); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", errors.New("invalid URL")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "gopod-template-import/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch template URL: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("template URL returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImportBytes+1))
	if err != nil {
		return nil, "", errors.New("failed to read template response")
	}
	if len(data) > maxImportBytes {
		return nil, "", errors.New("template response is too large (max 1 MB)")
	}
	origin := u.Hostname()
	items, err := ParseImportedJSON(data, origin)
	if err != nil {
		return nil, "", err
	}
	return items, origin, nil
}

func validateImportURL(u *url.URL) error {
	if u == nil {
		return errors.New("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("only http and https URLs are supported")
	}
	if u.User != nil {
		return errors.New("URL credentials are not allowed")
	}
	if u.Hostname() == "" {
		return errors.New("URL host is required")
	}
	if strings.EqualFold(u.Hostname(), "localhost") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".localhost") {
		return errors.New("local URLs are not allowed")
	}
	return nil
}

func blockedImportIP(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, cidr := range blockedImportCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}
