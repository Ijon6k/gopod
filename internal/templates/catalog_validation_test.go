package templates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	templatesdata "github.com/ijon6k/gopod/templates"
	"gopkg.in/yaml.v3"
)

var (
	catalogCompetitorRe = regexp.MustCompile(`(?i)\b(dokploy|coolify|casaos|zimaos|temps|caprover|easypanel)\b`)
	catalogBadMacroRe   = regexp.MustCompile(`(SERVICE_PASSWORD_|SERVICE_URL_|SERVICE_FQDN_|x-casaos)`)
)

func TestCatalogValidation(t *testing.T) {
	var items []Template
	if err := json.Unmarshal(templatesdata.BuiltinCatalogJSON, &items); err != nil {
		t.Fatalf("unmarshal catalog.json: %v", err)
	}
	if len(items) < 120 {
		t.Fatalf("expected expanded catalog (>= 120 templates), got %d", len(items))
	}

	validCats := map[string]bool{}
	for _, c := range Categories {
		validCats[c] = true
	}

	seenIDs := map[string]bool{}
	repoRoot := filepath.Join("..", "..")
	for _, tpl := range items {
		if tpl.ID == "" {
			t.Fatalf("template missing id: %+v", tpl.Name)
		}
		if seenIDs[tpl.ID] {
			t.Fatalf("duplicate template id %q", tpl.ID)
		}
		seenIDs[tpl.ID] = true

		if strings.TrimSpace(tpl.Name) == "" || strings.TrimSpace(tpl.Description) == "" || strings.TrimSpace(tpl.Compose) == "" {
			t.Fatalf("template %s missing name/description/compose", tpl.ID)
		}
		if !validCats[tpl.Category] {
			t.Fatalf("template %s has invalid category %q", tpl.ID, tpl.Category)
		}
		if catalogCompetitorRe.MatchString(tpl.Name + " " + tpl.Description + " " + tpl.Compose + " " + tpl.Notes) {
			t.Fatalf("template %s contains forbidden upstream PaaS brand name", tpl.ID)
		}
		if catalogBadMacroRe.MatchString(tpl.Compose) {
			t.Fatalf("template %s contains unconverted macro in compose:\n%s", tpl.ID, tpl.Compose)
		}

		// Local icon paths must exist on disk.
		if strings.HasPrefix(tpl.IconURL, "/template-icons/") {
			diskPath := filepath.Join(repoRoot, "web", "static", filepath.FromSlash(strings.TrimPrefix(tpl.IconURL, "/")))
			if _, err := os.Stat(diskPath); err != nil {
				t.Fatalf("template %s references missing icon %s (%v)", tpl.ID, tpl.IconURL, err)
			}
		}

		// Run normalizer with dummy env values for required keys.
		env := map[string]string{}
		for _, ev := range tpl.Env {
			if ev.Key == "" {
				t.Fatalf("template %s has empty env key", tpl.ID)
			}
			if ev.Default != "" {
				env[ev.Key] = ev.Default
			} else if ev.Required {
				env[ev.Key] = "placeholder-value"
			}
		}
		res, err := Normalize(tpl.Compose, env, "/run/user/1000/podman/podman.sock")
		if err != nil {
			t.Fatalf("template %s failed Normalize(): %v", tpl.ID, err)
		}
		if strings.Contains(res.Compose, "{{") {
			t.Fatalf("template %s left {{ placeholder after Normalize()", tpl.ID)
		}

		// Ensure zero duplicate warnings.
		seenWarn := map[string]bool{}
		for _, w := range res.Warnings {
			if seenWarn[w] {
				t.Fatalf("template %s emitted duplicate warning %q", tpl.ID, w)
			}
			seenWarn[w] = true
		}

		// Ensure compose has services map and all named volumes are declared top-level.
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(res.Compose), &doc); err != nil {
			t.Fatalf("template %s normalized YAML invalid: %v", tpl.ID, err)
		}
		svcs, ok := doc["services"].(map[string]any)
		if !ok || len(svcs) == 0 {
			t.Fatalf("template %s missing services map", tpl.ID)
		}
		declaredVols := map[string]bool{}
		if vols, ok := doc["volumes"].(map[string]any); ok {
			for vn := range vols {
				declaredVols[vn] = true
			}
		}
		for sName, rawSvc := range svcs {
			svc, ok := rawSvc.(map[string]any)
			if !ok {
				continue
			}
			rawVols, ok := svc["volumes"].([]any)
			if !ok {
				continue
			}
			for _, rv := range rawVols {
				entry, ok := rv.(string)
				if !ok {
					continue
				}
				src := strings.Split(entry, ":")[0]
				if src == "" || strings.HasPrefix(src, "/") || strings.HasPrefix(src, ".") || strings.Contains(src, "$") {
					continue
				}
				if !declaredVols[src] {
					t.Fatalf("template %s service %s references undeclared named volume %q", tpl.ID, sName, src)
				}
			}
		}
	}
}
