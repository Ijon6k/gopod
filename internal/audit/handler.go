package audit

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
)

// Handler handles HTTP requests for audit logs.
type Handler struct {
	service    *Service
	middleware *auth.Middleware
}

// NewHandler creates a new audit HTTP handler.
func NewHandler(service *Service, mw *auth.Middleware) *Handler {
	return &Handler{service: service, middleware: mw}
}

// RegisterRoutes registers audit routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/audit-log", h.middleware.RequirePermission(auth.PermissionViewActivity, h.handleAuditLogs))
	mux.HandleFunc("GET /api/audit-log/{id}", h.middleware.RequirePermission(auth.PermissionViewActivity, h.handleAuditDetail))
}

type scopeInfo struct {
	restricted     bool
	openProjects   map[string]bool
	scopedProjects map[string]bool
	allowedService map[string]bool
	ownUserID      string
}

func (h *Handler) requestScope(r *http.Request) scopeInfo {
	info := scopeInfo{openProjects: map[string]bool{}, scopedProjects: map[string]bool{}, allowedService: map[string]bool{}}
	if user, ok := auth.UserFromContext(r.Context()); ok && user != nil {
		info.ownUserID = user.ID
	}
	restricted, allowed := h.middleware.AllowedProjectSet(r)
	info.restricted = restricted
	if !restricted {
		return info
	}
	for pid := range allowed {
		sRestricted, sAllowed := h.middleware.AllowedServiceSet(r, pid)
		if !sRestricted {
			info.openProjects[pid] = true
			continue
		}
		info.scopedProjects[pid] = true
		for sid := range sAllowed {
			info.allowedService[sid] = true
		}
	}
	return info
}

func (s scopeInfo) canView(log *AuditLog) bool {
	if log == nil {
		return false
	}
	if !s.restricted {
		return true
	}
	if s.ownUserID != "" && log.ActorUserID == s.ownUserID {
		return true
	}
	if log.ProjectID != "" && s.openProjects[log.ProjectID] {
		return true
	}
	if log.ProjectID != "" && s.scopedProjects[log.ProjectID] {
		if log.ServiceID == "" || s.allowedService[log.ServiceID] {
			return true
		}
	}
	return false
}

func (h *Handler) handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			if parsed > 100 {
				parsed = 100
			}
			limit = parsed
		}
	}
	filter := CursorFilter{
		Query:     strings.TrimSpace(q.Get("q")),
		Category:  strings.TrimSpace(q.Get("category")),
		Action:    strings.TrimSpace(q.Get("action")),
		Actor:     strings.TrimSpace(q.Get("actor")),
		Source:    strings.TrimSpace(q.Get("source")),
		Status:    strings.TrimSpace(q.Get("status")),
		ProjectID: strings.TrimSpace(q.Get("projectId")),
		ServiceID: strings.TrimSpace(q.Get("serviceId")),
		From:      strings.TrimSpace(q.Get("from")),
		To:        strings.TrimSpace(q.Get("to")),
		Limit:     limit,
		Cursor:    strings.TrimSpace(q.Get("cursor")),
	}
	if outcome := strings.TrimSpace(q.Get("outcome")); outcome != "" && filter.Status == "" {
		filter.Status = outcome
	}
	scope := h.requestScope(r)
	if scope.restricted {
		filter.Scoped = true
		filter.OwnUserID = scope.ownUserID
		for pid := range scope.openProjects {
			filter.OpenProjects = append(filter.OpenProjects, pid)
		}
		for pid := range scope.scopedProjects {
			filter.ScopedProjects = append(filter.ScopedProjects, pid)
		}
		for sid := range scope.allowedService {
			filter.AllowedServices = append(filter.AllowedServices, sid)
		}
		// Caller-provided project/service filter outside scope yields no rows.
		if filter.ProjectID != "" && !scope.openProjects[filter.ProjectID] && !scope.scopedProjects[filter.ProjectID] {
			writeJSON(w, http.StatusOK, map[string]any{"items": []AuditLog{}, "nextCursor": "", "hasMore": false})
			return
		}
	}
	logs, nextCursor, hasMore, err := h.service.ListCursor(r.Context(), filter)
	if err != nil {
		http.Error(w, "Failed to retrieve audit logs", http.StatusInternalServerError)
		return
	}
	if logs == nil {
		logs = []AuditLog{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      logs,
		"nextCursor": nextCursor,
		"hasMore":    hasMore,
	})
}

func (h *Handler) handleAuditDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		http.Error(w, "Missing audit event id", http.StatusBadRequest)
		return
	}
	log, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		http.Error(w, "Failed to retrieve audit event", http.StatusInternalServerError)
		return
	}
	if log == nil || !h.requestScope(r).canView(log) {
		http.Error(w, "Audit event not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, log)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
