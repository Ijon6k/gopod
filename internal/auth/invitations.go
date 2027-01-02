package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/ijon6k/gopod/pkg/httputil"
)

const (
	DefaultInvitationHours = 72
	MinInvitationHours     = 1
	MaxInvitationHours     = 168
)

// Invitation represents a sanitized user invitation record (never includes token_hash).
type Invitation struct {
	ID            string          `json:"id"`
	Email         string          `json:"email"`
	Role          string          `json:"role"`
	Permissions   UserPermissions `json:"permissions"`
	ProjectScopes []ProjectScope  `json:"projectScopes"`
	InvitedBy     string          `json:"invitedBy"`
	Status        string          `json:"status"` // "pending" | "accepted" | "expired"
	ExpiresAt     time.Time       `json:"expiresAt"`
	AcceptedAt    *time.Time      `json:"acceptedAt,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
}

// CreateInvitationRequest defines input for creating an invite link.
type CreateInvitationRequest struct {
	Email          string           `json:"email"`
	Role           string           `json:"role"`
	Permissions    *UserPermissions `json:"permissions,omitempty"`
	ProjectScopes  []ProjectScope   `json:"projectScopes,omitempty"`
	ExpiresInHours int              `json:"expiresInHours,omitempty"`
}

// CreateInvitationResponse returns the created invitation plus the one-time raw invite token.
type CreateInvitationResponse struct {
	Invitation Invitation `json:"invitation"`
	Token      string     `json:"token"`
	InvitePath string     `json:"invitePath"`
}

// InvitationPreview is the public unauthenticated view of an invite token.
type InvitationPreview struct {
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expiresAt"`
	Status    string    `json:"status"`
	Valid     bool      `json:"valid"`
}

// AcceptInvitationRequest defines input from the invited user setting their own account details.
type AcceptInvitationRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func hashInviteToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func invitationStatus(expiresAt time.Time, acceptedAt *time.Time) string {
	if acceptedAt != nil {
		return "accepted"
	}
	if time.Now().After(expiresAt) {
		return "expired"
	}
	return "pending"
}

func clampInvitationHours(h int) int {
	if h <= 0 {
		return DefaultInvitationHours
	}
	if h < MinInvitationHours {
		return MinInvitationHours
	}
	if h > MaxInvitationHours {
		return MaxInvitationHours
	}
	return h
}

// CreateInvitation creates a single-use invite link with a SHA-256 hashed token.
func (a *AccessChecker) CreateInvitation(ctx context.Context, req CreateInvitationRequest, invitedBy string) (*CreateInvitationResponse, error) {
	if a == nil || a.db == nil {
		return nil, errors.New("access database unavailable")
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		return nil, errors.New("email address is required")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return nil, errors.New("please enter a valid email address")
	}
	var exists int
	_ = a.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE LOWER(email) = ?`, email).Scan(&exists)
	if exists > 0 {
		return nil, errors.New("a user with this email address already exists")
	}

	role := strings.ToLower(strings.TrimSpace(req.Role))
	if role == "" {
		role = "member"
	}
	if role != "admin" && role != "member" {
		return nil, errors.New("role must be 'admin' or 'member'")
	}

	var perms UserPermissions
	if role == "admin" {
		perms = AllPermissions()
		if req.Permissions != nil {
			perms.CanExecContainers = req.Permissions.CanExecContainers
		}
	} else if req.Permissions != nil {
		perms = req.Permissions.Normalize()
	} else {
		perms = DefaultMemberPermissions()
	}
	permsJSON, _ := json.Marshal(perms)

	scopes := req.ProjectScopes
	if role == "admin" || scopes == nil {
		scopes = []ProjectScope{}
	}
	scopesJSON, _ := json.Marshal(scopes)

	rawToken, err := GenerateRandomToken(32)
	if err != nil {
		return nil, fmt.Errorf("generate invite token: %w", err)
	}
	id := "inv_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(clampInvitationHours(req.ExpiresInHours)) * time.Hour)

	_, err = a.db.ExecContext(ctx, `
		INSERT INTO user_invitations (id, token_hash, email, role, permissions_json, project_scopes_json, invited_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, hashInviteToken(rawToken), email, role, string(permsJSON), string(scopesJSON),
		strings.TrimSpace(invitedBy), expiresAt, now,
	)
	if err != nil {
		return nil, fmt.Errorf("create invitation: %w", err)
	}

	inv := Invitation{
		ID:            id,
		Email:         email,
		Role:          role,
		Permissions:   perms,
		ProjectScopes: scopes,
		InvitedBy:     strings.TrimSpace(invitedBy),
		Status:        "pending",
		ExpiresAt:     expiresAt,
		CreatedAt:     now,
	}
	return &CreateInvitationResponse{
		Invitation: inv,
		Token:      rawToken,
		InvitePath: "/invite/" + rawToken,
	}, nil
}

// ListInvitations returns all invitations ordered newest first.
func (a *AccessChecker) ListInvitations(ctx context.Context) ([]Invitation, error) {
	if a == nil || a.db == nil {
		return nil, errors.New("access database unavailable")
	}
	rows, err := a.db.QueryContext(ctx, `
		SELECT id, email, role, permissions_json, project_scopes_json, invited_by, expires_at, accepted_at, created_at
		FROM user_invitations
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Invitation{}
	for rows.Next() {
		var inv Invitation
		var permsRaw, scopesRaw string
		var accepted sql.NullTime
		if err := rows.Scan(&inv.ID, &inv.Email, &inv.Role, &permsRaw, &scopesRaw, &inv.InvitedBy, &inv.ExpiresAt, &accepted, &inv.CreatedAt); err != nil {
			return nil, err
		}
		inv.Permissions = ParsePermissions(permsRaw)
		_ = json.Unmarshal([]byte(scopesRaw), &inv.ProjectScopes)
		if inv.ProjectScopes == nil {
			inv.ProjectScopes = []ProjectScope{}
		}
		if accepted.Valid {
			t := accepted.Time
			inv.AcceptedAt = &t
		}
		inv.Status = invitationStatus(inv.ExpiresAt, inv.AcceptedAt)
		out = append(out, inv)
	}
	return out, rows.Err()
}

// RevokeInvitation deletes an invitation by ID.
func (a *AccessChecker) RevokeInvitation(ctx context.Context, id string) (bool, error) {
	if a == nil || a.db == nil {
		return false, errors.New("access database unavailable")
	}
	res, err := a.db.ExecContext(ctx, `DELETE FROM user_invitations WHERE id = ?`, strings.TrimSpace(id))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// PreviewInvitation resolves an invite token into a minimal public preview.
func (a *AccessChecker) PreviewInvitation(ctx context.Context, rawToken string) (*InvitationPreview, error) {
	if a == nil || a.db == nil {
		return nil, errors.New("access database unavailable")
	}
	if strings.TrimSpace(rawToken) == "" {
		return nil, errors.New("invitation not found")
	}
	var email, role string
	var expiresAt time.Time
	var accepted sql.NullTime
	err := a.db.QueryRowContext(ctx, `
		SELECT email, role, expires_at, accepted_at
		FROM user_invitations
		WHERE token_hash = ?`,
		hashInviteToken(rawToken),
	).Scan(&email, &role, &expiresAt, &accepted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("invitation not found")
	}
	if err != nil {
		return nil, err
	}
	var accPtr *time.Time
	if accepted.Valid {
		t := accepted.Time
		accPtr = &t
	}
	status := invitationStatus(expiresAt, accPtr)
	return &InvitationPreview{
		Email:     email,
		Role:      role,
		ExpiresAt: expiresAt,
		Status:    status,
		Valid:     status == "pending",
	}, nil
}

// AcceptInvitation validates a pending invite token, creates the user with their
// chosen name and password, applies stored permissions & project scopes, and
// marks the invitation accepted atomically.
func (a *AccessChecker) AcceptInvitation(ctx context.Context, rawToken, name, password string) (*User, error) {
	if a == nil || a.db == nil {
		return nil, errors.New("access database unavailable")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("display name is required")
	}
	if len(password) < 8 || len(password) > 128 {
		return nil, errors.New("password must be between 8 and 128 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var invID, email, role, permsRaw, scopesRaw string
	var expiresAt time.Time
	var accepted sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT id, email, role, permissions_json, project_scopes_json, expires_at, accepted_at
		FROM user_invitations
		WHERE token_hash = ?`,
		hashInviteToken(rawToken),
	).Scan(&invID, &email, &role, &permsRaw, &scopesRaw, &expiresAt, &accepted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("invitation not found")
	}
	if err != nil {
		return nil, err
	}
	if accepted.Valid {
		return nil, errors.New("invitation has already been used")
	}
	if time.Now().After(expiresAt) {
		return nil, errors.New("invitation has expired")
	}

	var exists int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE LOWER(email) = ?`, strings.ToLower(email)).Scan(&exists)
	if exists > 0 {
		return nil, errors.New("an account with this email already exists")
	}

	userID := "usr_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	now := time.Now().UTC()
	perms := ParsePermissions(permsRaw)
	if role == "admin" {
		execAllowed := perms.CanExecContainers
		perms = AllPermissions()
		perms.CanExecContainers = execAllowed
	}
	normPermsJSON, _ := json.Marshal(perms)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO users (id, name, email, password_hash, role, permissions_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		userID, cleanName, email, string(hash), role, string(normPermsJSON), now,
	); err != nil {
		return nil, fmt.Errorf("create user from invitation: %w", err)
	}

	if role != "admin" {
		var scopes []ProjectScope
		_ = json.Unmarshal([]byte(scopesRaw), &scopes)
		for _, sc := range scopes {
			if strings.TrimSpace(sc.ProjectID) == "" {
				continue
			}
			svcJSON, _ := json.Marshal(sc.ServiceIDs)
			if len(sc.ServiceIDs) == 0 {
				svcJSON = []byte("[]")
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO project_members (project_id, user_id, role, service_ids_json)
				VALUES (?, ?, 'member', ?)
				ON CONFLICT(project_id, user_id) DO UPDATE SET service_ids_json = excluded.service_ids_json`,
				strings.TrimSpace(sc.ProjectID), userID, string(svcJSON),
			); err != nil {
				return nil, fmt.Errorf("assign project scope: %w", err)
			}
		}
	}

	res, err := tx.ExecContext(ctx, `UPDATE user_invitations SET accepted_at = ? WHERE id = ? AND accepted_at IS NULL`, now, invID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, errors.New("invitation has already been used")
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &User{
		ID:           userID,
		Name:         cleanName,
		Email:        email,
		Role:         role,
		Permissions:  perms,
		PasswordHash: string(hash),
		CreatedAt:    now,
	}, nil
}

// RegisterInvitationRoutes registers admin and public invitation endpoints.
func RegisterInvitationRoutes(mux *http.ServeMux, mw *Middleware, ac *AccessChecker, authSvc *Service, limiter *LoginRateLimiter) {
	mux.HandleFunc("GET /api/auth/invitations", mw.RequireAdmin(func(w http.ResponseWriter, r *http.Request) {
		items, err := ac.ListInvitations(r.Context())
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "Failed to load invitations")
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"invitations": items})
	}))

	mux.HandleFunc("POST /api/auth/invitations", mw.RequireAdmin(func(w http.ResponseWriter, r *http.Request) {
		var req CreateInvitationRequest
		if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
			httputil.WriteDecodeError(w, err)
			return
		}
		actorEmail := "admin"
		if actor, ok := UserFromContext(r.Context()); ok && actor != nil && actor.Email != "" {
			actorEmail = actor.Email
		}
		resp, err := ac.CreateInvitation(r.Context(), req, actorEmail)
		if err != nil {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if authSvc != nil && authSvc.audit != nil {
			_ = authSvc.audit.Record(r.Context(), "invitation.create", actorEmail, resp.Invitation.Email, "security", ClientIP(r), "success")
		}
		httputil.WriteJSON(w, http.StatusCreated, resp)
	}))

	mux.HandleFunc("DELETE /api/auth/invitations/{id}", mw.RequireAdmin(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		deleted, err := ac.RevokeInvitation(r.Context(), id)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "Failed to revoke invitation")
			return
		}
		if !deleted {
			httputil.WriteError(w, http.StatusNotFound, "Invitation not found")
			return
		}
		actorEmail := "admin"
		if actor, ok := UserFromContext(r.Context()); ok && actor != nil && actor.Email != "" {
			actorEmail = actor.Email
		}
		if authSvc != nil && authSvc.audit != nil {
			_ = authSvc.audit.Record(r.Context(), "invitation.revoke", actorEmail, id, "security", ClientIP(r), "success")
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
	}))

	// Public unauthenticated preview & accept endpoints (rate-limited).
	mux.HandleFunc("GET /api/auth/invitations/{token}", func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.IsAllowed(r) {
			httputil.WriteError(w, http.StatusTooManyRequests, "Too many requests. Please wait a minute before retrying.")
			return
		}
		preview, err := ac.PreviewInvitation(r.Context(), r.PathValue("token"))
		if err != nil {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, preview)
	})

	mux.HandleFunc("POST /api/auth/invitations/{token}/accept", func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.IsAllowed(r) {
			httputil.WriteError(w, http.StatusTooManyRequests, "Too many attempts. Please wait a minute before retrying.")
			return
		}
		var req AcceptInvitationRequest
		if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
			httputil.WriteDecodeError(w, err)
			return
		}
		user, err := ac.AcceptInvitation(r.Context(), r.PathValue("token"), req.Name, req.Password)
		if err != nil {
			if limiter != nil {
				limiter.RecordFailureWithAccount(r, "invite")
			}
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if authSvc != nil {
			tok, sErr := authSvc.completeLoginSession(r.Context(), user, ClientIP(r), r.UserAgent())
			if sErr == nil && tok != "" {
				setSessionCookie(w, r, tok, SessionCookieMaxAge)
			}
			if authSvc.audit != nil {
				_ = authSvc.audit.Record(r.Context(), "invitation.accept", user.Email, user.ID, "security", ClientIP(r), "success")
			}
		}
		httputil.WriteJSON(w, http.StatusCreated, AuthResponse{User: user})
	})
}
