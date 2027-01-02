package projects

import (
	"net/http"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler handles project workspace HTTP endpoints.
type Handler struct {
	service    *Service
	middleware *auth.Middleware
}

// NewHandler creates a new projects domain handler.
func NewHandler(service *Service, mw *auth.Middleware) *Handler {
	return &Handler{service: service, middleware: mw}
}

// RegisterRoutes registers project endpoints on the mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects", h.middleware.RequireAuth(h.handleList))
	mux.HandleFunc("POST /api/projects", h.middleware.RequireAuth(h.handleCreate))
	mux.HandleFunc("GET /api/projects/{id}", h.middleware.RequireAuth(h.handleGet))
	mux.HandleFunc("DELETE /api/projects/{id}", h.middleware.RequireAuth(h.handleDelete))
	mux.HandleFunc("GET /api/projects/{id}/env", h.middleware.RequireAuth(h.handleGetEnv))
	mux.HandleFunc("PUT /api/projects/{id}/env", h.middleware.RequireAuth(h.handleUpdateEnv))
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListProjects(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if restricted, allowed := h.middleware.AllowedProjectSet(r); restricted {
		filtered := make([]Project, 0, len(list))
		for i := range list {
			if allowed[list[i].ID] {
				FilterProjectForAllowedServices(&list[i], func(serviceID string) bool {
					return h.middleware.CanAccessService(r, list[i].ID, serviceID)
				})
				filtered = append(filtered, list[i])
			}
		}
		list = filtered
	}
	httputil.WriteJSON(w, http.StatusOK, list)
}

func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request) {
	if h.middleware != nil && !h.middleware.HasPermission(r, auth.PermissionCreateProjects) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canCreateProjects' required")
		return
	}
	var input CreateProjectInput
	if err := httputil.DecodeJSONBody(w, r, &input, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}

	project, err := h.service.CreateProject(r.Context(), input)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if h.middleware != nil {
		h.middleware.GrantProjectOwner(r, project.ID)
	}

	httputil.WriteJSON(w, http.StatusCreated, project)
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.middleware != nil && !h.middleware.CanAccessProject(r, id) {
		httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
		return
	}
	p, err := h.service.GetProject(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if p == nil {
		httputil.WriteError(w, http.StatusNotFound, "Project not found")
		return
	}
	if h.middleware != nil && !h.middleware.IsAdmin(r) {
		FilterProjectForAllowedServices(p, func(serviceID string) bool {
			return h.middleware.CanAccessService(r, p.ID, serviceID)
		})
	}
	httputil.WriteJSON(w, http.StatusOK, p)
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.middleware != nil {
		if !h.middleware.HasPermission(r, auth.PermissionDeleteProjects) {
			httputil.WriteError(w, http.StatusForbidden, "Permission 'canDeleteProjects' required")
			return
		}
		if !h.middleware.CanAccessProject(r, id) {
			httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
			return
		}
	}
	if err := h.service.DeleteProject(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Project deleted"})
}

func (h *Handler) handleGetEnv(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.middleware != nil {
		if !h.middleware.HasPermission(r, auth.PermissionViewMonitoring) {
			httputil.WriteError(w, http.StatusForbidden, "Permission 'canViewMonitoring' required")
			return
		}
		if !h.middleware.CanAccessProject(r, id) {
			httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
			return
		}
	}
	vars, raw, err := h.service.GetProjectEnv(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactProjectEnvMasks(vars, raw))
}

func (h *Handler) handleUpdateEnv(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.middleware != nil {
		if !h.middleware.HasPermission(r, auth.PermissionDeployServices) {
			httputil.WriteError(w, http.StatusForbidden, "Permission 'canDeployServices' required")
			return
		}
		if !h.middleware.CanAccessProject(r, id) {
			httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
			return
		}
	}
	var payload ProjectEnv
	if err := httputil.DecodeJSONBody(w, r, &payload, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	vars, raw, err := h.service.UpdateProjectEnv(r.Context(), id, payload.EnvVars, payload.EnvRaw)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactProjectEnvMasks(vars, raw))
}
