package compose

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// CanonicalServiceAlias returns the stable, gossip-free DNS alias used when a
// Compose service is attached to the shared gopod-net ingress network. Short
// Compose aliases such as "web", "caddy", "admin", or "app" collide across
// stacks; namespacing them by the service ID keeps Caddy routing deterministic.
// The result is idempotent (passing an already namespaced alias returns it
// unchanged), DNS-label safe, and bounded to 63 characters.
func CanonicalServiceAlias(serviceID, serviceName string) string {
	id := sanitizeComposeAlias(serviceID)
	name := sanitizeComposeAlias(serviceName)
	if id == "" {
		return name
	}
	if name == "" {
		return id
	}
	if name == id || strings.HasPrefix(name, id+"-") || strings.HasPrefix(name, id+"_") {
		return truncateComposeAlias(name, id+"|"+name)
	}
	return truncateComposeAlias(id+"-"+name, id+"|"+name)
}

func sanitizeComposeAlias(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		valid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '.'
		if valid {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-._")
	// Collapse repeated separators produced by adjacent invalid characters.
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	if len(out) > 0 && !isAliasStart(out[0]) {
		out = "s-" + out
	}
	return out
}

func isAliasStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}

func truncateComposeAlias(alias, seed string) string {
	const maxLen = 63
	alias = strings.Trim(alias, "-._")
	if len(alias) <= maxLen {
		return alias
	}
	sum := sha256.Sum256([]byte(seed))
	suffix := "-" + hex.EncodeToString(sum[:4])
	base := strings.TrimRight(alias[:maxLen-len(suffix)], "-._")
	if base == "" {
		base = "s"
	}
	return base + suffix
}
