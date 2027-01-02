package dns

import (
	"net/http"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler exposes HTTP endpoints for managing DNS providers.
type Handler struct {
	service    *Service
	middleware *auth.Middleware
}

// NewHandler creates a new DNS provider HTTP handler.
func NewHandler(svc *Service, mw *auth.Middleware) *Handler {
	return &Handler{service: svc, middleware: mw}
}

// RegisterRoutes mounts DNS provider endpoints onto mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/credentials/dns-providers", h.middleware.RequireAdmin(h.handleList))
	mux.HandleFunc("POST /api/credentials/dns-providers", h.middleware.RequireAdmin(h.handleCreate))
	mux.HandleFunc("PUT /api/credentials/dns-providers/{id}", h.middleware.RequireAdmin(h.handleUpdate))
	mux.HandleFunc("DELETE /api/credentials/dns-providers/{id}", h.middleware.RequireAdmin(h.handleDelete))
	mux.HandleFunc("POST /api/credentials/dns-providers/{id}/test", h.middleware.RequireAdmin(h.handleTest))
	mux.HandleFunc("GET /api/credentials/dns-providers/{id}/zones", h.middleware.RequireAdmin(h.handleZones))

	// Non-secret summary list for domain form selectors (requires canManageDomains).
	mux.HandleFunc("GET /api/domains/dns-providers", h.middleware.RequireAuth(h.handleListSummaries))
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.List(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) handleListSummaries(w http.ResponseWriter, r *http.Request) {
	if h.middleware != nil && !h.middleware.HasPermission(r, auth.PermissionManageDomains) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canManageDomains' required")
		return
	}
	list, err := h.service.ListSummaries(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request) {
	var in ProviderInput
	if err := httputil.DecodeJSONBody(w, r, &in, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	created, err := h.service.Create(r.Context(), in)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in ProviderInput
	if err := httputil.DecodeJSONBody(w, r, &in, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	updated, err := h.service.Update(r.Context(), id, in)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.Delete(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "DNS provider deleted"})
}

func (h *Handler) handleTest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.TestConnection(r.Context(), id); err != nil {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) handleZones(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	zones, err := h.service.ListZones(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, zones)
}
