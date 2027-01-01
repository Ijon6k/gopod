package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// readInput reads a local file path, or stdin when path is "-".
func readInput(path string) (string, error) {
	if path == "-" {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
		if err != nil {
			return "", err
		}
		return string(data), nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // explicit user-supplied local file
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// splitAtDoubleDash separates positional/flag tokens before "--" from the
// literal command arguments after it (used by exec-style commands).
func splitAtDoubleDash(args []string) (head, tail []string) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

// splitCSV parses comma-separated flag values.
func splitCSV(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// stringList collects repeated string flags.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// parseAssignments converts repeated KEY=VALUE flags into a map.
func parseAssignments(values []string) (map[string]string, error) {
	out := map[string]string{}
	for _, kv := range values {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("invalid assignment %q (expected KEY=VALUE)", kv)
		}
		out[k] = v
	}
	return out, nil
}
