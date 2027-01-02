package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/ijon6k/gopod/pkg/crypto"
)

// Notifier dispatches security alerts without coupling auth to internal/notifications.
type Notifier interface {
	NotifyAsync(event, title, message string, fields map[string]string)
}

type mfaStore interface {
	GetUserMFA(ctx context.Context, userID string) (secretEnc string, enabled bool, recoveryHashes string, err error)
	SetUserMFA(ctx context.Context, userID, secretEnc string, enabled bool, recoveryHashes string) error
	HasKnownSessionIP(ctx context.Context, userID, ipAddr string) (bool, error)
}

// AuditRecorder records security and operational audit logs.
type AuditRecorder interface {
	Record(ctx context.Context, action, actor, target, category, ip, status string) error
}

// ActivityRecorder records operational activity logs.
type ActivityRecorder interface {
	Record(ctx context.Context, actor, action, resourceType, resourceID, projectID, serviceID, status, message, ip string)
}

// Service encapsulates authentication and user session business logic.
type Service struct {
	repo          Repository
	tokenRepo     APITokenRepository
	access        *AccessChecker
	audit         AuditRecorder
	activity      ActivityRecorder
	notifier      Notifier
	grantManager  *StreamGrantManager
	mfaChallenges *MFAChallengeStore
	toolCounter   func(UserPermissions) (enabled, total int)
}

// NewService creates a new auth domain service.
func NewService(repo Repository) *Service {
	svc := &Service{
		repo:          repo,
		grantManager:  NewStreamGrantManager(60 * time.Second),
		mfaChallenges: NewMFAChallengeStore(),
	}
	if tr, ok := repo.(APITokenRepository); ok {
		svc.tokenRepo = tr
	}
	return svc
}

// SetAPITokenRepository configures the scoped API token store.
func (s *Service) SetAPITokenRepository(tr APITokenRepository) {
	s.tokenRepo = tr
}

// SetAccessChecker attaches the project-membership store for token scope enforcement.
func (s *Service) SetAccessChecker(ac *AccessChecker) {
	s.access = ac
}

// SetToolCounter configures the callback used to compute enabled/total MCP tool
// counts for token and preset UI metadata without importing the actions package.
func (s *Service) SetToolCounter(fn func(UserPermissions) (enabled, total int)) {
	s.toolCounter = fn
}

// SetAuditRecorder configures audit recording.
func (s *Service) SetAuditRecorder(ar AuditRecorder) {
	s.audit = ar
}

// SetActivityRecorder configures activity recording without circular imports.
func (s *Service) SetActivityRecorder(act ActivityRecorder) {
	s.activity = act
}

// SetNotifier attaches optional security alert dispatch (e.g. new-IP login).
func (s *Service) SetNotifier(n Notifier) {
	s.notifier = n
}

// GenerateRandomToken generates cryptographically secure hex tokens.
func GenerateRandomToken(bytesLen int) (string, error) {
	b := make([]byte, bytesLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ExtractBearerToken retrieves the raw token from Authorization: Bearer <token> only.
func ExtractBearerToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	return ""
}

// ExtractTokenHeader retrieves the session token from the session cookie or
// the Authorization bearer header only.
func ExtractTokenHeader(r *http.Request) string {
	if cookie, err := r.Cookie("gopod_session"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	return ExtractBearerToken(r)
}

// ExtractToken retrieves the session token from Cookie, Bearer header, or
// query param.
//
// security: the query parameter announces the token in proxy and access logs
// plus browser history, so only the streaming endpoints that cannot set
// headers (EventSource / WebSocket) may go through GetSessionUserAllowQuery.
// Every other route must resolve credentials from headers — see
// Middleware.RequireAuth.
func ExtractToken(r *http.Request) string {
	if token := ExtractTokenHeader(r); token != "" {
		return token
	}
	if q := r.URL.Query().Get("token"); q != "" {
		return q
	}
	return ""
}

const (
	// SessionTTL is the sliding session lifetime (3 days).
	SessionTTL = 3 * 24 * time.Hour
	// SessionUpdateAge is the minimum age before an active request extends the session.
	SessionUpdateAge = 24 * time.Hour
	// SessionCookieMaxAge mirrors SessionTTL in seconds for cookie Max-Age.
	SessionCookieMaxAge = 3 * 24 * 60 * 60
)

// RefreshSessionIfNeeded extends the session TTL in SQLite and refreshes the
// gopod_session cookie when at least SessionUpdateAge has elapsed since issue
// or the last renewal (sliding 3-day window).
func (s *Service) RefreshSessionIfNeeded(w http.ResponseWriter, r *http.Request, sess *Session) {
	if s == nil || s.repo == nil || sess == nil || sess.ExpiresAt.IsZero() {
		return
	}
	now := time.Now()
	// Renew once remaining lifetime drops below (SessionTTL - SessionUpdateAge),
	// i.e. >= 24h elapsed since issue/last extension.
	if !now.Add(SessionTTL - SessionUpdateAge).After(sess.ExpiresAt) {
		return
	}
	tok := ExtractTokenHeader(r)
	if tok == "" {
		return
	}
	newExp := now.Add(SessionTTL)
	ext, ok := s.repo.(interface {
		ExtendSession(ctx context.Context, token string, expiresAt time.Time) error
	})
	if !ok {
		return
	}
	if err := ext.ExtendSession(r.Context(), tok, newExp); err != nil {
		return
	}
	sess.ExpiresAt = newExp
	if c, err := r.Cookie("gopod_session"); err == nil && c.Value != "" {
		setSessionCookie(w, r, c.Value, SessionCookieMaxAge)
	}
}

// GetSessionUser resolves the session and associated user from cookie or
// bearer credentials only.
func (s *Service) GetSessionUser(r *http.Request) (*Session, *User, error) {
	return s.sessionUserByToken(ExtractTokenHeader(r), r)
}

// GetSessionUserAllowQuery additionally accepts a ?token= query parameter.
// Reserved for the SSE/WebSocket endpoints that cannot set request headers.
func (s *Service) GetSessionUserAllowQuery(r *http.Request) (*Session, *User, error) {
	return s.sessionUserByToken(ExtractToken(r), r)
}

// sessionUserByToken looks up an active session for a raw token value.
func (s *Service) sessionUserByToken(token string, r *http.Request) (*Session, *User, error) {
	if s.repo == nil {
		return nil, nil, errors.New("repository not initialized")
	}
	if token == "" {
		return nil, nil, nil
	}
	sess, user, err := s.repo.GetSession(r.Context(), token)
	if err != nil || sess == nil || user == nil {
		return sess, user, err
	}
	if time.Since(sess.LastSeenAt) >= 5*time.Minute {
		_ = s.repo.TouchSessionLastSeen(r.Context(), token, time.Now())
	}
	if sess.IPAddress == "" || sess.UserAgent == "" {
		if bf, ok := s.repo.(interface {
			BackfillSessionMeta(ctx context.Context, token, ipAddr, userAgent string) error
		}); ok {
			_ = bf.BackfillSessionMeta(r.Context(), token, ClientIP(r), r.UserAgent())
		}
	}
	return sess, user, nil
}

// CountUsers returns the total count of registered users.
func (s *Service) CountUsers(ctx context.Context) (int, error) {
	if s.repo == nil {
		return 0, errors.New("repository not initialized")
	}
	return s.repo.CountUsers(ctx)
}

// setupGuard serializes first-run initialization within this process. Count
// and Create are not in one transaction, so two racing setup requests could
// both pass the count check and mint two administrators (the users.email
// UNIQUE constraint only blocks identical emails). MySQL-style BEGIN
// IMMEDIATE serialisation would be a repo-wide change; a process-level mutex
// covers the single-binary trust model.
var setupGuard sync.Mutex

// SetupAdmin creates the initial administrator user and session.
func (s *Service) SetupAdmin(ctx context.Context, name, email, password string) (*User, string, error) {
	return s.SetupAdminWithMeta(ctx, name, email, password, "", "")
}

// SetupAdminWithMeta creates the initial administrator user and session with client metadata.
func (s *Service) SetupAdminWithMeta(ctx context.Context, name, email, password, ipAddr, userAgent string) (*User, string, error) {
	setupGuard.Lock()
	defer setupGuard.Unlock()

	count, err := s.CountUsers(ctx)
	if err != nil {
		return nil, "", err
	}
	if count > 0 {
		return nil, "", errors.New("cluster is already initialized")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, "", err
	}

	randHex, _ := GenerateRandomToken(8)
	user := User{
		ID:           "usr_" + randHex,
		Email:        email,
		PasswordHash: string(hash),
		Name:         name,
		Role:         "admin",
		Permissions:  AllPermissions(),
		CreatedAt:    time.Now(),
	}

	if err := s.repo.CreateUser(ctx, user); err != nil {
		return nil, "", err
	}

	token, err := GenerateRandomToken(32)
	if err != nil {
		return nil, "", err
	}
	sidHex, _ := GenerateRandomToken(12)
	now := time.Now()
	session := Session{
		ID:         "ses_" + sidHex,
		Token:      token,
		UserID:     user.ID,
		IPAddress:  strings.TrimSpace(ipAddr),
		UserAgent:  SanitizeUserAgent(userAgent),
		LastSeenAt: now,
		ExpiresAt:  now.Add(SessionTTL),
		CreatedAt:  now,
	}

	if err := s.repo.CreateSession(ctx, session); err != nil {
		return nil, "", err
	}

	return &user, token, nil
}

// Login verifies user credentials and creates a new authenticated session.
func (s *Service) Login(ctx context.Context, email, password string) (*User, string, error) {
	return s.LoginWithMeta(ctx, email, password, "", "")
}

// LoginWithMeta verifies credentials and persists session IP + User-Agent telemetry.
func (s *Service) LoginWithMeta(ctx context.Context, email, password, ipAddr, userAgent string) (*User, string, error) {
	user, token, mfaToken, err := s.LoginStepWithMeta(ctx, email, password, ipAddr, userAgent)
	if err != nil {
		return nil, "", err
	}
	if mfaToken != "" {
		return nil, "", errors.New("two-factor authentication code required")
	}
	return user, token, nil
}

// LoginStepWithMeta verifies password and returns either a full session token or a short-lived mfaToken challenge.
func (s *Service) LoginStepWithMeta(ctx context.Context, email, password, ipAddr, userAgent string) (*User, string, string, error) {
	user, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		return nil, "", "", err
	}
	if user == nil {
		return nil, "", "", errors.New("invalid email or password")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, "", "", errors.New("invalid email or password")
	}

	if user.TOTPEnabled {
		if s.mfaChallenges == nil {
			s.mfaChallenges = NewMFAChallengeStore()
		}
		chalTok, err := s.mfaChallenges.Create(user.ID, strings.TrimSpace(ipAddr), userAgent)
		if err != nil {
			return nil, "", "", err
		}
		return user, "", chalTok, nil
	}

	token, err := s.completeLoginSession(ctx, user, ipAddr, userAgent)
	if err != nil {
		return nil, "", "", err
	}
	return user, token, "", nil
}

// VerifyMFALogin exchanges a pending MFA challenge token + 6-digit TOTP or recovery code for a session.
func (s *Service) VerifyMFALogin(ctx context.Context, mfaToken, code string) (*User, string, bool, error) {
	if s.mfaChallenges == nil {
		return nil, "", false, errors.New("two-factor session expired")
	}
	ch, ok := s.mfaChallenges.Peek(strings.TrimSpace(mfaToken))
	if !ok {
		return nil, "", false, errors.New("two-factor session expired or invalid")
	}
	user, err := s.repo.GetUserByID(ctx, ch.UserID)
	if err != nil || user == nil {
		s.mfaChallenges.Consume(mfaToken)
		return nil, "", false, errors.New("user not found")
	}
	store, ok := s.repo.(mfaStore)
	if !ok {
		return nil, "", false, errors.New("MFA store unavailable")
	}
	secretEnc, enabled, recoveryHashes, err := store.GetUserMFA(ctx, user.ID)
	if err != nil || !enabled || secretEnc == "" {
		return nil, "", false, errors.New("two-factor authentication is not enabled")
	}
	secret, err := crypto.Decrypt(secretEnc)
	if err != nil {
		return nil, "", false, errors.New("failed to decrypt MFA secret")
	}

	usedRecovery := false
	verified := VerifyTOTPCode(secret, code, time.Now())
	if !verified {
		matched, remaining := VerifyAndConsumeRecoveryCode(recoveryHashes, code)
		if matched {
			verified = true
			usedRecovery = true
			_ = store.SetUserMFA(ctx, user.ID, secretEnc, true, remaining)
		}
	}
	if !verified {
		if s.audit != nil {
			_ = s.audit.Record(ctx, "auth.mfa_failed", user.Email, user.ID, "security", ch.IPAddr, "failure")
		}
		return nil, "", false, errors.New("invalid verification or recovery code")
	}

	s.mfaChallenges.Consume(mfaToken)
	token, err := s.completeLoginSession(ctx, user, ch.IPAddr, ch.UserAgent)
	if err != nil {
		return nil, "", false, err
	}
	if usedRecovery && s.audit != nil {
		_ = s.audit.Record(ctx, "auth.mfa_recovery_used", user.Email, user.ID, "security", ch.IPAddr, "success")
	}
	return user, token, usedRecovery, nil
}

func (s *Service) completeLoginSession(ctx context.Context, user *User, ipAddr, userAgent string) (string, error) {
	cleanIP := strings.TrimSpace(ipAddr)
	isNewIP := false
	if store, ok := s.repo.(mfaStore); ok && cleanIP != "" {
		known, kErr := store.HasKnownSessionIP(ctx, user.ID, cleanIP)
		if kErr == nil && !known {
			isNewIP = true
		}
	}

	token, err := GenerateRandomToken(32)
	if err != nil {
		return "", err
	}
	sidHex, _ := GenerateRandomToken(12)
	now := time.Now()
	session := Session{
		ID:         "ses_" + sidHex,
		Token:      token,
		UserID:     user.ID,
		IPAddress:  cleanIP,
		UserAgent:  SanitizeUserAgent(userAgent),
		LastSeenAt: now,
		ExpiresAt:  now.Add(SessionTTL),
		CreatedAt:  now,
	}

	if err := s.repo.CreateSession(ctx, session); err != nil {
		return "", err
	}

	if s.audit != nil {
		_ = s.audit.Record(ctx, "user.login", user.Email, "auth.session", "security", cleanIP, "success")
	}
	if s.activity != nil {
		s.activity.Record(ctx, user.Email, "auth.login", "auth.session", user.ID, "", "", "success", "User logged in", cleanIP)
	}
	if isNewIP && s.notifier != nil {
		s.notifier.NotifyAsync(
			"security.alert",
			"New sign-in IP detected",
			fmt.Sprintf("Account %s signed in from a previously unseen IP address.", user.Email),
			map[string]string{
				"Account": user.Email,
				"IP":      cleanIP,
				"Device":  DescribeUserAgent(userAgent),
			},
		)
	}
	return token, nil
}

// SetupMFA generates and encrypts a pending TOTP secret for userID without enabling MFA yet.
func (s *Service) SetupMFA(ctx context.Context, userID string) (*MFASetupResponse, error) {
	store, ok := s.repo.(mfaStore)
	if !ok {
		return nil, errors.New("MFA store unavailable")
	}
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return nil, errors.New("user not found")
	}
	secret, err := GenerateTOTPSecret()
	if err != nil {
		return nil, err
	}
	enc, err := crypto.Encrypt(secret)
	if err != nil {
		return nil, fmt.Errorf("encrypt TOTP secret: %w", err)
	}
	if err := store.SetUserMFA(ctx, user.ID, enc, false, ""); err != nil {
		return nil, err
	}
	return &MFASetupResponse{
		Secret:  secret,
		URI:     BuildTOTPURI(totpIssuer, user.Email, secret),
		Account: user.Email,
		Issuer:  totpIssuer,
	}, nil
}

// VerifyAndEnableMFA confirms a valid 6-digit TOTP code against the pending secret and returns 8 one-time recovery codes.
func (s *Service) VerifyAndEnableMFA(ctx context.Context, userID, code, ipAddr string) ([]string, error) {
	store, ok := s.repo.(mfaStore)
	if !ok {
		return nil, errors.New("MFA store unavailable")
	}
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return nil, errors.New("user not found")
	}
	secretEnc, _, _, err := store.GetUserMFA(ctx, user.ID)
	if err != nil || secretEnc == "" {
		return nil, errors.New("no pending two-factor setup found; start setup first")
	}
	secret, err := crypto.Decrypt(secretEnc)
	if err != nil {
		return nil, errors.New("failed to decrypt pending TOTP secret")
	}
	if !VerifyTOTPCode(secret, code, time.Now()) {
		return nil, errors.New("invalid 6-digit verification code")
	}
	codes, hashesJSON, err := GenerateRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err := store.SetUserMFA(ctx, user.ID, secretEnc, true, hashesJSON); err != nil {
		return nil, err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "auth.mfa_enabled", user.Email, user.ID, "security", ipAddr, "success")
	}
	return codes, nil
}

// DisableMFA disables 2FA for userID after verifying current password and a valid TOTP/recovery code.
func (s *Service) DisableMFA(ctx context.Context, userID, password, code, ipAddr string) error {
	store, ok := s.repo.(mfaStore)
	if !ok {
		return errors.New("MFA store unavailable")
	}
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return errors.New("user not found")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return errors.New("current password is incorrect")
	}
	secretEnc, enabled, recoveryHashes, err := store.GetUserMFA(ctx, user.ID)
	if err != nil || !enabled {
		return errors.New("two-factor authentication is not enabled")
	}
	secret, err := crypto.Decrypt(secretEnc)
	if err != nil {
		return errors.New("failed to decrypt TOTP secret")
	}
	okCode := VerifyTOTPCode(secret, code, time.Now())
	if !okCode {
		okCode, _ = VerifyAndConsumeRecoveryCode(recoveryHashes, code)
	}
	if !okCode {
		return errors.New("invalid verification or recovery code")
	}
	if err := store.SetUserMFA(ctx, user.ID, "", false, ""); err != nil {
		return err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "auth.mfa_disabled", user.Email, user.ID, "security", ipAddr, "success")
	}
	return nil
}

// AdminDisableMFA clears TOTP 2FA for targetUserID without requiring their secret (admin recovery).
func (s *Service) AdminDisableMFA(ctx context.Context, actorEmail, targetUserID, ipAddr string) error {
	store, ok := s.repo.(mfaStore)
	if !ok {
		return errors.New("MFA store unavailable")
	}
	user, err := s.repo.GetUserByID(ctx, targetUserID)
	if err != nil || user == nil {
		return errors.New("user not found")
	}
	if err := store.SetUserMFA(ctx, user.ID, "", false, ""); err != nil {
		return err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "auth.mfa_admin_reset", actorEmail, user.Email, "security", ipAddr, "success")
	}
	return nil
}

// GetMFAStatus returns whether MFA is enabled for userID (never exposes secrets or recovery hashes).
func (s *Service) GetMFAStatus(ctx context.Context, userID string) (bool, error) {
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return false, errors.New("user not found")
	}
	return user.TOTPEnabled, nil
}

// Logout deletes an active session.
func (s *Service) Logout(ctx context.Context, token string) error {
	if s.repo == nil || token == "" {
		return nil
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "user.logout", "authenticated-user", "auth.session", "security", "", "success")
	}
	if s.activity != nil {
		s.activity.Record(ctx, "operator", "auth.logout", "auth.session", "", "", "", "success", "User logged out", "")
	}
	return s.repo.DeleteSession(ctx, token)
}

// StartSessionCleanup prunes expired sessions once at startup and then hourly.
// It is meant to run in its own goroutine and exits with ctx.
func (s *Service) StartSessionCleanup(ctx context.Context) {
	if s.repo == nil {
		return
	}
	prune := func() {
		if n, err := s.repo.PruneExpiredSessions(ctx); err != nil {
			log.Printf("[WARN] session prune failed: %v", err)
		} else if n > 0 {
			log.Printf("[auth] Pruned %d expired session(s)", n)
		}
	}
	prune()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			prune()
		}
	}
}

// ChangePassword verifies current password and updates it with the new
// password. Every other active session of the account is revoked afterwards:
// a password change without session revocation leaves stolen session tokens
// valid indefinitely, which—the promise the settings UI makes—is a lie.
// The current session (keepSessionToken, raw token) is intentionally kept so
// the operator is not logged out of the browser they are typing in.
func (s *Service) ChangePassword(ctx context.Context, userID, currentPassword, newPassword, keepSessionToken string) error {
	if len(newPassword) < 8 {
		return errors.New("new password must be at least 8 characters long")
	}
	if len(newPassword) > 128 {
		return errors.New("new password cannot exceed 128 characters")
	}
	if currentPassword == newPassword {
		return errors.New("new password cannot be the same as current password")
	}

	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if user == nil {
		return errors.New("user not found")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(currentPassword)); err != nil {
		log.Printf("[auth] WARNING: Failed password change attempt for user %s", user.Email)
		if s.audit != nil {
			_ = s.audit.Record(ctx, "auth.password_change_failed", user.Email, user.ID, "security", "", "failure")
		}
		return errors.New("current password is incorrect")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := s.repo.UpdatePassword(ctx, userID, string(hash)); err != nil {
		return err
	}

	// Revoke all remaining sessions except the one carrying out the change.
	// The repository keeps both the hashed and any legacy plaintext twin of
	// the current token, so the operator's own browser stays logged in.
	if keepSessionToken != "" {
		revoked, revokeErr := s.repo.DeleteOtherSessions(ctx, userID, keepSessionToken)
		if revokeErr != nil {
			// The password itself is already updated; a failed revocation must
			// be visible in the logs, but does not roll back the change.
			log.Printf("[auth] WARNING: could not revoke other sessions after password change for user %s: %v", user.Email, revokeErr)
		} else if revoked > 0 {
			log.Printf("[auth] Revoked %d other session(s) after password change for user %s", revoked, user.Email)
		}
	}

	log.Printf("[auth] Password updated for user %s (%s)", user.Email, user.ID)
	if s.audit != nil {
		_ = s.audit.Record(ctx, "auth.password_change", user.Email, user.ID, "security", "", "success")
	}
	return nil
}

// IssueStreamGrant creates a single-use 60s grant for streaming endpoints.
func (s *Service) IssueStreamGrant(userID string) (string, error) {
	if s.grantManager == nil {
		return "", errors.New("grant manager not initialized")
	}
	return s.grantManager.IssueGrant(userID)
}

// ValidateStreamGrant validates and consumes a stream grant, returning the user.
func (s *Service) ValidateStreamGrant(ctx context.Context, grant string) (*User, bool) {
	if s.grantManager == nil {
		return nil, false
	}
	userID, ok := s.grantManager.ValidateAndConsume(grant)
	if !ok || userID == "" {
		return nil, false
	}
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return nil, false
	}
	return user, true
}
