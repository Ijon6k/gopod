package auth

import (
	"errors"
	"net/http"
	"strings"

	"github.com/ijon6k/gopod/pkg/httputil"
)

// WhoAmIResponse describes the authenticated caller for either session or API token auth.
type WhoAmIResponse struct {
	AuthType             string          `json:"authType"`
	User                 *User           `json:"user"`
	Token                *APIToken       `json:"token,omitempty"`
	EffectivePermissions UserPermissions `json:"effectivePermissions"`
	ProjectScope         string          `json:"projectScope,omitempty"`
}

func (h *Handler) requireSessionUser(w http.ResponseWriter, r *http.Request) (*User, *http.Request, bool) {
	if IsAPITokenString(ExtractBearerToken(r)) {
		httputil.WriteError(w, http.StatusForbidden, "API tokens cannot manage API tokens. Use a browser session.")
		return nil, r, false
	}
	session, user, err := h.service.GetSessionUser(r)
	if err != nil || session == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Authentication required. Please sign in.")
		return nil, r, false
	}
	return user, ApplyRequestMeta(r, user, nil), true
}

func (h *Handler) handleWhoAmI(w http.ResponseWriter, r *http.Request) {
	if bearer := ExtractBearerToken(r); IsAPITokenString(bearer) {
		tok, user, err := h.service.ValidateAPIToken(r.Context(), bearer)
		if err != nil || tok == nil || user == nil {
			httputil.WriteError(w, http.StatusUnauthorized, "Invalid or expired API token")
			return
		}
		h.service.RecordAPITokenUsage(r.Context(), tok.ID, ClientIP(r), r.UserAgent(), "")
		httputil.WriteJSON(w, http.StatusOK, WhoAmIResponse{
			AuthType:             "token",
			User:                 user,
			Token:                tok,
			EffectivePermissions: tok.Permissions,
			ProjectScope:         tok.ProjectScope,
		})
		return
	}

	session, user, err := h.service.GetSessionUser(r)
	if err != nil || session == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Authentication required. Please sign in.")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, WhoAmIResponse{
		AuthType:             "session",
		User:                 user,
		EffectivePermissions: user.EffectivePermissions(),
	})
}

func (h *Handler) handleListAPITokens(w http.ResponseWriter, r *http.Request) {
	user, r, ok := h.requireSessionUser(w, r)
	if !ok {
		return
	}
	tokens, err := h.service.ListAPITokens(r.Context(), user)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to list API tokens: "+err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (h *Handler) handleCreateAPIToken(w http.ResponseWriter, r *http.Request) {
	user, r, ok := h.requireSessionUser(w, r)
	if !ok {
		return
	}
	var req CreateAPITokenRequest
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	resp, err := h.service.CreateAPIToken(r.Context(), user, req, ClientIP(r))
	if err != nil {
		if errors.Is(err, ErrPermissionEscalation) {
			httputil.WriteError(w, http.StatusForbidden, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, resp)
}

func (h *Handler) handleUpdateAPIToken(w http.ResponseWriter, r *http.Request) {
	user, r, ok := h.requireSessionUser(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httputil.WriteError(w, http.StatusBadRequest, "Token ID is required")
		return
	}
	var req UpdateAPITokenRequest
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	tok, err := h.service.UpdateAPIToken(r.Context(), user, id, req, ClientIP(r))
	if err != nil {
		if errors.Is(err, ErrAPITokenNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, ErrPermissionEscalation) {
			httputil.WriteError(w, http.StatusForbidden, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"apiToken": tok})
}

func (h *Handler) handleDeleteAPIToken(w http.ResponseWriter, r *http.Request) {
	user, r, ok := h.requireSessionUser(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		httputil.WriteError(w, http.StatusBadRequest, "Token ID is required")
		return
	}
	hard := r.URL.Query().Get("hard") == "true" || r.URL.Query().Get("permanent") == "true"
	if err := h.service.RevokeAPIToken(r.Context(), user, id, hard, ClientIP(r)); err != nil {
		if errors.Is(err, ErrAPITokenNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to revoke API token: "+err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleToolCounts returns MCP tool counts for token presets.
func (h *Handler) handleToolCounts(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := h.requireSessionUser(w, r); !ok {
		return
	}
	httputil.WriteJSON(w, http.StatusOK, h.service.ToolCountsSummary())
}
