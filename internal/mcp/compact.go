package mcpserver

import (
	"encoding/json"
	"fmt"
	"strings"
)

// preservedTopKeys are always retained even when empty so callers can distinguish
// "zero results" from "field omitted".
var preservedTopKeys = map[string]bool{
	"projects":     true,
	"services":     true,
	"deployments":  true,
	"domains":      true,
	"snapshots":    true,
	"items":        true,
	"entries":      true,
	"envVars":      true,
	"values":       true,
	"files":        true,
	"samples":      true,
	"usage":        true,
	"actions":      true,
	"logs":         true,
	"schedules":    true,
	"channels":     true,
	"destinations": true,
	"sshKeys":      true,
	"gitTokens":    true,
	"registries":   true,
	"secrets":      true,
	"githubApps":   true,
	"containers":   true,
	"errors":       true,
	"warnings":     true,
	"workloads":    true,
	"volumes":      true,
	"composeFiles": true,
	"repositories": true,
	"branches":     true,
	// GC preview artifact lists: keep empty slices visible so callers can
	// distinguish "nothing to prune" from "field omitted".
	"stoppedContainerNames": true,
	"staleUnitFiles":        true,
	"orphanVolumes":         true,
}

// compactMCPResult applies strictly lossless compaction to tool output before
// JSON serialization for AI/MCP consumers:
//   - Drops null values and empty strings inside JSON objects.
//   - Drops nested empty arrays/objects (while keeping preserved top-level keys).
//   - NEVER drops booleans (false is meaningful) or numbers (0 is meaningful).
//   - Trims trailing whitespace and collapses identical consecutive lines in log text.
func compactMCPResult(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return v
	}
	return compactNode(generic, true)
}

func compactNode(v any, isRoot bool) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if isRoot && k == "logs" {
				if s, ok := item.(string); ok {
					out[k] = compactLogText(s)
					continue
				}
			}
			keepEmpty := isRoot && preservedTopKeys[k]
			if item == nil {
				continue
			}
			if s, ok := item.(string); ok && s == "" {
				if keepEmpty {
					out[k] = ""
				}
				continue
			}
			compacted := compactNode(item, false)
			if compacted == nil {
				continue
			}
			if !keepEmpty {
				switch c := compacted.(type) {
				case map[string]any:
					if len(c) == 0 {
						continue
					}
				case []any:
					if len(c) == 0 {
						continue
					}
				case string:
					if c == "" {
						continue
					}
				}
			}
			out[k] = compacted
		}
		return out
	case []any:
		out := make([]any, 0, len(val))
		for _, item := range val {
			out = append(out, compactNode(item, false))
		}
		return out
	default:
		// Preserve all booleans (true/false), numbers (including 0), and strings.
		return val
	}
}

// compactLogText strips trailing spaces per line, collapses blank line runs,
// and folds exact consecutive duplicate lines into "<line> (xN)".
func compactLogText(text string) string {
	if text == "" {
		return ""
	}
	rawLines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	prev := ""
	repeat := 0
	blankSeen := false

	flush := func() {
		if repeat == 1 {
			lines = append(lines, prev)
		} else if repeat > 1 {
			lines = append(lines, fmt.Sprintf("%s (x%d)", prev, repeat))
		}
		repeat = 0
	}

	for _, rl := range rawLines {
		line := strings.TrimRight(rl, " \t")
		if line == "" {
			if blankSeen {
				continue
			}
			flush()
			lines = append(lines, "")
			blankSeen = true
			prev = ""
			continue
		}
		blankSeen = false
		if line == prev && repeat > 0 {
			repeat++
			continue
		}
		flush()
		prev = line
		repeat = 1
	}
	flush()
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}
