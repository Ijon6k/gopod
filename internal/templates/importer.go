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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	maxImportBytes     = 4 * 1024 * 1024
	maxImportTemplates = 100
)

// ImportResult reports parsed templates alongside skipped and truncated counts
// for large or mixed third-party catalogs.
type ImportResult struct {
	Templates []Template
	Skipped   int
	Truncated int
}

var (
	nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)
	validEnvKey  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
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
	res, err := ParseImportedJSONWithStats(data, defaultOrigin)
	if err != nil {
		return nil, err
	}
	return res.Templates, nil
}

// ParseImportedJSONWithStats parses GOPOD and Portainer v2/v3 catalogs,
// importing up to maxImportTemplates valid entries and reporting skipped or
// truncated counts instead of rejecting an entire catalog.
func ParseImportedJSONWithStats(data []byte, defaultOrigin string) (*ImportResult, error) {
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
	res := &ImportResult{
		Templates: make([]Template, 0, min(len(list), maxImportTemplates)),
	}
	for _, entry := range list {
		if len(res.Templates) >= maxImportTemplates {
			res.Truncated++
			continue
		}
		obj, ok := entry.(map[string]any)
		if !ok {
			res.Skipped++
			continue
		}
		t, err := parseImportedTemplate(obj, defaultOrigin)
		if err != nil {
			if len(list) == 1 {
				return nil, err
			}
			res.Skipped++
			continue
		}
		res.Templates = append(res.Templates, *t)
	}
	if len(res.Templates) == 0 {
		return nil, fmt.Errorf("no importable templates found (%d entries skipped)", res.Skipped)
	}
	return res, nil
}

func parseImportedTemplate(obj map[string]any, defaultOrigin string) (*Template, error) {
	compose := firstString(obj, "compose", "composeYaml", "compose_yaml", "yaml")
	if strings.TrimSpace(compose) == "" {
		synthesized, ok := synthesizePortainerCompose(obj)
		if !ok {
			return nil, errors.New("imported template requires name/title and compose/composeYaml (or a Portainer type 1 container image)")
		}
		compose = synthesized
	}
	t := &Template{
		Name:        firstString(obj, "name", "title"),
		Description: firstString(obj, "description", "summary", "note"),
		Compose:     compose,
		Icon:        firstString(obj, "icon", "iconName"),
		IconURL:     firstString(obj, "iconUrl", "icon_url", "logo", "logoUrl"),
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

func synthesizePortainerCompose(obj map[string]any) (string, bool) {
	image := firstString(obj, "image")
	if image == "" {
		return "", false
	}
	// Portainer v2/v3: type 1 is a standalone container. Types 2/3 are stacks
	// referencing external repositories unless inline compose is present.
	if rawType, ok := obj["type"]; ok {
		if num, isNum := rawType.(float64); isNum && int(num) != 1 {
			return "", false
		}
	}
	if strings.ContainsAny(image, "\r\n\x00") {
		return "", false
	}
	name := firstString(obj, "name", "title")
	svcName := strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if svcName == "" {
		svcName = "app"
	}
	restart := strings.ToLower(firstString(obj, "restart_policy"))
	switch restart {
	case "no", "always", "on-failure", "unless-stopped":
	default:
		restart = "unless-stopped"
	}
	var b strings.Builder
	b.WriteString("services:\n")
	fmt.Fprintf(&b, "  %s:\n", svcName)
	fmt.Fprintf(&b, "    image: %s\n", yamlQuote(image))
	fmt.Fprintf(&b, "    restart: %s\n", yamlQuote(restart))

	if cmd := firstString(obj, "command"); cmd != "" && !strings.ContainsAny(cmd, "\r\n\x00") {
		fmt.Fprintf(&b, "    command: %s\n", yamlQuote(cmd))
	}

	if ports, ok := obj["ports"].([]any); ok {
		var mapped []string
		for _, p := range ports {
			s, ok := p.(string)
			if !ok {
				continue
			}
			s = strings.TrimSpace(s)
			if s == "" || strings.ContainsAny(s, "\r\n\x00") {
				continue
			}
			// Portainer sometimes provides bare container ports like "80/tcp".
			if !strings.Contains(s, ":") {
				s = strings.TrimSuffix(strings.TrimSuffix(s, "/tcp"), "/udp")
				mapped = append(mapped, fmt.Sprintf("%s:%s", s, s))
			} else {
				mapped = append(mapped, s)
			}
		}
		if len(mapped) > 0 {
			b.WriteString("    ports:\n")
			for _, m := range mapped {
				fmt.Fprintf(&b, "      - %s\n", yamlQuote(m))
			}
		}
	}

	if rawEnv, ok := obj["env"].([]any); ok {
		var envLines []string
		for _, entry := range rawEnv {
			ev, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			key := firstString(ev, "key", "name", "variable")
			if !validEnvKey.MatchString(key) {
				continue
			}
			def := firstString(ev, "default", "defaultValue", "value")
			if def != "" && !strings.ContainsAny(def, "\r\n\x00}") {
				safeDef := strings.ReplaceAll(def, "$", "$$")
				envLines = append(envLines, fmt.Sprintf("%s: %s", key, yamlQuote(fmt.Sprintf("${%s:-%s}", key, safeDef))))
			} else {
				envLines = append(envLines, fmt.Sprintf("%s: %s", key, yamlQuote(fmt.Sprintf("${%s:-}", key))))
			}
		}
		if len(envLines) > 0 {
			b.WriteString("    environment:\n")
			for _, line := range envLines {
				fmt.Fprintf(&b, "      %s\n", line)
			}
		}
	}

	var namedVolumes []string
	var volMounts []string
	if vols, ok := obj["volumes"].([]any); ok {
		for i, entry := range vols {
			vm, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			container := firstString(vm, "container")
			if container == "" || strings.ContainsAny(container, "\r\n\x00") {
				continue
			}
			bind := firstString(vm, "bind")
			if bind != "" && !strings.ContainsAny(bind, "\r\n\x00") {
				volMounts = append(volMounts, fmt.Sprintf("%s:%s", bind, container))
			} else {
				vName := fmt.Sprintf("%s-data-%d", svcName, i+1)
				if i == 0 {
					vName = fmt.Sprintf("%s-data", svcName)
				}
				namedVolumes = append(namedVolumes, vName)
				volMounts = append(volMounts, fmt.Sprintf("%s:%s", vName, container))
			}
		}
	}
	if len(volMounts) > 0 {
		b.WriteString("    volumes:\n")
		for _, m := range volMounts {
			fmt.Fprintf(&b, "      - %s\n", yamlQuote(m))
		}
	}
	if len(namedVolumes) > 0 {
		b.WriteString("\nvolumes:\n")
		for _, vName := range namedVolumes {
			fmt.Fprintf(&b, "  %s:\n", vName)
		}
	}
	return b.String(), true
}

func yamlQuote(s string) string {
	return strconv.Quote(s)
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
	res, origin, err := FetchImportedURLWithStats(ctx, rawURL)
	if err != nil {
		return nil, "", err
	}
	return res.Templates, origin, nil
}

// FetchImportedURLWithStats downloads and parses a catalog URL returning
// skipped and truncated entry counts alongside imported templates.
func FetchImportedURLWithStats(ctx context.Context, rawURL string) (*ImportResult, string, error) {
	client := &http.Client{
		Timeout: 15 * time.Second,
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

func fetchImportedURLWithClient(ctx context.Context, rawURL string, client *http.Client) (*ImportResult, string, error) {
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
		return nil, "", errors.New("template response is too large (max 4 MB)")
	}
	origin := u.Hostname()
	res, err := ParseImportedJSONWithStats(data, origin)
	if err != nil {
		return nil, "", err
	}
	return res, origin, nil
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
