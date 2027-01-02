package actions

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ijon6k/gopod/internal/workload"
)

var envLineRe = regexp.MustCompile(`^(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$`)

func unquoteEnvValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return v[1 : len(v)-1]
		}
	}
	return v
}

func looksSecretEnvKey(key string) bool {
	u := strings.ToUpper(strings.TrimSpace(key))
	for _, tok := range []string{"SECRET", "PASSWORD", "PASSWD", "TOKEN", "API_KEY", "APIKEY", "PRIVATE_KEY", "ACCESS_KEY", "AUTH", "CREDENTIAL", "DSN", "DATABASE_URL"} {
		if strings.Contains(u, tok) {
			return true
		}
	}
	return false
}

// parseEnvFile extracts KEY=VALUE pairs from raw .env text while preserving
// comments/order in the stored raw content. Duplicate keys follow last-wins
// semantics to match Compose and systemd EnvironmentFile behavior.
func parseEnvFile(raw string) ([]workload.EnvVar, error) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]workload.EnvVar, 0)
	idx := map[string]int{}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		m := envLineRe.FindStringSubmatch(strings.TrimLeft(line, " \t"))
		if m == nil {
			return nil, fmt.Errorf("%w: invalid .env line %d", ErrBadInput, i+1)
		}
		key := m[1]
		ev := workload.EnvVar{Key: key, Value: unquoteEnvValue(m[2]), Secret: looksSecretEnvKey(key)}
		if pos, ok := idx[key]; ok {
			out[pos] = ev
			continue
		}
		idx[key] = len(out)
		out = append(out, ev)
	}
	return out, nil
}

func maskEnvFile(raw string, secretKeys map[string]bool) string {
	if raw == "" {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i, line := range lines {
		m := envLineRe.FindStringSubmatch(strings.TrimLeft(line, " \t"))
		if m == nil {
			continue
		}
		if !secretKeys[m[1]] {
			continue
		}
		eq := strings.Index(line, "=")
		if eq >= 0 {
			lines[i] = line[:eq+1] + workload.EnvSecretMask
		}
	}
	return strings.Join(lines, "\n")
}

func mergeEnvVarsWithSecretFlags(parsed, existing []workload.EnvVar) []workload.EnvVar {
	existingSecret := make(map[string]bool, len(existing))
	for _, ev := range existing {
		if ev.Secret {
			existingSecret[ev.Key] = true
		}
	}
	out := make([]workload.EnvVar, len(parsed))
	for i, ev := range parsed {
		if existingSecret[ev.Key] {
			ev.Secret = true
		}
		out[i] = ev
	}
	return out
}

func diffEnvVars(oldVars, newVars []workload.EnvVar) map[string][]string {
	added, changed, removed := []string{}, []string{}, []string{}
	oldMap := make(map[string]workload.EnvVar, len(oldVars))
	for _, ev := range oldVars {
		oldMap[ev.Key] = ev
	}
	newMap := make(map[string]workload.EnvVar, len(newVars))
	for _, ev := range newVars {
		newMap[ev.Key] = ev
		if old, ok := oldMap[ev.Key]; !ok {
			added = append(added, ev.Key)
		} else if old.Value != ev.Value || old.Secret != ev.Secret {
			changed = append(changed, ev.Key)
		}
	}
	for _, ev := range oldVars {
		if _, ok := newMap[ev.Key]; !ok {
			removed = append(removed, ev.Key)
		}
	}
	return map[string][]string{"added": added, "changed": changed, "removed": removed}
}

func applyItemsToRawEnv(raw string, upsert []workload.EnvVar, remove []string) (string, error) {
	removeSet := make(map[string]bool, len(remove))
	for _, k := range remove {
		removeSet[strings.TrimSpace(k)] = true
	}
	upMap := make(map[string]workload.EnvVar, len(upsert))
	for _, ev := range upsert {
		k := strings.TrimSpace(ev.Key)
		if strings.ContainsAny(k, "\r\n\x00=") || strings.ContainsAny(ev.Value, "\r\n\x00") {
			return "", fmt.Errorf("%w: env key or value for %q must not contain newlines or NUL bytes", ErrBadInput, k)
		}
		upMap[k] = ev
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	seen := map[string]bool{}
	for _, line := range lines {
		m := envLineRe.FindStringSubmatch(strings.TrimLeft(line, " \t"))
		if m == nil {
			out = append(out, line)
			continue
		}
		key := m[1]
		if removeSet[key] {
			continue
		}
		if ev, ok := upMap[key]; ok {
			out = append(out, ev.Key+"="+ev.Value)
			seen[key] = true
			continue
		}
		out = append(out, line)
	}
	for _, ev := range upsert {
		key := strings.TrimSpace(ev.Key)
		if key == "" || seen[key] {
			continue
		}
		out = append(out, ev.Key+"="+ev.Value)
	}
	return strings.Join(out, "\n"), nil
}

func restoreMaskedSecretsInRawEnv(raw string, existing []workload.EnvVar) string {
	if raw == "" || len(existing) == 0 {
		return raw
	}
	secretVals := make(map[string]string, len(existing))
	for _, ev := range existing {
		if ev.Secret && ev.Key != "" && ev.Value != "" {
			secretVals[ev.Key] = ev.Value
		}
	}
	if len(secretVals) == 0 {
		return raw
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i, line := range lines {
		m := envLineRe.FindStringSubmatch(strings.TrimLeft(line, " \t"))
		if m == nil {
			continue
		}
		realVal, ok := secretVals[m[1]]
		if !ok {
			continue
		}
		if unquoteEnvValue(m[2]) == workload.EnvSecretMask {
			eq := strings.Index(line, "=")
			if eq >= 0 {
				lines[i] = line[:eq+1] + realVal
			}
		}
	}
	return strings.Join(lines, "\n")
}
