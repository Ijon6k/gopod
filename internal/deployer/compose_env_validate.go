package deployer

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var composeRequiredVarRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*):\?[^}]*\}`)

// missingRequiredComposeEnv returns sorted keys referenced as ${KEY:?...} in
// Compose YAML that are not present in the service environment.
func missingRequiredComposeEnv(composeYAML string, env []EnvVar) []string {
	have := make(map[string]bool, len(env))
	for _, ev := range env {
		if strings.TrimSpace(ev.Key) != "" {
			have[ev.Key] = true
		}
	}
	missingSet := map[string]bool{}
	for _, m := range composeRequiredVarRe.FindAllStringSubmatch(composeYAML, -1) {
		if len(m) > 1 && !have[m[1]] {
			missingSet[m[1]] = true
		}
	}
	out := make([]string, 0, len(missingSet))
	for k := range missingSet {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func validateComposeRequiredEnv(composeYAML string, env []EnvVar) error {
	missing := missingRequiredComposeEnv(composeYAML, env)
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("compose requires missing environment variable(s): %s (define them via env_set before deploying)", strings.Join(missing, ", "))
}
