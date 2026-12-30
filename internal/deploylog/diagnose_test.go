package deploylog

import (
	"strings"
	"testing"
)

func TestDiagnose_AllSignatures(t *testing.T) {
	tests := []struct {
		name       string
		lines      []string
		wantCode   string
		wantDetail string
	}{
		{
			name: "missing bind mount",
			lines: []string{
				"[03:45:10] Error: statfs /home/pixy/.local/share/gopod/data/compose/codeva/codeva-tes-978e79/code/infra/postgres/init.sql: no such file or directory",
			},
			wantCode:   "MISSING_BIND_MOUNT",
			wantDetail: "./infra/postgres/init.sql",
		},
		{
			name: "missing env var python runtime error",
			lines: []string{
				"[03:29:40] RuntimeError: POSTGRES_PASSWORD is required",
			},
			wantCode:   "MISSING_ENV_VAR",
			wantDetail: "POSTGRES_PASSWORD",
		},
		{
			name: "missing env var compose wording",
			lines: []string{
				"WARNING: The DB_HOST variable is not set. Defaulting to a blank string.",
				"ERROR: environment variable 'API_SECRET' is not set",
			},
			wantCode:   "MISSING_ENV_VAR",
			wantDetail: "API_SECRET",
		},
		{
			name: "registry unauthorized",
			lines: []string{
				"[03:39:25] Trying to pull ghcr.io/ijon6k/codeva-admin:sha-80afb36...",
				"[03:39:25] Error: initializing source docker://ghcr.io/ijon6k/codeva-admin:sha-80afb36: unable to retrieve auth token: invalid username/password: unauthorized",
			},
			wantCode:   "REGISTRY_UNAUTHORIZED",
			wantDetail: "ghcr.io",
		},
		{
			name: "port conflict",
			lines: []string{
				"Error: rootlessport cannot expose privileged port or listen on tcp 0.0.0.0:8080: address already in use",
			},
			wantCode: "PORT_CONFLICT",
		},
		{
			name: "git auth failed",
			lines: []string{
				"fatal: could not read Username for 'https://github.com': terminal prompts disabled",
			},
			wantCode: "GIT_AUTH_FAILED",
		},
		{
			name: "image not found",
			lines: []string{
				"Trying to pull ghcr.io/ijon6k/missing-app:v9.9.9...",
				"Error: initializing source docker://ghcr.io/ijon6k/missing-app:v9.9.9: reading manifest v9.9.9 in ghcr.io/ijon6k/missing-app: manifest unknown",
			},
			wantCode:   "IMAGE_NOT_FOUND",
			wantDetail: "ghcr.io/ijon6k/missing-app:v9.9.9",
		},
		{
			name: "oom killed",
			lines: []string{
				"container exited unexpectedly: exit status 137",
			},
			wantCode: "OOM_KILLED",
		},
		{
			name: "healthcheck timeout",
			lines: []string{
				"[ERROR] Service did not become healthy within 60s",
			},
			wantCode: "HEALTHCHECK_TIMEOUT",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Diagnose(tc.lines)
			if len(got) != 1 {
				t.Fatalf("expected 1 diagnostic, got %d: %+v", len(got), got)
			}
			if got[0].Code != tc.wantCode {
				t.Errorf("code = %q, want %q", got[0].Code, tc.wantCode)
			}
			if tc.wantDetail != "" && got[0].Detail != tc.wantDetail {
				t.Errorf("detail = %q, want %q", got[0].Detail, tc.wantDetail)
			}
			hints := FormatHints(got)
			if len(hints) != 1 || !strings.HasPrefix(hints[0], "[HINT] ") {
				t.Errorf("unexpected formatted hints: %v", hints)
			}
		})
	}
}

func TestDiagnose_ZeroFalsePositives(t *testing.T) {
	lines := []string{
		"[03:45:00] [STEP] Starting deployment for service 'web' (type: compose, trigger: manual)",
		"[03:45:01] [INFO] Git HEAD: 13594f7 (fix(postgres): track infra/postgres/init.sql)",
		"[03:45:02] [WARN] Relative file mount ./infra/postgres/init.sql does not exist in workspace; skipping auto-mkdir",
		"[03:45:05] [OK] Compose stack deployed successfully and containers are active.",
		"[03:45:06] [HINT] Old hint about unauthorized manifest unknown statfs /x: no such file or directory",
	}
	got := Diagnose(lines)
	if len(got) != 0 {
		t.Fatalf("expected 0 diagnostics for benign/healthy/hint lines, got: %+v", got)
	}
}

func TestDiagnose_DeduplicatesRepeatedErrors(t *testing.T) {
	lines := []string{
		"Trying to pull ghcr.io/ijon6k/a:1",
		"Error: unable to retrieve auth token: unauthorized",
		"Trying to pull ghcr.io/ijon6k/b:1",
		"Error: unable to retrieve auth token: unauthorized",
	}
	got := Diagnose(lines)
	if len(got) != 1 {
		t.Fatalf("expected 1 deduplicated ghcr.io diagnostic, got %d: %+v", len(got), got)
	}
}
