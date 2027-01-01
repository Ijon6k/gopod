package actions

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler exposes the unified action registry over HTTP for CLI and automation clients.
type Handler struct {
	registry   *Registry
	middleware *auth.Middleware
}

// NewHandler creates a new HTTP handler backed by registry.
func NewHandler(registry *Registry, mw *auth.Middleware) *Handler {
	return &Handler{
		registry:   registry,
		middleware: mw,
	}
}

// RegisterRoutes registers action discovery and execution endpoints.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/actions", h.middleware.RequireAuth(h.handleList))
	mux.HandleFunc("POST /api/actions/{name}", h.middleware.RequireAuth(h.handleExecute))
}

func callerFromRequest(r *http.Request) Caller {
	user, _ := auth.UserFromContext(r.Context())
	tok, _ := auth.APITokenFromContext(r.Context())
	source := "api"
	clientLabel := r.UserAgent()
	if explicit := strings.TrimSpace(r.Header.Get("X-Gopod-Client")); explicit != "" {
		clientLabel = explicit
	}
	if strings.HasPrefix(strings.ToLower(r.UserAgent()), "gopod-cli") || strings.TrimSpace(r.Header.Get("X-Gopod-Client")) != "" {
		source = "cli"
	}
	return Caller{
		User:   user,
		Token:  tok,
		IP:     auth.ClientIP(r),
		Client: clientLabel,
		Source: source,
	}
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	caller := callerFromRequest(r)
	allowed := h.registry.ListForCaller(caller)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"actions": allowed,
		"count":   len(allowed),
	})
}

func (h *Handler) handleExecute(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	var raw json.RawMessage
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&raw); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "Invalid JSON arguments: "+err.Error())
			return
		}
	}
	caller := callerFromRequest(r)
	res, err := h.registry.Execute(r.Context(), caller, name, raw)
	if err != nil {
		switch {
		case errors.Is(err, ErrActionNotFound):
			httputil.WriteError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, ErrForbidden):
			httputil.WriteError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, ErrBadInput):
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}
