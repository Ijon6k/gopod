package auth

import (
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/ijon6k/gopod/pkg/httputil"
)

// StatusResponse describes the cluster initialization and auth state.
type StatusResponse struct {
	Initialized   bool  `json:"initialized"`
	Authenticated bool  `json:"authenticated"`
	User          *User `json:"user,omitempty"`
}

// Handler handles authentication HTTP endpoints.
type Handler struct {
	service *Service
	limiter *LoginRateLimiter
}

// NewHandler creates a new auth HTTP handler.
func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
		limiter: NewLoginRateLimiter(5, time.Minute),
	}
}

// RegisterRoutes registers auth endpoints on the mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/status", h.handleStatus)
	mux.HandleFunc("POST /api/auth/setup", h.handleSetup)
	mux.HandleFunc("POST /api/auth/login", h.handleLogin)
	mux.HandleFunc("POST /api/auth/login/mfa", h.handleLoginMFA)
	mux.HandleFunc("POST /api/auth/logout", h.handleLogout)
	mux.HandleFunc("POST /api/auth/mfa/setup", h.handleMFASetup)
	mux.HandleFunc("POST /api/auth/mfa/verify", h.handleMFAVerify)
	mux.HandleFunc("POST /api/auth/mfa/disable", h.handleMFADisable)
	mux.HandleFunc("GET /api/auth/me", h.handleMe)
	mux.HandleFunc("GET /api/auth/whoami", h.handleWhoAmI)
	mux.HandleFunc("GET /api/auth/tool-counts", h.handleToolCounts)
	mux.HandleFunc("GET /api/auth/tokens", h.handleListAPITokens)
	mux.HandleFunc("POST /api/auth/tokens", h.handleCreateAPIToken)
	mux.HandleFunc("PATCH /api/auth/tokens/{id}", h.handleUpdateAPIToken)
	mux.HandleFunc("DELETE /api/auth/tokens/{id}", h.handleDeleteAPIToken)
	mux.HandleFunc("POST /api/auth/password", h.handlePasswordChange)
	mux.HandleFunc("POST /api/auth/stream-grant", h.handleStreamGrant)
	mux.HandleFunc("GET /api/auth/sessions", h.handleListMySessions)
	mux.HandleFunc("POST /api/auth/sessions/revoke-others", h.handleRevokeOtherSessions)
	mux.HandleFunc("DELETE /api/auth/sessions/{id}", h.handleRevokeMySession)
}

func (h *Handler) handleStatus(w http.ResponseWriter, r *http.Request) {
	count, err := h.service.CountUsers(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to inspect cluster: "+err.Error())
		return
	}

	initialized := count > 0
	session, user, _ := h.service.GetSessionUser(r)
	authenticated := session != nil && user != nil

	httputil.WriteJSON(w, http.StatusOK, StatusResponse{
		Initialized:   initialized,
		Authenticated: authenticated,
		User:          user,
	})
}

func (h *Handler) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req SetupRequest
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	name := strings.TrimSpace(req.Name)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	password := req.Password

	if name == "" || len(name) < 2 {
		httputil.WriteError(w, http.StatusBadRequest, "Administrator name must be at least 2 characters long")
		return
	}
	if len(name) > 64 {
		httputil.WriteError(w, http.StatusBadRequest, "Administrator name cannot exceed 64 characters")
		return
	}

	if email == "" {
		httputil.WriteError(w, http.StatusBadRequest, "Administrator email address is required")
		return
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		httputil.WriteError(w, http.StatusBadRequest, "Please provide a valid administrator email address")
		return
	}

	if len(password) < 8 {
		httputil.WriteError(w, http.StatusBadRequest, "Password must be at least 8 characters long")
		return
	}
	if len(password) > 128 {
		httputil.WriteError(w, http.StatusBadRequest, "Password cannot exceed 128 characters")
		return
	}

	user, token, err := h.service.SetupAdminWithMeta(r.Context(), name, email, password, ClientIP(r), r.UserAgent())
	if err != nil {
		httputil.WriteError(w, http.StatusForbidden, err.Error())
		return
	}

	setSessionCookie(w, r, token, SessionCookieMaxAge)
	httputil.WriteJSON(w, http.StatusCreated, AuthResponse{User: user})
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	if h.limiter != nil && !h.limiter.IsAllowed(r) {
		httputil.WriteError(w, http.StatusTooManyRequests, "Too many failed login attempts. Please wait a minute before retrying.")
		return
	}

	var req LoginRequest
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	password := req.Password

	if email == "" {
		httputil.WriteError(w, http.StatusBadRequest, "Email address is required")
		return
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		httputil.WriteError(w, http.StatusBadRequest, "Please enter a valid email address")
		return
	}

	if password == "" {
		httputil.WriteError(w, http.StatusBadRequest, "Password is required")
		return
	}

	if h.limiter != nil && !h.limiter.IsAccountAllowed(email) {
		httputil.WriteError(w, http.StatusTooManyRequests, "Too many failed login attempts for this account. Please wait a minute before retrying.")
		return
	}

	user, token, mfaToken, err := h.service.LoginStepWithMeta(r.Context(), email, password, ClientIP(r), r.UserAgent())
	if err != nil {
		if h.limiter != nil {
			h.limiter.RecordFailureWithAccount(r, email)
		}
		httputil.WriteError(w, http.StatusUnauthorized, err.Error())
		return
	}

	if h.limiter != nil {
		h.limiter.ResetWithAccount(r, email)
	}

	if mfaToken != "" {
		httputil.WriteJSON(w, http.StatusOK, AuthResponse{
			MFARequired: true,
			MFAToken:    mfaToken,
		})
		return
	}

	setSessionCookie(w, r, token, SessionCookieMaxAge)
	httputil.WriteJSON(w, http.StatusOK, AuthResponse{User: user})
}

func (h *Handler) handleLoginMFA(w http.ResponseWriter, r *http.Request) {
	if h.limiter != nil && !h.limiter.IsAllowed(r) {
		httputil.WriteError(w, http.StatusTooManyRequests, "Too many failed attempts. Please wait a minute before retrying.")
		return
	}
	var req struct {
		MFAToken string `json:"mfaToken"`
		Code     string `json:"code"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	user, token, usedRecovery, err := h.service.VerifyMFALogin(r.Context(), req.MFAToken, req.Code)
	if err != nil {
		if h.limiter != nil {
			h.limiter.RecordFailureWithAccount(r, "mfa")
		}
		httputil.WriteError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if h.limiter != nil {
		h.limiter.ResetWithAccount(r, "mfa")
	}
	setSessionCookie(w, r, token, SessionCookieMaxAge)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"user":         user,
		"usedRecovery": usedRecovery,
	})
}

func (h *Handler) handleMFASetup(w http.ResponseWriter, r *http.Request) {
	session, user, err := h.service.GetSessionUser(r)
	if err != nil || session == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}
	resp, err := h.service.SetupMFA(r.Context(), user.ID)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleMFAVerify(w http.ResponseWriter, r *http.Request) {
	session, user, err := h.service.GetSessionUser(r)
	if err != nil || session == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	codes, err := h.service.VerifyAndEnableMFA(r.Context(), user.ID, req.Code, ClientIP(r))
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"enabled":       true,
		"recoveryCodes": codes,
	})
}

func (h *Handler) handleMFADisable(w http.ResponseWriter, r *http.Request) {
	session, user, err := h.service.GetSessionUser(r)
	if err != nil || session == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if err := h.service.DisableMFA(r.Context(), user.ID, req.Password, req.Code, ClientIP(r)); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"enabled": false})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := ExtractToken(r)
	if token != "" {
		_ = h.service.Logout(r.Context(), token)
	}

	setSessionCookie(w, r, "", -1)
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	session, user, err := h.service.GetSessionUser(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if session == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"user": user})
}

func (h *Handler) handlePasswordChange(w http.ResponseWriter, r *http.Request) {
	session, user, err := h.service.GetSessionUser(r)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if session == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Not authenticated")
		return
	}

	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	if err := h.service.ChangePassword(r.Context(), user.ID, req.CurrentPassword, req.NewPassword, session.Token); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Password changed successfully"})
}

func (h *Handler) handleStreamGrant(w http.ResponseWriter, r *http.Request) {
	_, user, err := h.service.GetSessionUser(r)
	if err != nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	grant, err := h.service.IssueStreamGrant(user.ID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to issue stream grant")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"grant": grant})
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	isTrusted := r != nil && IsTrustedProxy(r.RemoteAddr)
	isSecure := r != nil && (r.TLS != nil ||
		os.Getenv("COOKIE_SECURE") == "true" ||
		(isTrusted && (strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") ||
			strings.EqualFold(r.Header.Get("X-Forwarded-Scheme"), "https") ||
			strings.EqualFold(r.Header.Get("X-Forwarded-Ssl"), "on"))))
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is conditional so plain-HTTP LAN installs still log in; HttpOnly and SameSite are always set
		Name:     "gopod_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}
