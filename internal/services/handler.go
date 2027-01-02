package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/pkg/crypto"
	"github.com/ijon6k/gopod/pkg/httputil"

	"gopkg.in/yaml.v3"
)

// Handler handles service workload HTTP endpoints and CI/CD webhooks.
type Handler struct {
	service    *WorkloadService
	middleware *auth.Middleware
	deduper    *webhookDeduper
}

// NewHandler creates a new services domain handler.
func NewHandler(service *WorkloadService, mw *auth.Middleware) *Handler {
	return &Handler{
		service:    service,
		middleware: mw,
		deduper:    newWebhookDeduper(),
	}
}

// RegisterRoutes registers service endpoints on the mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/services", h.middleware.RequireAuth(h.handleList))
	mux.HandleFunc("POST /api/services", h.middleware.RequireAuth(h.handleCreate))
	mux.HandleFunc("GET /api/services/{id}", h.middleware.RequireAuth(h.handleGet))
	mux.HandleFunc("PUT /api/services/{id}", h.middleware.RequireAuth(h.handleUpdate))
	mux.HandleFunc("DELETE /api/services/{id}", h.middleware.RequireAuth(h.handleDelete))

	// Deployment control
	mux.HandleFunc("POST /api/services/{id}/deploy", h.middleware.RequireAuth(h.handleDeploy))
	mux.HandleFunc("POST /api/services/{id}/start", h.middleware.RequireAuth(h.handleStart))
	mux.HandleFunc("POST /api/services/{id}/stop", h.middleware.RequireAuth(h.handleStop))
	mux.HandleFunc("POST /api/services/{id}/restart", h.middleware.RequireAuth(h.handleRestart))
	mux.HandleFunc("GET /api/services/{id}/deployments", h.middleware.RequireAuth(h.handleListDeployments))
	mux.HandleFunc("DELETE /api/services/{id}/deployments", h.middleware.RequireAuth(h.handleClearDeployments))
	mux.HandleFunc("GET /api/deployments", h.middleware.RequireAuth(h.handleListAllDeployments))
	mux.HandleFunc("GET /api/deployments/{id}", h.middleware.RequireAuth(h.handleGetDeployment))
	mux.HandleFunc("DELETE /api/deployments/{id}", h.middleware.RequireAuth(h.handleDeleteDeployment))
	mux.HandleFunc("GET /api/deployments/{id}/logs", h.middleware.RequireAuth(h.handleGetDeploymentLogs))
	// Streaming clients (EventSource) cannot set an Authorization header and
	// the URL query token is scoped to exactly these routes.
	mux.HandleFunc("GET /api/deployments/{id}/logs/stream", h.middleware.RequireAuthAllowQuery(h.handleStreamDeploymentLogs))
	mux.HandleFunc("POST /api/deployments/{id}/cancel", h.middleware.RequireAuth(h.handleCancelDeployment))
	mux.HandleFunc("POST /api/services/{id}/cancel", h.middleware.RequireAuth(h.handleCancelServiceDeployment))

	// Public CI/CD webhook endpoint (authenticated via unguessable webhook token)
	mux.HandleFunc("POST /api/deploy/webhook/{token}", h.handleWebhook)

	// Observability & Quadlet promotion
	mux.HandleFunc("GET /api/services/{id}/journal", h.middleware.RequireAuth(h.handleGetJournal))
	mux.HandleFunc("POST /api/services/{id}/quadlet/validate", h.middleware.RequireAuth(h.handleValidateQuadlet))
	mux.HandleFunc("POST /api/services/{id}/quadlet/preview", h.middleware.RequireAuth(h.handleQuadletPreview))
	mux.HandleFunc("GET /api/services/{id}/quadlet/status", h.middleware.RequireAuth(h.handleQuadletStatus))
	mux.HandleFunc("POST /api/services/{id}/quadlet/control", h.middleware.RequireAuth(h.handleQuadletControl))
	mux.HandleFunc("POST /api/quadlet/validate", h.middleware.RequireAdmin(h.handleValidateQuadletGlobal))
	mux.HandleFunc("POST /api/services/{id}/quadlet/demote", h.middleware.RequireAuth(h.handleDemoteQuadlet))
	mux.HandleFunc("POST /api/services/{id}/group-pod", h.middleware.RequireAuth(h.handleGroupIntoPod))
	mux.HandleFunc("POST /api/services/{id}/ungroup-pod", h.middleware.RequireAuth(h.handleUngroupFromPod))
	mux.HandleFunc("POST /api/services/{id}/drop-upload", h.middleware.RequireAuth(h.handleDropUpload))
	mux.HandleFunc("POST /api/services/validate-manifest", h.middleware.RequireAuth(h.handleValidateManifest))
	mux.HandleFunc("POST /api/services/{id}/validate-manifest", h.middleware.RequireAuth(h.handleValidateManifest))
	mux.HandleFunc("POST /api/services/{id}/compose/sync", h.middleware.RequireAuth(h.handleSyncCompose))
	mux.HandleFunc("POST /api/services/{id}/clone", h.middleware.RequireAuth(h.handleClone))
	mux.HandleFunc("GET /api/system/linger", h.middleware.RequireAdmin(h.handleGetLinger))

	// On-demand secret access. List/get responses never carry secret env
	// values or the webhook token; these endpoints hand them out explicitly.
	mux.HandleFunc("POST /api/services/{id}/env/reveal", h.middleware.RequireAuth(h.handleRevealEnv))
	mux.HandleFunc("GET /api/services/{id}/webhook", h.middleware.RequireAuth(h.handleRevealWebhook))
	mux.HandleFunc("POST /api/services/{id}/webhook/rotate", h.middleware.RequireAuth(h.handleRotateWebhook))
	mux.HandleFunc("POST /api/services/{id}/webhook/secret", h.middleware.RequireAuth(h.handleRotateWebhookSecret))

	// Cleanup engine: inventory + manual run (nightly job runs unattended).
	mux.HandleFunc("GET /api/system/gc/preview", h.middleware.RequireAdmin(h.handleGCPreview))
	mux.HandleFunc("POST /api/system/gc", h.middleware.RequireAdmin(h.handleRunGC))
}

func (h *Handler) ensureProjectAccess(w http.ResponseWriter, r *http.Request, projectID string) bool {
	if h.middleware != nil && !h.middleware.CanAccessProject(r, projectID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
		return false
	}
	return true
}

// UnsafeWorkloadReason returns a non-empty message when a non-admin workload
// requests privileged capabilities, raw Quadlet units, or sensitive host mounts.
func UnsafeWorkloadReason(s Service, existing *Service) string {
	return unsafeWorkloadReason(s, existing)
}

func unsafeWorkloadReason(s Service, existing *Service) string {
	if strings.EqualFold(strings.TrimSpace(s.Type), "quadlet") || strings.EqualFold(strings.TrimSpace(s.RuntimeTarget), "quadlet") {
		return "Administrator privileges required to create or run Quadlet services"
	}
	if strings.TrimSpace(s.QuadletConfig) != "" {
		if existing == nil || !strings.EqualFold(strings.TrimSpace(s.Type), "pod") ||
			strings.TrimSpace(s.QuadletConfig) != strings.TrimSpace(existing.QuadletConfig) {
			return "Administrator privileges required to configure raw Quadlet units"
		}
	}
	if s.Advanced != nil {
		if s.Advanced.Security.Privileged {
			return "Administrator privileges required for privileged containers"
		}
		if len(s.Advanced.Security.CapAdd) > 0 {
			return "Administrator privileges required to add Linux capabilities"
		}
		if len(s.Advanced.Runtime.Devices) > 0 {
			return "Administrator privileges required to pass host devices"
		}
		if strings.EqualFold(strings.TrimSpace(s.Advanced.Runtime.UserNamespace), "host") {
			return "Administrator privileges required for host user namespace"
		}
		for _, v := range s.Advanced.Storage.Volumes {
			if reason := podman.IsSensitiveHostVolumeSource(v.Source); reason != "" {
				return "Administrator privileges required for sensitive host volume mount: " + reason
			}
		}
	}
	if k8sContainsUnsafeHostAccess(s.K8sYaml) {
		return "Administrator privileges required for Kubernetes hostPath, host network/PID/IPC, or privileged securityContext"
	}
	if composeContainsUnsafeDirectives(s.ComposeYaml) {
		return "Administrator privileges required for Compose privileged, host networking/namespaces, capabilities, or devices"
	}
	if reason := composeSensitiveVolumeReason(s.ComposeYaml); reason != "" {
		return "Administrator privileges required for sensitive host volume mount: " + reason
	}
	return ""
}

func (h *Handler) rejectPrivilegedNonAdminWorkload(w http.ResponseWriter, r *http.Request, s Service, existing *Service) bool {
	if h.middleware == nil || h.middleware.IsAdmin(r) {
		return false
	}
	if reason := unsafeWorkloadReason(s, existing); reason != "" {
		httputil.WriteError(w, http.StatusForbidden, reason)
		return true
	}
	return false
}

func k8sContainsUnsafeHostAccess(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	dec := yaml.NewDecoder(strings.NewReader(trimmed))
	for {
		var doc any
		if err := dec.Decode(&doc); err != nil {
			break
		}
		if docHasUnsafeK8s(doc) {
			return true
		}
	}
	return false
}

func docHasUnsafeK8s(v any) bool {
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			lk := strings.ToLower(strings.TrimSpace(k))
			switch lk {
			case "hostpath":
				if val != nil {
					return true
				}
			case "privileged", "hostnetwork", "hostpid", "hostipc":
				if b, ok := val.(bool); ok && b {
					return true
				}
			case "capabilities":
				if capMap, ok := val.(map[string]any); ok {
					if addVal, ok := capMap["add"]; ok {
						if slice, ok := addVal.([]any); ok && len(slice) > 0 {
							return true
						}
					}
				}
			}
			if docHasUnsafeK8s(val) {
				return true
			}
		}
	case []any:
		for _, item := range node {
			if docHasUnsafeK8s(item) {
				return true
			}
		}
	}
	return false
}

func (h *Handler) ensurePermission(w http.ResponseWriter, r *http.Request, perm auth.Permission) bool {
	if h.middleware != nil && !h.middleware.HasPermission(r, perm) {
		httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("Permission '%s' required", perm))
		return false
	}
	return true
}

func (h *Handler) ensureServiceAccess(w http.ResponseWriter, r *http.Request, serviceID string) (*Service, bool) {
	svc, err := h.service.GetService(r.Context(), serviceID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to verify service access")
		return nil, false
	}
	if svc == nil {
		httputil.WriteError(w, http.StatusNotFound, "Service not found")
		return nil, false
	}
	if h.middleware != nil && !h.middleware.CanAccessService(r, svc.ProjectID, svc.ID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to service denied")
		return nil, false
	}
	return svc, true
}

func (h *Handler) ensureServicePermission(w http.ResponseWriter, r *http.Request, serviceID string, perm auth.Permission) bool {
	if !h.ensurePermission(w, r, perm) {
		return false
	}
	_, ok := h.ensureServiceAccess(w, r, serviceID)
	return ok
}

func (h *Handler) ensureDeploymentAccess(w http.ResponseWriter, r *http.Request, deploymentID string) (*Deployment, bool) {
	dep, err := h.service.GetDeployment(r.Context(), deploymentID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to verify deployment access")
		return nil, false
	}
	if dep == nil {
		httputil.WriteError(w, http.StatusNotFound, "Deployment not found")
		return nil, false
	}
	if h.middleware != nil && !h.middleware.CanAccessService(r, dep.ProjectID, dep.ServiceID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to deployment denied")
		return nil, false
	}
	return dep, true
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	projectID := r.URL.Query().Get("projectId")
	if projectID != "" && !h.ensureProjectAccess(w, r, projectID) {
		return
	}
	list, err := h.service.ListServices(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.middleware != nil {
		restrictedProj, allowedProj := h.middleware.AllowedProjectSet(r)
		if restrictedProj {
			filtered := make([]Service, 0, len(list))
			for _, item := range list {
				if allowedProj[item.ProjectID] && h.middleware.CanAccessService(r, item.ProjectID, item.ID) {
					filtered = append(filtered, item)
				}
			}
			list = filtered
		}
	}
	httputil.WriteJSON(w, http.StatusOK, RedactServices(list))
}

func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request) {
	if !h.ensurePermission(w, r, auth.PermissionCreateServices) {
		return
	}
	var s Service
	if err := httputil.DecodeJSONBody(w, r, &s, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if !h.ensureProjectAccess(w, r, s.ProjectID) {
		return
	}
	if h.rejectPrivilegedNonAdminWorkload(w, r, s, nil) {
		return
	}
	s.RestrictPrivileged = h.middleware != nil && !h.middleware.IsAdmin(r)

	created, err := h.service.CreateService(r.Context(), s)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, RedactService(*created))
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s, ok := h.ensureServiceAccess(w, r, id)
	if !ok {
		return
	}
	if (s.Type == "quadlet" || s.RuntimeTarget == "quadlet" || strings.TrimSpace(s.QuadletConfig) != "") && h.service.deployer != nil {
		unit, file, active := h.service.deployer.DescribeQuadletSupervision(*s)
		s.QuadletUnit = unit
		s.QuadletFile = file
		s.QuadletActive = active
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*s))
}

func (h *Handler) handleUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensurePermission(w, r, auth.PermissionDeployServices) {
		return
	}
	existing, ok := h.ensureServiceAccess(w, r, id)
	if !ok {
		return
	}
	var s Service
	if err := httputil.DecodeJSONBody(w, r, &s, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	s.ID = id
	// Pin ProjectID to the existing service so a caller cannot reassign ownership across projects.
	s.ProjectID = existing.ProjectID
	if h.rejectPrivilegedNonAdminWorkload(w, r, s, existing) {
		return
	}
	s.RestrictPrivileged = h.middleware != nil && !h.middleware.IsAdmin(r)

	if err := h.service.UpdateService(r.Context(), s); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if stored, err := h.service.GetService(r.Context(), id); err == nil && stored != nil {
		s.HasWebhook = stored.WebhookToken != ""
		s.HasWebhookSecret = stored.WebhookSecret != "" || stored.WebhookSecretError
		s.WebhookSecretError = stored.WebhookSecretError
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(s))
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeleteServices) {
		return
	}
	deleteVolumes := r.URL.Query().Get("delete_volumes") == "true"
	if err := h.service.DeleteService(r.Context(), id, deleteVolumes); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Service deleted"})
}

func (h *Handler) handleRevealEnv(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionRevealSecrets) {
		return
	}
	var req struct {
		Keys []string `json:"keys"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if len(req.Keys) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "At least one key is required")
		return
	}
	if len(req.Keys) > 100 {
		httputil.WriteError(w, http.StatusBadRequest, "At most 100 keys can be revealed per request")
		return
	}
	values, err := h.service.RevealEnvValues(r.Context(), id, req.Keys)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{"values": values})
}

// handleRevealWebhook returns the webhook token on demand. The token is never
// part of list/get responses.
func (h *Handler) handleRevealWebhook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionRevealSecrets) {
		return
	}
	token, err := h.service.WebhookTokenFor(r.Context(), id)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	provider := ""
	hasSecret := false
	secretError := false
	if svc, err := h.service.GetService(r.Context(), id); err == nil && svc != nil {
		provider = svc.WebhookProvider
		hasSecret = svc.WebhookSecret != "" || svc.WebhookSecretError
		secretError = svc.WebhookSecretError
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"webhookToken":       token,
		"hasWebhook":         token != "",
		"webhookProvider":    provider,
		"hasWebhookSecret":   hasSecret,
		"webhookSecretError": secretError,
	})
}

func (h *Handler) handleRotateWebhookValue(w http.ResponseWriter, r *http.Request, rotate func(context.Context, string) (string, error), responseKey, hasKey string) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionRevealSecrets) {
		return
	}
	value, err := rotate(r.Context(), id)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		responseKey: value,
		hasKey:      true,
	})
}

// handleRotateWebhook issues a fresh webhook token; older tokens stop working.
func (h *Handler) handleRotateWebhook(w http.ResponseWriter, r *http.Request) {
	h.handleRotateWebhookValue(w, r, h.service.RotateWebhookToken, "webhookToken", "hasWebhook")
}

// handleRotateWebhookSecret issues a fresh signature secret and returns it once.
func (h *Handler) handleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	h.handleRotateWebhookValue(w, r, h.service.RotateWebhookSecret, "webhookSecret", "hasWebhookSecret")
}

func (h *Handler) handleGetLinger(w http.ResponseWriter, r *http.Request) {
	enabled, user := CheckSystemdLinger()
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"linger": enabled,
		"user":   user,
	})
}

// handleGCPreview returns a read-only inventory of reclaimable artifacts.
func (h *Handler) handleGCPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := h.service.GCPreview(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, preview)
}

type gcRunRequest struct {
	Scope          string   `json:"scope"`
	IncludeVolumes bool     `json:"includeVolumes"`
	Volumes        []string `json:"volumes"`
}

func (h *Handler) handleSyncCompose(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	updated, err := h.service.SyncComposeFromGit(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*updated))
}

// handleRunGC executes one cleanup pass. A run that finds a deployment in
// flight returns 200 with skipped=true rather than an error: skipping is the
// correct, safe outcome.
func (h *Handler) handleRunGC(w http.ResponseWriter, r *http.Request) {
	var req gcRunRequest
	if r.Body != nil {
		if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil && !errors.Is(err, io.EOF) {
			httputil.WriteDecodeError(w, err)
			return
		}
	}
	scope, err := ParseGCScope(req.Scope)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := h.service.RunGC(r.Context(), scope, req.IncludeVolumes, req.Volumes)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// redactDeploymentSnapshot ensures decrypted secrets stored for rollback in
// ConfigSnapshot are never returned over the HTTP API.
func redactDeploymentSnapshot(d Deployment) Deployment {
	raw := strings.TrimSpace(d.ConfigSnapshot)
	if raw == "" {
		return d
	}
	if !strings.HasPrefix(raw, "{") {
		dec, err := crypto.Decrypt(raw)
		if err != nil {
			d.ConfigSnapshot = ""
			return d
		}
		raw = dec
	}
	var svc Service
	if err := json.Unmarshal([]byte(raw), &svc); err != nil {
		d.ConfigSnapshot = ""
		return d
	}
	redacted := RedactService(svc)
	if b, err := json.Marshal(redacted); err == nil {
		d.ConfigSnapshot = string(b)
	} else {
		d.ConfigSnapshot = ""
	}
	return d
}

func (h *Handler) handleClone(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	src, err := h.service.GetService(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if src == nil {
		httputil.WriteError(w, http.StatusNotFound, "Service not found")
		return
	}

	var input CloneServiceInput
	if err := httputil.DecodeJSONBody(w, r, &input, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	targetProjectID := strings.TrimSpace(input.TargetProjectID)
	if targetProjectID == "" {
		targetProjectID = src.ProjectID
	}

	if h.middleware != nil {
		if !h.middleware.HasPermission(r, auth.PermissionCreateServices) {
			httputil.WriteError(w, http.StatusForbidden, "Permission 'canCreateServices' required")
			return
		}
		if !h.middleware.CanAccessService(r, src.ProjectID, src.ID) {
			httputil.WriteError(w, http.StatusForbidden, "Access to source service denied")
			return
		}
		if !h.middleware.CanAccessProject(r, targetProjectID) {
			httputil.WriteError(w, http.StatusForbidden, "Access to target project denied")
			return
		}
	}

	cloned, err := h.service.CloneService(r.Context(), id, input)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, RedactService(*cloned))
}
