package mcpserver

import (
	"encoding/json"
	"fmt"
	"regexp"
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
	// Templates, traffic, and batch overview lists.
	"templates":  true,
	"origins":    true,
	"categories": true,
	"results":    true,
	"issues":     true,
	"requests":   true,
}

var logTextKeys = map[string]bool{
	"logs":       true,
	"stdout":     true,
	"stderr":     true,
	"output":     true,
	"recentLogs": true,
	"buildLog":   true,
	"errorLog":   true,
}

var (
	ansiCSIPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSCPattern = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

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
			if logTextKeys[k] {
				if s, ok := item.(string); ok {
					out[k] = compactLogText(s)
					continue
				}
				if arr, ok := item.([]any); ok {
					if compacted, ok := compactLogStringSlice(arr); ok {
						out[k] = compacted
						continue
					}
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

func normalizeLogLine(raw string) string {
	// Resolve terminal carriage-return overwrites (e.g. progress bars) by keeping
	// the last non-empty frame on the line.
	if strings.ContainsRune(raw, '\r') {
		parts := strings.Split(raw, "\r")
		picked := ""
		for i := len(parts) - 1; i >= 0; i-- {
			if strings.TrimRight(parts[i], " \t") != "" {
				picked = parts[i]
				break
			}
		}
		raw = picked
	}
	raw = ansiOSCPattern.ReplaceAllString(raw, "")
	raw = ansiCSIPattern.ReplaceAllString(raw, "")
	return strings.TrimRight(raw, " \t")
}

func compactLogStringSlice(items []any) ([]string, bool) {
	rawLines := make([]string, 0, len(items))
	for _, it := range items {
		s, ok := it.(string)
		if !ok {
			return nil, false
		}
		rawLines = append(rawLines, s)
	}
	return compactLogLines(rawLines), true
}

func compactLogLines(rawLines []string) []string {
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
		line := normalizeLogLine(rl)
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
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// compactLogText strips ANSI escape codes, collapses carriage-return progress
// overwrites, trims trailing spaces per line, collapses blank line runs, and
// folds exact consecutive duplicate lines into "<line> (xN)".
func compactLogText(text string) string {
	if text == "" {
		return ""
	}
	rawLines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	return strings.Join(compactLogLines(rawLines), "\n")
}
