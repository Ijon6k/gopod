package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
)

func TestAPITokenHandlersRecordWebSourceAndRequestID(t *testing.T) {
	_, _, handler, auditSvc, admin, sessTok, _ := setupTokenTestEnv(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	body, _ := json.Marshal(map[string]any{
		"name":   "Browser Created",
		"preset": "observer",
	})
	createReq := httptest.NewRequest(http.MethodPost, "/api/auth/tokens", bytes.NewReader(body))
	createReq.Header.Set("Authorization", "Bearer "+sessTok)
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("X-Request-ID", "req-web-token-test")
	createRR := httptest.NewRecorder()
	mux.ServeHTTP(createRR, createReq)
	if createRR.Code != http.StatusCreated {
		t.Fatalf("create token got %d: %s", createRR.Code, createRR.Body.String())
	}

	var created auth.CreateAPITokenResponse
	if err := json.Unmarshal(createRR.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/api/auth/tokens/"+created.APIToken.ID, nil)
	delReq.Header.Set("Authorization", "Bearer "+sessTok)
	delReq.Header.Set("X-Request-ID", "req-web-token-test")
	delRR := httptest.NewRecorder()
	mux.ServeHTTP(delRR, delReq)
	if delRR.Code != http.StatusOK {
		t.Fatalf("revoke token got %d: %s", delRR.Code, delRR.Body.String())
	}

	logs, _, _, err := auditSvc.ListCursor(context.Background(), audit.CursorFilter{Limit: 10})
	if err != nil {
		t.Fatalf("list audit logs: %v", err)
	}
	seen := map[string]bool{}
	for _, entry := range logs {
		if entry.Action == "api_token.create" || entry.Action == "api_token.revoke" {
			seen[entry.Action] = true
			if entry.Source != "web" || entry.AuthMethod != "session" || entry.ActorEmail != admin.Email || entry.RequestID != "req-web-token-test" {
				t.Fatalf("unexpected audit metadata for %s: source=%q auth=%q email=%q reqId=%q",
					entry.Action, entry.Source, entry.AuthMethod, entry.ActorEmail, entry.RequestID)
			}
		}
	}
	if !seen["api_token.create"] || !seen["api_token.revoke"] {
		t.Fatalf("expected both api_token.create and api_token.revoke in audit trail, got %v", seen)
	}
}
