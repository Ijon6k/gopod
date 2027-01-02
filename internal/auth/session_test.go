package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ijon6k/gopod/internal/db"
)

func newSessionTestRepo(t *testing.T) (*SQLiteRepository, context.Context) {
	t.Helper()
	tempDB := filepath.Join(t.TempDir(), "sessions.db")
	database, err := db.Open(tempDB)
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	repo := NewSQLiteRepository(database.DB)
	ctx := context.Background()
	if err := repo.CreateUser(ctx, User{
		ID:           "u-sess",
		Email:        "sess@test.local",
		PasswordHash: "hash",
		Name:         "Session Tester",
		Role:         "admin",
	}); err != nil {
		t.Fatalf("failed to insert user: %v", err)
	}
	return repo, ctx
}

func TestCreateSessionStoresHashedToken(t *testing.T) {
	repo, ctx := newSessionTestRepo(t)
	raw := "raw-session-token"
	if err := repo.CreateSession(ctx, Session{
		Token:     raw,
		UserID:    "u-sess",
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}

	var stored string
	if err := repo.db.QueryRowContext(ctx, "SELECT token FROM sessions").Scan(&stored); err != nil {
		t.Fatalf("read stored token: %v", err)
	}
	if stored == raw {
		t.Fatalf("session token stored in plaintext")
	}
	if !strings.HasPrefix(stored, sessionTokenPrefix) {
		t.Fatalf("stored token must carry the %q prefix, got %q", sessionTokenPrefix, stored)
	}
	if stored != hashSessionToken(raw) {
		t.Fatalf("stored token is not the expected hash")
	}

	// The raw token resolves; the stored (hashed) form does not double-hash.
	s, u, err := repo.GetSession(ctx, raw)
	if err != nil || s == nil || u == nil {
		t.Fatalf("raw token must resolve (session=%v user=%v err=%v)", s, u, err)
	}
	s, u, err = repo.GetSession(ctx, stored)
	if err != nil || s != nil || u != nil {
		t.Fatalf("stored hashed token must not be usable as a client token")
	}
}

func TestPasswordChangeRevokesOtherSessions(t *testing.T) {
	repo, ctx := newSessionTestRepo(t)

	// Three live sessions plus one legacy plaintext row (skip migration).
	current := "gopod_sess_current123456"
	other := "gopod_sess_other000000000"
	legacy := "raw-legacy-plaintext-token"
	for _, tok := range []string{current, other, legacy} {
		if _, err := repo.db.ExecContext(ctx,
			"INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)",
			tok, "u-sess", time.Now().Add(time.Hour)); err != nil {
			t.Fatalf("insert session: %v", err)
		}
	}

	if err := repo.UpdatePassword(ctx, "u-sess", "newhash"); err != nil {
		t.Fatalf("update password: %v", err)
	}
	if _, err := repo.DeleteOtherSessions(ctx, "u-sess", current); err != nil {
		t.Fatalf("delete other sessions: %v", err)
	}

	// The kept session survives with hashed lookup.
	s, _, err := repo.GetSession(ctx, current)
	if err != nil || s == nil {
		t.Fatalf("current session must survive (session=%v err=%v)", s, err)
	}
	// Stolen tokens — hashed and legacy plaintext — are gone.
	if s, _, _ := repo.GetSession(ctx, other); s != nil {
		t.Fatalf("other session must be revoked")
	}
	if s, _, _ := repo.GetSession(ctx, legacy); s != nil {
		t.Fatalf("legacy plaintext session must be revoked")
	}
	var count int
	if err := repo.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions").Scan(&count); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 surviving session, got %d", count)
	}
}

func TestGetSessionLegacyPlaintextFallback(t *testing.T) {
	repo, ctx := newSessionTestRepo(t)
	if _, err := repo.db.ExecContext(ctx,
		"INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)",
		"legacy-plaintext-token", "u-sess", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	s, u, err := repo.GetSession(ctx, "legacy-plaintext-token")
	if err != nil || s == nil || u == nil {
		t.Fatalf("legacy plaintext token must still resolve (session=%v user=%v err=%v)", s, u, err)
	}
}

func TestMigrateSessionTokensIsIdempotent(t *testing.T) {
	repo, ctx := newSessionTestRepo(t)
	if _, err := repo.db.ExecContext(ctx,
		"INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)",
		"legacy-token-a", "u-sess", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if err := repo.CreateSession(ctx, Session{
		Token:     "already-hashed",
		UserID:    "u-sess",
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("create hashed session: %v", err)
	}

	migrated, err := repo.MigrateSessionTokens(ctx)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if migrated != 1 {
		t.Fatalf("expected 1 migration, got %d", migrated)
	}

	migrated, err = repo.MigrateSessionTokens(ctx)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if migrated != 0 {
		t.Fatalf("migration must be idempotent, second run migrated %d", migrated)
	}

	var plaintext int
	if err := repo.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sessions WHERE token NOT LIKE ?", sessionTokenPrefix+"%").Scan(&plaintext); err != nil {
		t.Fatalf("count plaintext rows: %v", err)
	}
	if plaintext != 0 {
		t.Fatalf("expected no plaintext session tokens after migration, found %d", plaintext)
	}

	// Both sessions keep working through their raw tokens.
	if s, _, err := repo.GetSession(ctx, "legacy-token-a"); err != nil || s == nil {
		t.Fatalf("migrated token must resolve (session=%v err=%v)", s, err)
	}
	if s, _, err := repo.GetSession(ctx, "already-hashed"); err != nil || s == nil {
		t.Fatalf("pre-hashed token must resolve (session=%v err=%v)", s, err)
	}
}

func TestPruneExpiredSessions(t *testing.T) {
	repo, ctx := newSessionTestRepo(t)
	if err := repo.CreateSession(ctx, Session{
		Token:     "expired-token",
		UserID:    "u-sess",
		ExpiresAt: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatalf("create expired session: %v", err)
	}
	if err := repo.CreateSession(ctx, Session{
		Token:     "valid-token",
		UserID:    "u-sess",
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("create valid session: %v", err)
	}

	removed, err := repo.PruneExpiredSessions(ctx)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 pruned session, got %d", removed)
	}
	if s, _, _ := repo.GetSession(ctx, "expired-token"); s != nil {
		t.Fatalf("expired session must be gone")
	}
	if s, _, err := repo.GetSession(ctx, "valid-token"); err != nil || s == nil {
		t.Fatalf("valid session must survive (session=%v err=%v)", s, err)
	}
}

func TestDeleteSessionRemovesHashedAndLegacyRows(t *testing.T) {
	repo, ctx := newSessionTestRepo(t)

	if err := repo.CreateSession(ctx, Session{
		Token:     "delete-me",
		UserID:    "u-sess",
		ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := repo.DeleteSession(ctx, "delete-me"); err != nil {
		t.Fatalf("delete hashed session: %v", err)
	}
	if s, _, _ := repo.GetSession(ctx, "delete-me"); s != nil {
		t.Fatalf("deleted session must not resolve")
	}

	if _, err := repo.db.ExecContext(ctx,
		"INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)",
		"legacy-delete", "u-sess", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if err := repo.DeleteSession(ctx, "legacy-delete"); err != nil {
		t.Fatalf("delete legacy session: %v", err)
	}
	if s, _, _ := repo.GetSession(ctx, "legacy-delete"); s != nil {
		t.Fatalf("deleted legacy session must not resolve")
	}
}

func TestSlidingSessionRenewsOnlyAfterUpdateAge(t *testing.T) {
	repo, ctx := newSessionTestRepo(t)
	svc := NewService(repo)
	now := time.Now()

	// Fresh session (expires in ~3 days): must NOT renew.
	freshTok := "fresh-sliding-tok"
	freshExp := now.Add(SessionTTL)
	if err := repo.CreateSession(ctx, Session{
		Token:     freshTok,
		UserID:    "u-sess",
		ExpiresAt: freshExp,
	}); err != nil {
		t.Fatalf("create fresh session: %v", err)
	}
	sess := &Session{Token: freshTok, UserID: "u-sess", ExpiresAt: freshExp}
	req := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req.AddCookie(&http.Cookie{Name: "gopod_session", Value: freshTok})
	rr := httptest.NewRecorder()
	svc.RefreshSessionIfNeeded(rr, req, sess)
	if len(rr.Result().Cookies()) != 0 {
		t.Fatalf("expected no cookie refresh for fresh session, got %v", rr.Result().Cookies())
	}

	// Older session (>= 24h elapsed, < 2d left): MUST slide forward to ~3 days & set cookie.
	oldTok := "old-sliding-tok"
	oldExp := now.Add(SessionTTL - SessionUpdateAge - time.Minute)
	if err := repo.CreateSession(ctx, Session{
		Token:     oldTok,
		UserID:    "u-sess",
		ExpiresAt: oldExp,
	}); err != nil {
		t.Fatalf("create old session: %v", err)
	}
	oldSess := &Session{Token: oldTok, UserID: "u-sess", ExpiresAt: oldExp}
	req2 := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	req2.AddCookie(&http.Cookie{Name: "gopod_session", Value: oldTok})
	rr2 := httptest.NewRecorder()
	svc.RefreshSessionIfNeeded(rr2, req2, oldSess)
	if !oldSess.ExpiresAt.After(now.Add(SessionTTL - 10*time.Second)) {
		t.Fatalf("expected session extended near 3d TTL, got %v", oldSess.ExpiresAt)
	}
	cookies := rr2.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "gopod_session" || cookies[0].MaxAge != SessionCookieMaxAge {
		t.Fatalf("expected refreshed gopod_session cookie with MaxAge=%d, got %v", SessionCookieMaxAge, cookies)
	}
	got, _, err := repo.GetSession(ctx, oldTok)
	if err != nil || got == nil || !got.ExpiresAt.After(now.Add(SessionTTL-10*time.Second)) {
		t.Fatalf("expected DB session extended, got sess=%v err=%v", got, err)
	}
}
