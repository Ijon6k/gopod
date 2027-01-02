package schedules

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler exposes HTTP endpoints for per-service scheduled cron jobs.
type Handler struct {
	service    *Service
	middleware *auth.Middleware
}

func NewHandler(service *Service, mw *auth.Middleware) *Handler {
	return &Handler{service: service, middleware: mw}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/services/{id}/schedules", h.middleware.RequirePermission(auth.PermissionViewMonitoring, h.handleList))
	mux.HandleFunc("POST /api/services/{id}/schedules", h.middleware.RequirePermission(auth.PermissionExecContainers, h.handleCreate))
	mux.HandleFunc("PUT /api/services/{id}/schedules/{scheduleId}", h.middleware.RequirePermission(auth.PermissionExecContainers, h.handleUpdate))
	mux.HandleFunc("DELETE /api/services/{id}/schedules/{scheduleId}", h.middleware.RequirePermission(auth.PermissionExecContainers, h.handleDelete))
	mux.HandleFunc("POST /api/services/{id}/schedules/{scheduleId}/run", h.middleware.RequirePermission(auth.PermissionExecContainers, h.handleRun))
}

func (h *Handler) ensureServiceAccess(w http.ResponseWriter, r *http.Request, serviceID string) bool {
	projectID, err := h.service.ResolveProjectID(r.Context(), serviceID)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "Service not found")
		return false
	}
	if h.middleware != nil && !h.middleware.CanAccessProject(r, projectID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
		return false
	}
	return true
}

func callerActor(r *http.Request) string {
	if u, ok := auth.UserFromContext(r.Context()); ok && u != nil && u.Email != "" {
		return u.Email
	}
	return "system"
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	serviceID := r.PathValue("id")
	if !h.ensureServiceAccess(w, r, serviceID) {
		return
	}
	items, err := h.service.List(r.Context(), serviceID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to list schedules")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"schedules": items})
}

func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request) {
	serviceID := r.PathValue("id")
	if !h.ensureServiceAccess(w, r, serviceID) {
		return
	}
	var req CreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	created, err := h.service.Create(r.Context(), serviceID, req, callerActor(r), auth.ClientIP(r))
	if err != nil {
		if errors.Is(err, ErrBadInput) {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "Service not found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	serviceID := r.PathValue("id")
	scheduleID := r.PathValue("scheduleId")
	if !h.ensureServiceAccess(w, r, serviceID) {
		return
	}
	var req UpdateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	updated, err := h.service.Update(r.Context(), serviceID, scheduleID, req, callerActor(r), auth.ClientIP(r))
	if err != nil {
		if errors.Is(err, ErrBadInput) {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "Schedule not found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	serviceID := r.PathValue("id")
	scheduleID := r.PathValue("scheduleId")
	if !h.ensureServiceAccess(w, r, serviceID) {
		return
	}
	if err := h.service.Delete(r.Context(), serviceID, scheduleID, callerActor(r), auth.ClientIP(r)); err != nil {
		if errors.Is(err, ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "Schedule not found")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": scheduleID})
}

func (h *Handler) handleRun(w http.ResponseWriter, r *http.Request) {
	serviceID := r.PathValue("id")
	scheduleID := r.PathValue("scheduleId")
	if !h.ensureServiceAccess(w, r, serviceID) {
		return
	}
	res, err := h.service.RunNow(r.Context(), serviceID, scheduleID, callerActor(r), auth.ClientIP(r))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "Schedule not found")
			return
		}
		if errors.Is(err, ErrBadInput) {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}
