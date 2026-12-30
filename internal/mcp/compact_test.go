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
