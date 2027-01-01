package actions

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/runtime"
)

func TestContainerExecTargetGuards(t *testing.T) {
	labeled := map[string]string{"io.gopod.service": "svc-1", "io.gopod.project": "proj-1"}
	for _, control := range []string{"gopod", "gopod-caddy", "gopod-infra", "/gopod-server", "GOPOD"} {
		if err := validateContainerExecTarget(control, map[string]string{"io.gopod.service": "svc-1"}); !errors.Is(err, ErrForbidden) {
			t.Fatalf("expected control-plane target %q to be forbidden, got %v", control, err)
		}
	}
	if err := validateContainerExecTarget("random-container", nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected unlabeled container to be forbidden, got %v", err)
	}
	if err := validateContainerExecTarget("random-container", map[string]string{"foo": "bar"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected non-GOPOD labeled container to be forbidden, got %v", err)
	}
	if err := validateContainerExecTarget("app-1", labeled); err != nil {
		t.Fatalf("expected GOPOD-labeled workload container to pass, got %v", err)
	}
	composeLabeled := map[string]string{"com.docker.compose.project": "compose-demo", "com.docker.compose.service": "api"}
	if err := validateContainerExecTarget("demo-api", composeLabeled); err != nil {
		t.Fatalf("expected Compose-labeled workload container to pass, got %v", err)
	}
}

func TestValidateExecArgvBounds(t *testing.T) {
	if err := validateExecArgv(nil); !errors.Is(err, ErrBadInput) {
		t.Fatalf("empty argv should be rejected, got %v", err)
	}
	if err := validateExecArgv([]string{"  "}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("blank executable should be rejected, got %v", err)
	}
	if err := validateExecArgv([]string{"sh", "-c", "echo\x00bad"}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("NUL byte should be rejected, got %v", err)
	}
	tooMany := make([]string, 65)
	tooMany[0] = "true"
	if err := validateExecArgv(tooMany); !errors.Is(err, ErrBadInput) {
		t.Fatalf("too many args should be rejected, got %v", err)
	}
	if err := validateExecArgv([]string{"cat", strings.Repeat("x", 17*1024)}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("oversized argv should be rejected, got %v", err)
	}
	if err := validateExecArgv([]string{"cat", "/etc/hostname"}); err != nil {
		t.Fatalf("valid argv should pass, got %v", err)
	}
}

func TestResolveExecContainerOwnershipAndAmbiguity(t *testing.T) {
	containers := []podman.ContainerItem{
		{ID: "aaa111", Names: []string{"/app-web-1"}, Labels: map[string]string{"io.gopod.service": "svc-1", "io.gopod.project": "proj-1"}},
		{ID: "bbb222", Names: []string{"/app-worker-1"}, Labels: map[string]string{"io.gopod.service": "svc-1", "io.gopod.project": "proj-1"}},
		{ID: "ccc333", Names: []string{"/gopod-caddy"}, Labels: map[string]string{"io.gopod.service": "other"}},
		{ID: "ddd444", Names: []string{"/other-app"}, Labels: map[string]string{"io.gopod.service": "svc-2", "io.gopod.project": "proj-1"}},
		{ID: "eee555", Names: []string{"/unlabeled"}},
	}
	if _, _, err := resolveExecContainer("svc-1", "", containers); !errors.Is(err, ErrBadInput) {
		t.Fatalf("ambiguous multi-container service should require containerId, got %v", err)
	}
	name, id, err := resolveExecContainer("svc-1", "app-worker-1", containers)
	if err != nil || name != "app-worker-1" || id != "bbb222" {
		t.Fatalf("expected worker resolution, got %q %q %v", name, id, err)
	}
	if _, _, err := resolveExecContainer("svc-1", "gopod-caddy", containers); !errors.Is(err, ErrForbidden) {
		t.Fatalf("control-plane container must be forbidden, got %v", err)
	}
	if _, _, err := resolveExecContainer("svc-1", "unlabeled", containers); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unlabeled container must be forbidden, got %v", err)
	}
	if _, _, err := resolveExecContainer("svc-1", "other-app", containers); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-service container must be forbidden, got %v", err)
	}
	single := []podman.ContainerItem{{ID: "s1", Names: []string{"/solo"}, Labels: map[string]string{"io.gopod.service": "svc-solo"}}}
	if name, id, err := resolveExecContainer("svc-solo", "", single); err != nil || name != "solo" || id != "s1" {
		t.Fatalf("expected single container resolution, got %q %q %v", name, id, err)
	}
	compose := []podman.ContainerItem{{ID: "c1", Names: []string{"/demo-api"}, Labels: map[string]string{"com.docker.compose.project": "compose-demo", "com.docker.compose.service": "api"}}}
	if name, id, err := resolveExecContainer("compose-demo", "", compose); err != nil || name != "demo-api" || id != "c1" {
		t.Fatalf("expected compose container resolution, got %q %q %v", name, id, err)
	}
}

func TestContainerExecRedactionAndAuditTarget(t *testing.T) {
	secrets := []string{"super-secret-value", "gp_0123456789abcdef0123456789abcdef"}
	argv := []string{"env", "DB_PASSWORD=super-secret-value", "TOKEN=gp_0123456789abcdef0123456789abcdef"}
	cmdLine := RedactText(strings.Join(argv, " "), secrets)
	if strings.Contains(cmdLine, "super-secret-value") || strings.Contains(cmdLine, "gp_0123456789abcdef") {
		t.Fatalf("expected command redaction, got %q", cmdLine)
	}
	res := runtime.ExecResult{Stdout: "boot failed for super-secret-value", Stderr: "auth gp_0123456789abcdef0123456789abcdef", ExitCode: 2}
	payload, redacted := formatExecResult("svc-1", "app-1", res, cmdLine, secrets)
	stdout, _ := payload["stdout"].(string)
	stderr, _ := payload["stderr"].(string)
	if strings.Contains(stdout, "super-secret-value") || strings.Contains(stderr, "gp_0123456789abcdef") {
		t.Fatalf("expected output redaction, got stdout=%q stderr=%q", stdout, stderr)
	}
	if redacted.Stdout != stdout || redacted.Stderr != stderr {
		t.Fatalf("redacted result mismatch")
	}
	auditTarget := execAuditTarget("app-1", 2, cmdLine)
	if !strings.Contains(auditTarget, "container=app-1") || !strings.Contains(auditTarget, "exitCode=2") || strings.Contains(auditTarget, "super-secret-value") {
		t.Fatalf("unexpected audit target %q", auditTarget)
	}
	longTarget := execAuditTarget("app-1", 0, strings.Repeat("x", 600))
	if len(longTarget) > 503 || !strings.HasSuffix(longTarget, "...") {
		t.Fatalf("expected audit target truncation, got len=%d", len(longTarget))
	}
}

func TestContainerExecRequiresExplicitPermissionEvenForAdmin(t *testing.T) {
	admin := &auth.User{ID: "usr_1", Email: "admin@example.com", Role: "admin"}
	reg := NewRegistry(Deps{})
	args := json.RawMessage(`{"serviceId":"svc-1","argv":["true"]}`)
	if _, err := reg.Execute(context.Background(), Caller{User: admin}, "container_exec", args); !errors.Is(err, ErrForbidden) {
		t.Fatalf("admin session must not bypass container_exec permission, got %v", err)
	}
	sysPerms, _ := auth.PresetPermissions(auth.TokenPresetSysadmin)
	if _, err := reg.Execute(context.Background(), Caller{User: admin, Token: &auth.APIToken{Permissions: sysPerms, Name: "sys"}}, "container_exec", args); !errors.Is(err, ErrForbidden) {
		t.Fatalf("sysadmin token preset must not expose container_exec, got %v", err)
	}
}
