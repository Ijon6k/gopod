package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

func TestUserInvitationsLifecycle(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "invites.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	if _, err := database.Exec(`INSERT INTO projects (id, name) VALUES ('proj-1', 'Demo')`); err != nil {
		t.Fatalf("seed project: %v", err)
	}

	repo := NewSQLiteRepository(database.DB)
	svc := NewService(repo)
	ac := NewAccessChecker(database.DB)
	mw := NewMiddleware(svc)
	mw.SetAccessChecker(ac)

	ctx := context.Background()
	_, adminSess, err := svc.SetupAdmin(ctx, "Admin", "admin@example.com", "supersecret123")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	mux := http.NewServeMux()
	RegisterInvitationRoutes(mux, mw, ac, svc, nil)

	// 1. Admin creates member invitation scoped to proj-1
	body := `{"email":"dev@example.com","role":"member","permissions":{"canViewMonitoring":true,"canDeployServices":true},"projectScopes":[{"projectId":"proj-1"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/auth/invitations", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+adminSess)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 create invite, got %d (%s)", rr.Code, rr.Body.String())
	}
	var created CreateInvitationResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode invite: %v", err)
	}
	if created.Token == "" || created.Invitation.Status != "pending" {
		t.Fatalf("unexpected created invite: %+v", created)
	}

	// 2. Public preview works and omits sensitive fields
	req = httptest.NewRequest(http.MethodGet, "/api/auth/invitations/"+created.Token, nil)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 preview, got %d (%s)", rr.Code, rr.Body.String())
	}
	var preview InvitationPreview
	_ = json.Unmarshal(rr.Body.Bytes(), &preview)
	if !preview.Valid || preview.Email != "dev@example.com" || preview.Role != "member" {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	// 3. Accept invitation sets password, assigns project scope, and sets 3-day cookie
	acceptBody := `{"name":"Dev User","password":"devpassword123"}`
	req = httptest.NewRequest(http.MethodPost, "/api/auth/invitations/"+created.Token+"/accept", bytes.NewBufferString(acceptBody))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 accept, got %d (%s)", rr.Code, rr.Body.String())
	}
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "gopod_session" || cookies[0].MaxAge != SessionCookieMaxAge {
		t.Fatalf("expected 3-day gopod_session cookie, got %v", cookies)
	}

	// 4. Re-using the same token must fail
	req = httptest.NewRequest(http.MethodPost, "/api/auth/invitations/"+created.Token+"/accept", bytes.NewBufferString(acceptBody))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on reused invite, got %d", rr.Code)
	}

	// 5. Verify project scope persisted
	user, err := repo.GetUserByEmail(ctx, "dev@example.com")
	if err != nil || user == nil {
		t.Fatalf("expected created user, err=%v", err)
	}
	ok, _ := ac.CanAccessProject(ctx, user.ID, "proj-1")
	if !ok {
		t.Fatalf("expected accepted user to have proj-1 access")
	}
}
