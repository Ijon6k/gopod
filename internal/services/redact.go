package services

import "strings"

// Redaction boundary for Service JSON responses.
//
// The repository and WorkloadService keep working with real values (the
// deployer needs them); masking happens only when a Service is about to be
// serialized to an HTTP client. Two assets are affected:
//
//   - secret env values  -> replaced by EnvSecretMask
//   - webhook token      -> hidden; HasWebhook reports whether one exists
//   - webhook secret     -> hidden; HasWebhookSecret reports whether one exists
//
// UpdateService treats EnvSecretMask (and an empty value) for secret vars as
// "keep the existing value", so a client may round-trip a redacted payload
// without destroying secrets.

// RedactService returns a copy of s safe for API serialization.
func RedactService(s Service) Service {
	out := s
	// Preserve flags already resolved by the caller (for example an update
	// response whose token/secret are intentionally omitted from the request).
	out.HasWebhook = s.HasWebhook || s.WebhookToken != ""
	out.WebhookToken = ""
	out.HasWebhookSecret = s.HasWebhookSecret || s.WebhookSecret != "" || s.WebhookSecretError
	out.WebhookSecret = ""
	out.EnvVars = RedactEnvVars(s.EnvVars)
	if out.QuadletConfig != "" {
		out.QuadletConfig = RedactQuadletConfig(out.QuadletConfig, SecretEnvKeySet(s))
	}
	return out
}

// RedactServices maps RedactService over a slice.
func RedactServices(list []Service) []Service {
	if list == nil {
		return list
	}
	out := make([]Service, len(list))
	for i, s := range list {
		out[i] = RedactService(s)
	}
	return out
}

// RedactEnvVars masks the value of every secret env var that has one. Empty
// secret values stay empty; non-secret vars keep their value.
func RedactEnvVars(vars []EnvVar) []EnvVar {
	if vars == nil {
		return nil
	}
	out := make([]EnvVar, len(vars))
	for i, v := range vars {
		if v.Secret && v.Value != "" {
			v.Value = EnvSecretMask
		}
		out[i] = v
	}
	return out
}

// SecretEnvKeySet returns the keys of env vars flagged secret. Writers of
// deployment logs and unit content use it to mask exact values the API
// redacts, independently of key-name heuristics.
func SecretEnvKeySet(s Service) map[string]bool {
	set := map[string]bool{}
	for _, v := range s.EnvVars {
		if v.Secret && strings.TrimSpace(v.Key) != "" {
			set[v.Key] = true
		}
	}
	return set
}

// isLikelySecretEnvKey reports whether an inline Quadlet Environment= key name
// looks sensitive (password, secret, token, api key, etc.).
func isLikelySecretEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	for _, tok := range []string{
		"SECRET", "PASSWORD", "PASSWD", "TOKEN", "API_KEY", "APIKEY",
		"PRIVATE_KEY", "ACCESS_KEY", "AUTH", "CREDENTIAL", "DSN", "DATABASE_URL",
	} {
		if strings.Contains(upper, tok) {
			return true
		}
	}
	return false
}

// RedactQuadletConfig masks sensitive inline Environment= values in a Quadlet
// INI string so API GET responses never leak secrets in plain text.
func RedactQuadletConfig(raw string, secretKeys map[string]bool) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	lines := strings.Split(raw, "\n")
	changed := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(trimmed), "environment=") {
			continue
		}
		eqIdx := strings.Index(line, "=")
		if eqIdx < 0 {
			continue
		}
		prefix := line[:eqIdx+1]
		rawVal := strings.TrimSpace(line[eqIdx+1:])
		quote := ""
		unquoted := rawVal
		if len(rawVal) >= 2 && ((rawVal[0] == '"' && rawVal[len(rawVal)-1] == '"') || (rawVal[0] == '\'' && rawVal[len(rawVal)-1] == '\'')) {
			quote = rawVal[:1]
			unquoted = rawVal[1 : len(rawVal)-1]
		}
		kv := strings.SplitN(unquoted, "=", 2)
		if len(kv) != 2 {
			continue
		}
		envKey := strings.TrimSpace(kv[0])
		envVal := kv[1]
		if envVal == "" || envVal == EnvSecretMask {
			continue
		}
		if secretKeys[envKey] || isLikelySecretEnvKey(envKey) {
			lines[i] = prefix + quote + envKey + "=" + EnvSecretMask + quote
			changed = true
		}
	}
	if !changed {
		return raw
	}
	return strings.Join(lines, "\n")
}

// RestoreRedactedQuadletConfig replaces EnvSecretMask sentinels in incoming
// QuadletConfig Environment= lines with the original stored values from existing.
func RestoreRedactedQuadletConfig(incoming, existing string) string {
	if !strings.Contains(incoming, EnvSecretMask) || strings.TrimSpace(existing) == "" {
		return incoming
	}
	existingEnv := map[string]string{}
	for _, line := range strings.Split(existing, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(trimmed), "environment=") {
			continue
		}
		rawVal := strings.TrimSpace(trimmed[len("environment="):])
		unquoted := strings.Trim(rawVal, "\"'")
		kv := strings.SplitN(unquoted, "=", 2)
		if len(kv) == 2 {
			existingEnv[strings.TrimSpace(kv[0])] = kv[1]
		}
	}
	if len(existingEnv) == 0 {
		return incoming
	}
	lines := strings.Split(incoming, "\n")
	changed := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(trimmed), "environment=") {
			continue
		}
		eqIdx := strings.Index(line, "=")
		if eqIdx < 0 {
			continue
		}
		prefix := line[:eqIdx+1]
		rawVal := strings.TrimSpace(line[eqIdx+1:])
		quote := ""
		unquoted := rawVal
		if len(rawVal) >= 2 && ((rawVal[0] == '"' && rawVal[len(rawVal)-1] == '"') || (rawVal[0] == '\'' && rawVal[len(rawVal)-1] == '\'')) {
			quote = rawVal[:1]
			unquoted = rawVal[1 : len(rawVal)-1]
		}
		kv := strings.SplitN(unquoted, "=", 2)
		if len(kv) != 2 {
			continue
		}
		envKey := strings.TrimSpace(kv[0])
		if kv[1] == EnvSecretMask {
			if orig, ok := existingEnv[envKey]; ok {
				lines[i] = prefix + quote + envKey + "=" + orig + quote
				changed = true
			}
		}
	}
	if !changed {
		return incoming
	}
	return strings.Join(lines, "\n")
}
