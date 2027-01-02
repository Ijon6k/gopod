package templates

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestParseImportedJSONAliasesAndArray(t *testing.T) {
	data := []byte(`[
		{"title":"App One","compose":"services:\n  app:\n    image: nginx\n","description":"one","categories":["Media"],"logo":"https://cdn.example.com/one.png","env":[{"name":"TOKEN","required":true,"secret":true}]},
		{"name":"App Two","composeYaml":"services:\n  app:\n    image: alpine\n"}
	]`)
	items, err := ParseImportedJSON(data, "catalog.example.com")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 templates, got %d", len(items))
	}
	first := items[0]
	if first.Name != "App One" || first.Category != "Media" || first.Origin != "catalog.example.com" {
		t.Fatalf("unexpected first template: %+v", first)
	}
	if first.IconURL != "https://cdn.example.com/one.png" || len(first.Env) != 1 || first.Env[0].Key != "TOKEN" || !first.Env[0].Required || !first.Env[0].Secret {
		t.Fatalf("unexpected env/icon mapping: %+v", first)
	}
	if items[1].Name != "App Two" || items[1].Origin != "catalog.example.com" {
		t.Fatalf("unexpected second template: %+v", items[1])
	}
}

func TestParseImportedJSONRejectsInvalid(t *testing.T) {
	if _, err := ParseImportedJSON([]byte(`not json`), ""); err == nil {
		t.Fatal("expected invalid JSON error")
	}
	if _, err := ParseImportedJSON([]byte(`{"name":"NoCompose"}`), ""); err == nil {
		t.Fatal("expected missing compose error")
	}
	if _, err := ParseImportedJSON([]byte(`{"name":"BadIcon","compose":"services: {}","iconUrl":"http://insecure.example.com/icon.png"}`), ""); err == nil {
		t.Fatal("expected insecure icon URL rejection")
	}
}

func TestFetchImportedURLWithClient(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"templates":[{"name":"Demo","compose":"services:\n  web:\n    image: nginx\n"}]}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})}
	res, origin, err := fetchImportedURLWithClient(context.Background(), "https://templates.example.com/catalog.json", client)
	if err != nil {
		t.Fatalf("fetch failed: %v", err)
	}
	if len(res.Templates) != 1 || res.Templates[0].Name != "Demo" || origin != "templates.example.com" {
		t.Fatalf("unexpected result: items=%+v origin=%q", res.Templates, origin)
	}
}

func TestFetchImportedURLRejectsPrivateAndLocal(t *testing.T) {
	cases := []string{
		"ftp://example.com/templates.json",
		"http://user:pass@example.com/templates.json",
		"http://localhost/templates.json",
		"http://127.0.0.1/templates.json",
		"http://169.254.169.254/latest/meta-data",
	}
	for _, raw := range cases {
		if _, _, err := FetchImportedURL(context.Background(), raw); err == nil {
			t.Fatalf("expected %q to be rejected", raw)
		}
	}
}

func TestFetchImportedURLBlocksPrivateDial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"Demo","compose":"services: {}"}`))
	}))
	defer srv.Close()
	if _, _, err := FetchImportedURL(context.Background(), srv.URL); err == nil {
		t.Fatal("expected private loopback destination to be blocked")
	}
}

func TestFetchImportedURLRejectsOversizedResponse(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(strings.Repeat("a", maxImportBytes+10))),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})}
	if _, _, err := fetchImportedURLWithClient(context.Background(), "https://templates.example.com/huge.json", client); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size limit error, got %v", err)
	}
}

func TestBlockedImportIPBlocksCGNATAndReservedRanges(t *testing.T) {
	blocked := []string{"100.64.0.1", "100.100.100.200", "198.18.0.1", "192.0.2.1", "0.0.0.0", "127.0.0.1"}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if !blockedImportIP(ip) {
			t.Fatalf("expected %s to be blocked by blockedImportIP", raw)
		}
	}
	if blockedImportIP(net.ParseIP("1.1.1.1")) {
		t.Fatal("public IP 1.1.1.1 should be allowed")
	}
}

func TestParseImportedJSONTruncatesOverLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i <= maxImportTemplates+2; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"name":"App","compose":"services: {}"}`)
	}
	b.WriteString("]")
	res, err := ParseImportedJSONWithStats([]byte(b.String()), "example.com")
	if err != nil {
		t.Fatalf("expected graceful truncation, got %v", err)
	}
	if len(res.Templates) != maxImportTemplates || res.Truncated != 3 {
		t.Fatalf("unexpected stats: len=%d truncated=%d skipped=%d", len(res.Templates), res.Truncated, res.Skipped)
	}
}

func TestParseImportedJSONSupportsPortainerV2V3(t *testing.T) {
	data := []byte(`{
		"version": "2",
		"templates": [
			{
				"type": 1,
				"title": "Whoami Demo",
				"description": "Tiny HTTP echo server",
				"image": "docker.io/traefik/whoami:latest",
				"categories": ["Networking"],
				"logo": "https://cdn.example.com/whoami.png",
				"ports": ["8088:80/tcp"],
				"volumes": [{"container": "/data"}],
				"env": [{"name": "WHOAMI_NAME", "label": "Server name", "default": "gopod"}],
				"restart_policy": "always"
			},
			{
				"type": 3,
				"title": "External Repo Stack",
				"repository": {"url": "https://github.com/example/stack"}
			}
		]
	}`)
	res, err := ParseImportedJSONWithStats(data, "portainer.example.com")
	if err != nil {
		t.Fatalf("portainer parse failed: %v", err)
	}
	if len(res.Templates) != 1 || res.Skipped != 1 {
		t.Fatalf("expected 1 imported and 1 skipped, got %d imported / %d skipped", len(res.Templates), res.Skipped)
	}
	got := res.Templates[0]
	if got.Name != "Whoami Demo" || got.Category != "Networking" || got.IconURL != "https://cdn.example.com/whoami.png" {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	for _, want := range []string{`image: "docker.io/traefik/whoami:latest"`, `restart: "always"`, `"8088:80/tcp"`, `"whoami-demo-data:/data"`, `WHOAMI_NAME: "${WHOAMI_NAME:-gopod}"`, "whoami-demo-data:"} {
		if !strings.Contains(got.Compose, want) {
			t.Fatalf("synthesized compose missing %q:\n%s", want, got.Compose)
		}
	}
}

func TestPortainerSynthesizerBlocksYAMLAndInterpolationInjection(t *testing.T) {
	data := []byte(`{
		"version": "2",
		"templates": [
			{
				"type": 1,
				"title": "Inject Test",
				"image": "docker.io/library/nginx:alpine",
				"restart_policy": "always\n    privileged: true",
				"command": "sh -c \"echo\tbad\"",
				"env": [
					{"name": "FOO: bar", "default": "x"},
					{"name": "1INVALID", "default": "x"},
					{"name": "BAD#KEY", "default": "x"},
					{"name": "INJECT", "default": "x}${AWS_SECRET_ACCESS_KEY}"},
					{"name": "COST", "default": "price$100"}
				]
			}
		]
	}`)
	res, err := ParseImportedJSONWithStats(data, "portainer.example.com")
	if err != nil {
		t.Fatalf("portainer parse failed: %v", err)
	}
	if len(res.Templates) != 1 {
		t.Fatalf("expected 1 template, got %d", len(res.Templates))
	}
	got := res.Templates[0].Compose

	for _, forbidden := range []string{"privileged: true", "FOO: bar", "1INVALID", "BAD#KEY", "AWS_SECRET_ACCESS_KEY", "\t"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("synthesized compose leaked forbidden content %q:\n%s", forbidden, got)
		}
	}
	for _, want := range []string{
		`restart: "unless-stopped"`,
		`command: "sh -c \"echo\tbad\""`,
		`INJECT: "${INJECT:-}"`,
		`COST: "${COST:-price$$100}"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("synthesized compose missing %q:\n%s", want, got)
		}
	}
}
