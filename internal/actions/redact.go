package actions

import (
	"encoding/json"
	"regexp"
	"strings"
)

const redactedPlaceholder = "[REDACTED]"

var (
	reBearer     = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*bearer\s+|bearer\s+)[A-Za-z0-9._~+/-]{8,}`)
	reTokens     = regexp.MustCompile(`\b(gp_[0-9a-f]{16,}|gh[pousr]_[A-Za-z0-9]{16,}|wh_[0-9a-f]{16,})\b`)
	reKVSecret   = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:PASSWORD|PASSWD|SECRET|TOKEN|API_KEY|PRIVATE_KEY|ACCESS_KEY|CREDENTIAL)[A-Z0-9_]*)\s*=\s*("[^"]*"|'[^']*'|[^\s,;]+)`)
	sensitiveKey = []string{"password", "passwd", "secret", "token", "privatekey", "private_key", "apikey", "api_key", "basicauthpass", "clientsecret", "accesskey", "authorization", "credential"}
)

func isSensitiveKey(k string) bool {
	lk := strings.ToLower(strings.TrimSpace(k))
	for _, s := range sensitiveKey {
		if strings.Contains(lk, s) {
			return true
		}
	}
	return false
}

// RedactArgsJSON parses JSON arguments and masks sensitive values recursively for audit logging.
func RedactArgsJSON(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "{}" {
		return "{}"
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return RedactText(trimmed, nil)
	}
	cleaned := redactValue(parsed)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return "{}"
	}
	return string(out)
}

func redactValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if isSensitiveKey(k) {
				out[k] = redactedPlaceholder
				continue
			}
			// Mask env var maps/arrays of {key, value, secret}
			if strings.EqualFold(k, "vars") || strings.EqualFold(k, "envVars") || strings.EqualFold(k, "env") {
				out[k] = redactEnvContainer(item)
				continue
			}
			out[k] = redactValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = redactValue(item)
		}
		return out
	case string:
		return RedactText(val, nil)
	default:
		return v
	}
}

func redactEnvContainer(v any) any {
	switch items := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(items))
		for k := range items {
			out[k] = redactedPlaceholder
		}
		return out
	case []any:
		out := make([]any, len(items))
		for i, item := range items {
			if m, ok := item.(map[string]any); ok {
				cp := make(map[string]any, len(m))
				for k, mv := range m {
					if strings.EqualFold(k, "value") {
						cp[k] = redactedPlaceholder
					} else {
						cp[k] = mv
					}
				}
				out[i] = cp
			} else {
				out[i] = item
			}
		}
		return out
	default:
		return redactedPlaceholder
	}
}

// RedactText scrubs known secret values and credential patterns from log output.
func RedactText(text string, knownSecrets []string) string {
	if text == "" {
		return ""
	}
	out := text
	for _, s := range knownSecrets {
		if len(s) >= 6 {
			out = strings.ReplaceAll(out, s, redactedPlaceholder)
		}
	}
	out = reTokens.ReplaceAllString(out, redactedPlaceholder)
	out = reBearer.ReplaceAllString(out, "${1}"+redactedPlaceholder)
	out = reKVSecret.ReplaceAllString(out, "${1}="+redactedPlaceholder)
	return out
}
