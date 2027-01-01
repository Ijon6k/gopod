package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/auth"
)

func TestCanExecContainersIsOptInEvenForAdminAndPresets(t *testing.T) {
	admin := &auth.User{ID: "u-admin", Email: "admin@example.com", Role: "admin"}
	if admin.EffectivePermissions().CanExecContainers {
		t.Fatal("admin effective permissions must keep canExecContainers OFF by default")
	}
	if admin.HasPermission(auth.PermissionExecContainers) {
		t.Fatal("admin must not implicitly hold canExecContainers")
	}
	if !admin.HasPermission(auth.PermissionDeployServices) {
		t.Fatal("admin should retain implicit regular permissions")
	}
	admin.Permissions.CanExecContainers = true
	if !admin.HasPermission(auth.PermissionExecContainers) {
		t.Fatal("explicit canExecContainers opt-in should grant permission")
	}
	for _, preset := range []string{auth.TokenPresetObserver, auth.TokenPresetOperator, auth.TokenPresetSysadmin} {
		perms, ok := auth.PresetPermissions(preset)
		if !ok {
			t.Fatalf("preset %s missing", preset)
		}
		if perms.CanExecContainers {
			t.Fatalf("preset %s must keep canExecContainers OFF", preset)
		}
	}
	// Non-admin tokens cannot escalate beyond the owning account's permissions.
	member := &auth.User{ID: "u-member", Role: "member", Permissions: auth.UserPermissions{CanExecContainers: false}}
	probe := &auth.APIToken{Permissions: auth.UserPermissions{CanExecContainers: true}}
	if auth.EffectiveTokenPermissions(probe, member).CanExecContainers {
		t.Fatal("token permissions must be clamped to the owning non-admin user")
	}
	member.Permissions.CanExecContainers = true
	if !auth.EffectiveTokenPermissions(probe, member).CanExecContainers {
		t.Fatal("explicit permission on both token and member should allow exec")
	}
}

func TestToolCountMetricsDecorateTokensAndSummary(t *testing.T) {
	svc, _, handler, _, admin, sessTok, _ := setupTokenTestEnv(t)
	ctx := context.Background()
	svc.SetToolCounter(func(p auth.UserPermissions) (int, int) {
		n := 0
		for _, perm := range []auth.Permission{
			auth.PermissionViewMonitoring,
			auth.PermissionViewActivity,
			auth.PermissionAccessRuntime,
			auth.PermissionDeployServices,
			auth.PermissionManageBackups,
			auth.PermissionRevealSecrets,
			auth.PermissionExecContainers,
		} {
			if p.Has(perm) {
				n++
			}
		}
		return n, 10
	})
	created, err := svc.CreateAPIToken(ctx, admin, auth.CreateAPITokenRequest{Name: "tools", Preset: auth.TokenPresetObserver}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	if created.APIToken.TotalTools != 10 || created.APIToken.EnabledTools == 0 {
		t.Fatalf("expected decorated create response counts, got %+v", created.APIToken)
	}
	listed, err := svc.ListAPITokens(ctx, admin)
	if err != nil || len(listed) != 1 || listed[0].TotalTools != 10 {
		t.Fatalf("expected decorated list token counts, got %+v err=%v", listed, err)
	}
	summary := svc.ToolCountsSummary()
	if summary.Total != 10 || summary.Presets[auth.TokenPresetObserver].Total != 10 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.Presets["sysadminWithSecretReveal"].Enabled != summary.Presets[auth.TokenPresetSysadmin].Enabled+1 {
		t.Fatalf("expected sysadmin secret reveal preset to add one tool: %+v", summary.Presets)
	}

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, "/api/auth/tool-counts", nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"total":10`) || !strings.Contains(rr.Body.String(), `"observer"`) {
		t.Fatalf("tool-counts endpoint got %d body=%s", rr.Code, rr.Body.String())
	}
}
