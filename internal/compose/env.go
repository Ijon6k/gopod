package compose

import (
	"fmt"
	"regexp"
	"strings"
)

// EnvEntry represents a single key/value row serialized into a Compose .env file.
type EnvEntry struct {
	Key   string
	Value string
}

var validEnvKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// FormatEnvFile serializes environment variables safely for a Compose .env file,
// validating key names and escaping values that could inject additional
// KEY=VALUE lines or interpolation characters.
func FormatEnvFile(vars []EnvEntry) (string, int, error) {
	var envBuf strings.Builder
	countVars := 0
	for _, env := range vars {
		if strings.HasPrefix(env.Key, "#") {
			if strings.ContainsAny(env.Key, "\r\n\x00") {
				return "", 0, fmt.Errorf("invalid comment line in environment variables")
			}
			envBuf.WriteString(env.Key)
			envBuf.WriteByte('\n')
			continue
		}
		if env.Key == "" && env.Value == "" {
			envBuf.WriteByte('\n')
			continue
		}
		if !validEnvKeyRe.MatchString(env.Key) {
			return "", 0, fmt.Errorf("invalid environment variable key %q", env.Key)
		}
		if strings.ContainsRune(env.Value, '\x00') {
			return "", 0, fmt.Errorf("environment variable %q contains null byte", env.Key)
		}
		val := env.Value
		// Strip a single pair of matching outer quotes so pasted .env values like
		// APP_NAME="Codeva ServiceHub" are not double-escaped into "\"Codeva ServiceHub\"".
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		needsQuote := strings.ContainsAny(val, "\r\n\"'$#\\") || strings.TrimSpace(val) != val
		if needsQuote {
			r := strings.NewReplacer(
				`\`, `\\`,
				`"`, `\"`,
				"\n", `\n`,
				"\r", `\r`,
				`$`, `\$`,
			)
			val = `"` + r.Replace(val) + `"`
		}
		envBuf.WriteString(env.Key)
		envBuf.WriteByte('=')
		envBuf.WriteString(val)
		envBuf.WriteByte('\n')
		countVars++
	}
	return envBuf.String(), countVars, nil
}
