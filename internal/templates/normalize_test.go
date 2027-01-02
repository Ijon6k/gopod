package templates

import (
	"strings"
	"testing"
)

func TestNormalizeRewritesDockerSocket(t *testing.T) {
	compose := `version: "3.8"
services:
  agent:
    image: example/agent:latest
    environment:
      DOCKER_HOST: unix:///var/run/docker.sock
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
`
	res, err := Normalize(compose, nil, "/run/user/1000/podman/podman.sock")
	if err != nil {
		t.Fatalf("normalize failed: %v", err)
	}
	if strings.Contains(res.Compose, "version:") {
		t.Fatalf("expected obsolete version removed: %s", res.Compose)
	}
	if !strings.Contains(res.Compose, "/run/user/1000/podman/podman.sock:/var/run/docker.sock:ro") {
		t.Fatalf("expected rewritten socket source with preserved destination: %s", res.Compose)
	}
	if len(res.Warnings) == 0 {
		t.Fatal("expected socket warnings")
	}
	if len(res.Changes) == 0 {
		t.Fatal("expected change list")
	}
}

func TestNormalizeRendersVarsAndWarns(t *testing.T) {
	compose := `services:
  app:
    image: {{IMAGE}}
    build: .
    ports:
      - "80:80"
    environment:
      TOKEN: "{{TOKEN}}"
`
	res, err := Normalize(compose, map[string]string{"IMAGE": "nginx:alpine"}, "/run/user/1000/podman/podman.sock")
	if err != nil {
		t.Fatalf("normalize failed: %v", err)
	}
	if !strings.Contains(res.Compose, "${IMAGE}") {
		t.Fatalf("expected IMAGE preserved as ${IMAGE} reference: %s", res.Compose)
	}
	if strings.Contains(res.Compose, "nginx:alpine") {
		t.Fatalf("expected plaintext IMAGE value not baked into compose: %s", res.Compose)
	}
	if len(res.Missing) != 1 || res.Missing[0] != "TOKEN" {
		t.Fatalf("expected missing TOKEN, got %v", res.Missing)
	}
	joined := strings.Join(res.Warnings, " ")
	if !strings.Contains(joined, "build") || !strings.Contains(joined, "80") {
		t.Fatalf("expected build and low port warnings, got %v", res.Warnings)
	}
}

func TestNormalizeRendersComposeStyleVariables(t *testing.T) {
	compose := `services:
  app:
    image: nginx:${TAG:-alpine}
    environment:
      SECRET: ${SECRET:?required}
      OPTIONAL: ${OPT:-fallback}
`
	res, err := Normalize(compose, map[string]string{"OPT": "yes", "SECRET": "s3cr3t"}, "/run/user/1000/podman/podman.sock")
	if err != nil {
		t.Fatalf("normalize failed: %v", err)
	}
	if !strings.Contains(res.Compose, "${TAG:-alpine}") || !strings.Contains(res.Compose, "${SECRET:?required}") || !strings.Contains(res.Compose, "${OPT:-fallback}") {
		t.Fatalf("expected compose variable references preserved: %s", res.Compose)
	}
	if strings.Contains(res.Compose, "s3cr3t") || strings.Contains(res.Compose, "yes") {
		t.Fatalf("expected plaintext env values not injected into compose: %s", res.Compose)
	}
	if len(res.Missing) != 0 {
		t.Fatalf("expected no missing vars, got %v", res.Missing)
	}
}

func TestNormalizeDeduplicatesPortWarnings(t *testing.T) {
	compose := `services:
  dns:
    image: example/dns:latest
    ports:
      - "53:53/tcp"
      - "53:53/udp"
`
	res, err := Normalize(compose, nil, "/run/user/1000/podman/podman.sock")
	if err != nil {
		t.Fatalf("normalize failed: %v", err)
	}
	count := 0
	for _, w := range res.Warnings {
		if strings.Contains(w, "host port 53") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected 1 deduplicated port 53 warning, got %d (%v)", count, res.Warnings)
	}
}

func TestNormalizeEvaluatesDynamicLowPortWarning(t *testing.T) {
	compose := `services:
  web:
    image: nginx:alpine
    ports:
      - "${WEB_PORT:-8080}:80"
`
	res, err := Normalize(compose, map[string]string{"WEB_PORT": "80"}, "/run/user/1000/podman/podman.sock")
	if err != nil {
		t.Fatalf("normalize failed: %v", err)
	}
	if !strings.Contains(res.Compose, "${WEB_PORT:-8080}:80") {
		t.Fatalf("expected dynamic port expression preserved in compose: %s", res.Compose)
	}
	joined := strings.Join(res.Warnings, " ")
	if !strings.Contains(joined, "host port 80") {
		t.Fatalf("expected dynamic low port 80 warning, got %v", res.Warnings)
	}
}
