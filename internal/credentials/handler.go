package credentials

import (
	"net/http"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler handles secrets, SSH deploy keys, and registry credentials.
type Handler struct {
	service    *Service
	middleware *auth.Middleware
}

// NewHandler creates a new credentials domain handler.
func NewHandler(service *Service, mw *auth.Middleware) *Handler {
	return &Handler{
		service:    service,
		middleware: mw,
	}
}

// RegisterRoutes registers credentials routes on the mux (admin-only).
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/credentials/ssh-keys", h.middleware.RequireAdmin(h.handleListSSHKeys))
	mux.HandleFunc("POST /api/credentials/ssh-keys", h.middleware.RequireAdmin(h.handleCreateSSHKey))
	mux.HandleFunc("POST /api/credentials/ssh-keys/generate", h.middleware.RequireAdmin(h.handleGenerateSSHKey))
	mux.HandleFunc("DELETE /api/credentials/ssh-keys/{id}", h.middleware.RequireAdmin(h.handleDeleteSSHKey))

	mux.HandleFunc("GET /api/credentials/git-tokens", h.middleware.RequireAdmin(h.handleListGitTokens))
	mux.HandleFunc("POST /api/credentials/git-tokens", h.middleware.RequireAdmin(h.handleCreateGitToken))
	mux.HandleFunc("DELETE /api/credentials/git-tokens/{id}", h.middleware.RequireAdmin(h.handleDeleteGitToken))
	mux.HandleFunc("POST /api/credentials/git-tokens/{id}/test", h.middleware.RequireAdmin(h.handleTestGitToken))
	mux.HandleFunc("GET /api/credentials/git-tokens/{id}/repos", h.middleware.RequireAuth(h.handleListGitRepos))
	mux.HandleFunc("GET /api/credentials/git-tokens/{id}/branches", h.middleware.RequireAuth(h.handleListGitBranches))
	mux.HandleFunc("GET /api/git-providers", h.middleware.RequireAuth(h.handleListGitProviderSummaries))

	mux.HandleFunc("GET /api/credentials/registries", h.middleware.RequireAdmin(h.handleListRegistries))
	mux.HandleFunc("POST /api/credentials/registries", h.middleware.RequireAdmin(h.handleCreateRegistry))
	mux.HandleFunc("DELETE /api/credentials/registries/{id}", h.middleware.RequireAdmin(h.handleDeleteRegistry))

	mux.HandleFunc("GET /api/credentials/secrets", h.middleware.RequireAdmin(h.handleListSecrets))
	mux.HandleFunc("POST /api/credentials/secrets", h.middleware.RequireAdmin(h.handleCreateSecret))
	mux.HandleFunc("DELETE /api/credentials/secrets/{id}", h.middleware.RequireAdmin(h.handleDeleteSecret))
}

// ── SSH Keys ──

func (h *Handler) handleListSSHKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.service.ListSSHKeys(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, keys)
}

func (h *Handler) handleCreateSSHKey(w http.ResponseWriter, r *http.Request) {
	var k SSHKey
	if err := httputil.DecodeJSONBody(w, r, &k, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	created, err := h.service.CreateSSHKey(r.Context(), k)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleGenerateSSHKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	_ = httputil.DecodeJSONBody(w, r, &req, 0)
	key, err := h.service.GenerateSSHKeyPair(r.Context(), req.Name)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, key)
}

func (h *Handler) handleDeleteSSHKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteSSHKey(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "SSH key deleted"})
}

// ── Git tokens ──

func (h *Handler) handleListGitTokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := h.service.ListGitTokens(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, tokens)
}

func (h *Handler) handleCreateGitToken(w http.ResponseWriter, r *http.Request) {
	var t GitToken
	if err := httputil.DecodeJSONBody(w, r, &t, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	created, err := h.service.CreateGitToken(r.Context(), t)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleDeleteGitToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteGitToken(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Git token deleted"})
}

// ── Registries ──

func (h *Handler) handleListRegistries(w http.ResponseWriter, r *http.Request) {
	registries, err := h.service.ListRegistries(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, registries)
}

func (h *Handler) handleCreateRegistry(w http.ResponseWriter, r *http.Request) {
	var reg ContainerRegistry
	if err := httputil.DecodeJSONBody(w, r, &reg, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	created, err := h.service.CreateRegistry(r.Context(), reg)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleDeleteRegistry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteRegistry(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Registry credentials deleted"})
}

// ── Secrets ──

func (h *Handler) handleListSecrets(w http.ResponseWriter, r *http.Request) {
	secrets, err := h.service.ListSecrets(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, secrets)
}

func (h *Handler) handleCreateSecret(w http.ResponseWriter, r *http.Request) {
	var sec Secret
	if err := httputil.DecodeJSONBody(w, r, &sec, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	created, err := h.service.CreateSecret(r.Context(), sec)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleDeleteSecret(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteSecret(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Secret deleted"})
}

func (h *Handler) canBrowseGitProviders(r *http.Request) bool {
	if h.middleware == nil || h.middleware.IsAdmin(r) {
		return true
	}
	return h.middleware.HasPermission(r, auth.PermissionCreateServices) || h.middleware.HasPermission(r, auth.PermissionDeployServices)
}

func (h *Handler) handleListGitProviderSummaries(w http.ResponseWriter, r *http.Request) {
	if !h.canBrowseGitProviders(r) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canCreateServices' or 'canDeployServices' required")
		return
	}
	tokens, err := h.service.ListGitTokens(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range tokens {
		tokens[i].Token = ""
	}
	httputil.WriteJSON(w, http.StatusOK, tokens)
}

func (h *Handler) handleTestGitToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	user, err := h.service.TestGitToken(r.Context(), id)
	if err != nil {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "username": user})
}

func (h *Handler) handleListGitRepos(w http.ResponseWriter, r *http.Request) {
	if !h.canBrowseGitProviders(r) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canCreateServices' or 'canDeployServices' required")
		return
	}
	id := r.PathValue("id")
	query := r.URL.Query().Get("query")
	repos, err := h.service.ListGitRepos(r.Context(), id, query)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, repos)
}

func (h *Handler) handleListGitBranches(w http.ResponseWriter, r *http.Request) {
	if !h.canBrowseGitProviders(r) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canCreateServices' or 'canDeployServices' required")
		return
	}
	id := r.PathValue("id")
	repo := r.URL.Query().Get("repo")
	branches, err := h.service.ListGitBranches(r.Context(), id, repo)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, branches)
}
