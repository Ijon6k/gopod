package githubapp

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

const maxWebhookBodyBytes = 5 << 20

// Handler exposes HTTP endpoints for GitHub App management, manifest callbacks,
// repository/branch discovery, and GitHub App webhook deliveries.
type Handler struct {
	service    *Service
	middleware *auth.Middleware
}

// NewHandler constructs a GitHub App HTTP handler.
func NewHandler(service *Service, mw *auth.Middleware) *Handler {
	return &Handler{service: service, middleware: mw}
}

// RegisterRoutes registers GitHub App routes onto the mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/github-apps", h.middleware.RequirePermission(auth.PermissionCreateServices, h.handleList))
	mux.HandleFunc("POST /api/github-apps/manifest", h.middleware.RequireAdmin(h.handleCreateManifest))
	mux.HandleFunc("GET /api/github-app/callback", h.middleware.RequireAdmin(h.handleManifestCallback))
	mux.HandleFunc("GET /api/github-app/install-callback", h.middleware.RequireAdmin(h.handleInstallCallback))
	mux.HandleFunc("POST /api/github-apps/{id}/sync", h.middleware.RequireAdmin(h.handleSync))
	mux.HandleFunc("DELETE /api/github-apps/{id}", h.middleware.RequireAdmin(h.handleDelete))
	mux.HandleFunc("GET /api/github-apps/{id}/repositories", h.middleware.RequirePermission(auth.PermissionCreateServices, h.handleListRepos))
	mux.HandleFunc("GET /api/github-apps/{id}/branches", h.middleware.RequirePermission(auth.PermissionCreateServices, h.handleListBranches))

	// Public GitHub App webhook receiver (authenticated via X-Hub-Signature-256 HMAC).
	mux.HandleFunc("POST /api/webhooks/github-app", h.handleWebhook)
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	apps, err := h.service.List(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, apps)
}

func (h *Handler) handleCreateManifest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Origin       string `json:"origin"`
		Name         string `json:"name"`
		Organization string `json:"organization"`
	}
	if err := httputil.DecodeJSONBody(w, r, &body, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	setup, err := h.service.CreateManifest(body.Origin, body.Name, body.Organization)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, setup)
}

func (h *Handler) handleManifestCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	app, err := h.service.CompleteManifestCallback(r.Context(), code, state)
	if err != nil {
		http.Redirect(w, r, "/credentials?tab=github&error="+strings.ReplaceAll(err.Error(), " ", "+"), http.StatusFound)
		return
	}
	// If GitHub returned an install URL, send user straight to install or back to credentials tab.
	target := "/credentials?tab=github&created=" + app.ID
	if app.InstallURL != "" && app.InstallationID == 0 {
		target = app.InstallURL
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (h *Handler) handleInstallCallback(w http.ResponseWriter, r *http.Request) {
	instStr := strings.TrimSpace(r.URL.Query().Get("installation_id"))
	setupAction := strings.TrimSpace(r.URL.Query().Get("setup_action"))
	instID, _ := strconv.ParseInt(instStr, 10, 64)
	if instID <= 0 {
		if setupAction == "request" {
			http.Redirect(w, r, "/credentials?tab=github&pending=1", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/credentials?tab=github&error=missing_installation_id", http.StatusFound)
		return
	}
	if err := h.service.AttachInstallationByID(r.Context(), instID); err != nil {
		http.Redirect(w, r, "/credentials?tab=github&error=install_sync_failed", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/credentials?tab=github&connected=1", http.StatusFound)
}

func (h *Handler) handleSync(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		InstallationID int64 `json:"installationId"`
	}
	_ = httputil.DecodeJSONBody(w, r, &body, 0)
	app, err := h.service.SyncInstallations(r.Context(), id, body.InstallationID)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if app == nil {
		httputil.WriteError(w, http.StatusNotFound, "GitHub App not found")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, app)
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.Delete(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) handleListRepos(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	repos, err := h.service.ListRepositories(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, repos)
}

func (h *Handler) handleListBranches(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	owner := r.URL.Query().Get("owner")
	repo := r.URL.Query().Get("repo")
	branches, err := h.service.ListBranches(r.Context(), id, owner, repo)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, branches)
}

func (h *Handler) handleWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httputil.WriteError(w, http.StatusRequestEntityTooLarge, "Webhook payload too large")
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, "Failed to read webhook body")
		return
	}

	targetAppID, _ := strconv.ParseInt(strings.TrimSpace(r.Header.Get("X-GitHub-Hook-Installation-Target-ID")), 10, 64)
	event := r.Header.Get("X-GitHub-Event")
	delivery := r.Header.Get("X-GitHub-Delivery")
	sig256 := r.Header.Get("X-Hub-Signature-256")

	res, status, err := h.service.HandleWebhook(r.Context(), event, delivery, sig256, targetAppID, body)
	if err != nil {
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, status, res)
}
