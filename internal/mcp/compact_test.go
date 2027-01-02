package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCompactMCPResultIsLosslessAndReducesNoise(t *testing.T) {
	input := map[string]any{
		"projects": []any{}, // preserved top-level list
		"services": []any{
			map[string]any{
				"id":          "svc-1",
				"name":        "api",
				"enabled":     false, // must be preserved!
				"port":        0,     // must be preserved!
				"description": "",    // stripped
				"extra":       nil,   // stripped
				"emptyObj":    map[string]any{},
				"emptyArr":    []any{},
			},
		},
		"logs": "line a   \nline a\nline a\n\n\nline b\n",
	}

	out := compactMCPResult(input)
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal compacted: %v", err)
	}
	s := string(b)

	// Preserved semantics
	if !strings.Contains(s, `"projects":[]`) {
		t.Fatalf("top-level empty list projects must be preserved: %s", s)
	}
	if !strings.Contains(s, `"enabled":false`) {
		t.Fatalf("boolean false must be preserved: %s", s)
	}
	if !strings.Contains(s, `"port":0`) {
		t.Fatalf("numeric 0 must be preserved: %s", s)
	}

	// Stripped redundant noise
	for _, noise := range []string{`"description"`, `"extra"`, `"emptyObj"`, `"emptyArr"`} {
		if strings.Contains(s, noise) {
			t.Fatalf("expected redundant field %s to be stripped: %s", noise, s)
		}
	}

	// Exact log folding
	if !strings.Contains(s, `line a (x3)\n\nline b`) {
		t.Fatalf("expected consecutive duplicate lines folded losslessly: %s", s)
	}
}

func TestCompactMCPResultPreservesEmptyListKeys(t *testing.T) {
	input := map[string]any{
		"schedules":    []any{},
		"channels":     []any{},
		"destinations": []any{},
		"sshKeys":      []any{},
		"gitTokens":    []any{},
		"registries":   []any{},
		"secrets":      []any{},
		"githubApps":   []any{},
		"containers":   []any{},
		"errors":       []any{},
		"warnings":     []any{},
	}
	out := compactMCPResult(input)
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal compacted: %v", err)
	}
	s := string(b)
	for _, key := range []string{"schedules", "channels", "destinations", "sshKeys", "gitTokens", "registries", "secrets", "githubApps", "containers", "errors", "warnings"} {
		if !strings.Contains(s, `"`+key+`":[]`) {
			t.Fatalf("empty list %s must be preserved: %s", key, s)
		}
	}
}

func TestCompactMCPResultNormalizesANSIAndProgressLinesNested(t *testing.T) {
	input := map[string]any{
		"results": []any{
			map[string]any{
				"serviceId": "svc-1",
				"stdout":    "\x1b[32mOK\x1b[0m   \r\nDownloading 10%\rDownloading 50%\rDownloading 100%\r\nstep\nstep\n",
				"stderr":    "\x1b]0;title\x07warn line   \nwarn line\n",
				"recentLogs": []any{
					"\x1b[31merr\x1b[0m",
					"\x1b[31merr\x1b[0m",
					"done",
				},
			},
		},
		"templates": []any{},
		"issues":    []any{},
		"requests":  []any{},
	}

	out := compactMCPResult(input).(map[string]any)
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(b)

	for _, want := range []string{
		`"templates":[]`,
		`"issues":[]`,
		`"requests":[]`,
		`"stdout":"OK\nDownloading 100%\nstep (x2)"`,
		`"stderr":"warn line (x2)"`,
		`"recentLogs":["err (x2)","done"]`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected %s in compacted output: %s", want, s)
		}
	}
}
