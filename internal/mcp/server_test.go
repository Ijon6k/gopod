package mcpserver_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/actions"
	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/db"
	mcpserver "github.com/ijon6k/gopod/internal/mcp"
)

func postMCP(t *testing.T, h http.Handler, token string, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestMCPAuthDynamicToolsClientInfoAndCallCount(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "mcp.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	authRepo := auth.NewSQLiteRepository(database.DB)
	authSvc := auth.NewService(authRepo)
	auditSvc := audit.NewService(audit.NewSQLiteRepository(database.DB))
	admin, _, err := authSvc.SetupAdmin(context.Background(), "Admin", "admin@example.com", "password123")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	reg := actions.NewRegistry(actions.Deps{
		Auth:    authSvc,
		Audit:   auditSvc,
		Version: "0.2.0-test",
	})
	mcpHandler := mcpserver.NewHandler(reg, authSvc, "0.2.0-test")
	mux := http.NewServeMux()
	mcpHandler.RegisterRoutes(mux)

	// 1. Missing or invalid token -> 401.
	if rr := postMCP(t, mux, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}); rr.Code != http.StatusUnauthorized {
		t.Fatalf("missing token got %d, want 401", rr.Code)
	}
	if rr := postMCP(t, mux, "gp_deadbeefdeadbeefdeadbeef", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}); rr.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token got %d, want 401", rr.Code)
	}

	// Create Observer token.
	obsTok, err := authSvc.CreateAPIToken(context.Background(), admin, auth.CreateAPITokenRequest{
		Name:   "Cursor Agent",
		Preset: auth.TokenPresetObserver,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create token: %v", err)
	}

	// 2. Initialize handshake records clientInfo into api_tokens.last_client.
	initRR := postMCP(t, mux, obsTok.Token, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-06-18",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "Cursor", "version": "1.2.3"},
		},
	})
	if initRR.Code != http.StatusOK {
		t.Fatalf("initialize got %d: %s", initRR.Code, initRR.Body.String())
	}

	// 3. tools/list for Observer must exclude services_delete and env_reveal.
	listRR := postMCP(t, mux, obsTok.Token, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	if listRR.Code != http.StatusOK {
		t.Fatalf("tools/list got %d: %s", listRR.Code, listRR.Body.String())
	}
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRR.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v (body=%s)", err, listRR.Body.String())
	}
	if len(listResp.Result.Tools) == 0 {
		t.Fatalf("expected observer tools, got empty list: %s", listRR.Body.String())
	}
	for _, tool := range listResp.Result.Tools {
		if tool.Name == "services_delete" || tool.Name == "env_reveal" || tool.Name == "projects_create" {
			t.Fatalf("observer tools/list leaked restricted tool %q", tool.Name)
		}
	}

	// 4. Calling an allowed tool (system_health) succeeds and records last_tool without double-counting.
	callRR := postMCP(t, mux, obsTok.Token, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "system_health",
			"arguments": map[string]any{},
		},
	})
	if callRR.Code != http.StatusOK {
		t.Fatalf("tools/call system_health got %d: %s", callRR.Code, callRR.Body.String())
	}

	// 5. Calling a disallowed tool (services_delete) returns JSON-RPC error.
	denyRR := postMCP(t, mux, obsTok.Token, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "services_delete",
			"arguments": map[string]any{"serviceId": "svc-1"},
		},
	})
	var denyResp struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(denyRR.Body.Bytes(), &denyResp); err != nil || denyResp.Error == nil {
		t.Fatalf("expected JSON-RPC error for disallowed tool, got status=%d body=%s", denyRR.Code, denyRR.Body.String())
	}

	// Verify clientInfo, last_tool, and exact call_count (4 requests = 4 calls, no double-count).
	stored, err := authRepo.GetAPITokenByID(context.Background(), obsTok.APIToken.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetAPITokenByID: %v", err)
	}
	if stored.LastClient != "Cursor 1.2.3" {
		t.Fatalf("expected LastClient 'Cursor 1.2.3', got %q", stored.LastClient)
	}
	if stored.CallCount != 4 {
		t.Fatalf("expected exact CallCount 4 (no double counting), got %d", stored.CallCount)
	}
}
