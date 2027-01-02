package templates

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler exposes template catalog and normalization endpoints.
type Handler struct {
	store      *Store
	middleware *auth.Middleware
	socketPath func() string
}

func NewHandler(store *Store, mw *auth.Middleware, socketPath func() string) *Handler {
	return &Handler{store: store, middleware: mw, socketPath: socketPath}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/templates", h.middleware.RequireAuth(h.handleList))
	mux.HandleFunc("GET /api/templates/{id}", h.middleware.RequireAuth(h.handleGet))
	mux.HandleFunc("POST /api/templates/preview", h.middleware.RequireAuth(h.handlePreview))
	mux.HandleFunc("POST /api/templates/import-url", h.middleware.RequirePermission(auth.PermissionCreateServices, h.handleImportURL))
	mux.HandleFunc("POST /api/templates", h.middleware.RequirePermission(auth.PermissionCreateServices, h.handleSave))
	mux.HandleFunc("PUT /api/templates/{id}", h.middleware.RequirePermission(auth.PermissionCreateServices, h.handleUpdate))
	mux.HandleFunc("DELETE /api/templates/{id}", h.middleware.RequirePermission(auth.PermissionCreateServices, h.handleDelete))
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := h.store.List(r.Context(), q.Get("category"), q.Get("source"), q.Get("q"))
	if err != nil {
		http.Error(w, "Failed to list templates", http.StatusInternalServerError)
		return
	}
	resp := map[string]any{"templates": items, "categories": append([]string{"All"}, Categories...)}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request) {
	t, err := h.store.Get(r.Context(), r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "Template not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load template", http.StatusInternalServerError)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, t)
}

type previewRequest struct {
	TemplateID string            `json:"templateId"`
	Compose    string            `json:"compose"`
	Env        map[string]string `json:"env"`
}

func (h *Handler) handlePreview(w http.ResponseWriter, r *http.Request) {
	var req previewRequest
	if err := decodeLimited(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	compose := req.Compose
	if req.TemplateID != "" {
		t, err := h.store.Get(r.Context(), req.TemplateID)
		if errors.Is(err, ErrNotFound) {
			http.Error(w, "Template not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "Failed to load template", http.StatusInternalServerError)
			return
		}
		compose = t.Compose
		if len(t.Env) > 0 {
			merged := map[string]string{}
			for _, ev := range t.Env {
				merged[ev.Key] = ev.Default
			}
			for k, v := range req.Env {
				merged[k] = v
			}
			req.Env = merged
		}
	}
	socket := ""
	if h.socketPath != nil {
		socket = h.socketPath()
	}
	result, err := Normalize(compose, req.Env, socket)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

type importURLRequest struct {
	URL    string `json:"url"`
	Origin string `json:"origin"`
}

func (h *Handler) rejectProjectScopedToken(w http.ResponseWriter, r *http.Request) bool {
	if tok, ok := auth.APITokenFromContext(r.Context()); ok && tok != nil && strings.TrimSpace(tok.ProjectScope) != "" {
		httputil.WriteError(w, http.StatusForbidden, "Project-scoped tokens cannot modify global templates")
		return true
	}
	return false
}

func (h *Handler) isAdminRequest(r *http.Request) bool {
	user, ok := auth.UserFromContext(r.Context())
	return ok && user != nil && user.IsAdmin()
}

func (h *Handler) handleImportURL(w http.ResponseWriter, r *http.Request) {
	if h.rejectProjectScopedToken(w, r) {
		return
	}
	var req importURLRequest
	if err := decodeLimited(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	items, sourceOrigin, err := FetchImportedURL(r.Context(), req.URL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	origin := strings.TrimSpace(req.Origin)
	if origin == "" {
		origin = sourceOrigin
	}
	if origin == "" {
		origin = "Imported"
	}
	for i := range items {
		items[i].ID = ""
		items[i].Source = "custom"
		items[i].Origin = origin
	}
	saved, err := h.store.SaveBatch(r.Context(), items)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"templates": saved, "count": len(saved)})
}

func (h *Handler) handleSave(w http.ResponseWriter, r *http.Request) {
	if h.rejectProjectScopedToken(w, r) {
		return
	}
	var t Template
	if err := decodeLimited(r, &t); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	t.ID = ""
	t.Source = "custom"
	saved, err := h.store.Save(r.Context(), t)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, saved)
}

func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if h.rejectProjectScopedToken(w, r) {
		return
	}
	id := r.PathValue("id")
	existing, err := h.store.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "Template not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load template", http.StatusInternalServerError)
		return
	}
	if existing.Source == "builtin" && !h.isAdminRequest(r) {
		http.Error(w, "Only administrators can modify or delete built-in templates", http.StatusForbidden)
		return
	}
	var t Template
	if err := decodeLimited(r, &t); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	t.ID = id
	t.Source = existing.Source
	saved, err := h.store.Save(r.Context(), t)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "Template not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, saved)
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	if h.rejectProjectScopedToken(w, r) {
		return
	}
	id := r.PathValue("id")
	existing, err := h.store.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "Template not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load template", http.StatusInternalServerError)
		return
	}
	if existing.Source == "builtin" && !h.isAdminRequest(r) {
		http.Error(w, "Only administrators can modify or delete built-in templates", http.StatusForbidden)
		return
	}
	err = h.store.Delete(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		http.Error(w, "Template not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func decodeLimited(r *http.Request, dst any) error {
	body := http.MaxBytesReader(nil, r.Body, 1024*1024)
	data, err := io.ReadAll(body)
	if err != nil {
		return errors.New("request body too large or unreadable")
	}
	if strings.TrimSpace(string(data)) == "" {
		return errors.New("empty request body")
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return errors.New("invalid JSON body")
	}
	return nil
}
