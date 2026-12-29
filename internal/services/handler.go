package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/auth"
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
	mux.HandleFunc("POST /api/quadlet/validate", h.middleware.RequireAdmin(h.handleValidateQuadletGlobal))
	mux.HandleFunc("POST /api/services/{id}/quadlet/demote", h.middleware.RequireAuth(h.handleDemoteQuadlet))
	mux.HandleFunc("POST /api/services/{id}/group-pod", h.middleware.RequireAuth(h.handleGroupIntoPod))
	mux.HandleFunc("POST /api/services/{id}/ungroup-pod", h.middleware.RequireAuth(h.handleUngroupFromPod))
	mux.HandleFunc("POST /api/services/{id}/drop-upload", h.middleware.RequireAuth(h.handleDropUpload))
	mux.HandleFunc("POST /api/services/validate-manifest", h.middleware.RequireAuth(h.handleValidateManifest))
	mux.HandleFunc("POST /api/services/{id}/validate-manifest", h.middleware.RequireAuth(h.handleValidateManifest))
	mux.HandleFunc("POST /api/services/{id}/compose/sync", h.middleware.RequireAuth(h.handleSyncCompose))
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
	}
	if k8sContainsUnsafeHostAccess(s.K8sYaml) {
		return "Administrator privileges required for Kubernetes hostPath, host network/PID/IPC, or privileged securityContext"
	}
	if composeContainsUnsafeDirectives(s.ComposeYaml) {
		return "Administrator privileges required for Compose privileged, host networking/namespaces, capabilities, or devices"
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

func composeContainsUnsafeDirectives(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err != nil {
		return false
	}
	svcsRaw, ok := doc["services"].(map[string]any)
	if !ok {
		return false
	}
	for _, entry := range svcsRaw {
		svcMap, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if priv, ok := svcMap["privileged"].(bool); ok && priv {
			return true
		}
		if privStr, ok := svcMap["privileged"].(string); ok {
			t := strings.TrimSpace(privStr)
			if strings.EqualFold(t, "true") || strings.Contains(t, "$") {
				return true
			}
		}
		for _, nsKey := range []string{"network_mode", "pid", "ipc", "userns_mode"} {
			if mode, ok := svcMap[nsKey].(string); ok {
				t := strings.TrimSpace(mode)
				if strings.EqualFold(t, "host") || strings.Contains(t, "$") {
					return true
				}
			}
		}
		for _, listKey := range []string{"cap_add", "devices"} {
			if listVal, ok := svcMap[listKey].([]any); ok && len(listVal) > 0 {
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

func (h *Handler) handleDeploy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	trigger := "manual"
	var body struct {
		Trigger            string `json:"trigger"`
		Commit             string `json:"commit"`
		Image              string `json:"image"`
		TargetDeploymentID string `json:"targetDeploymentId"`
		NoCache            bool   `json:"noCache"`
		FreshVolumes       bool   `json:"freshVolumes"`
	}
	if err := httputil.DecodeJSONBody(w, r, &body, 0); err == nil {
		if body.Trigger != "" {
			trigger = body.Trigger
		}
		if body.FreshVolumes && trigger != "rollback" {
			trigger = "fresh_volumes"
		} else if body.NoCache && trigger != "rollback" {
			trigger = "rebuild"
		}
	}
	dep, err := h.service.StartDeploy(r.Context(), id, trigger, body.Commit, body.Image, body.TargetDeploymentID)
	if err != nil {
		if errors.Is(err, ErrDeployInProgress) {
			httputil.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusAccepted, dep)
}

func (h *Handler) handleCancelDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensurePermission(w, r, auth.PermissionDeployServices) {
		return
	}
	if _, ok := h.ensureDeploymentAccess(w, r, id); !ok {
		return
	}
	dep, err := h.service.CancelDeployment(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, dep)
}

func (h *Handler) handleCancelServiceDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	svc, err := h.service.CancelServiceDeployment(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
}

func (h *Handler) handleGetDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	dep, ok := h.ensureDeploymentAccess(w, r, id)
	if !ok {
		return
	}
	httputil.WriteJSON(w, http.StatusOK, dep)
}

func (h *Handler) handleDeleteDeployment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensurePermission(w, r, auth.PermissionDeployServices) {
		return
	}
	if _, ok := h.ensureDeploymentAccess(w, r, id); !ok {
		return
	}
	if err := h.service.DeleteDeployment(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Deployment deleted"})
}

func (h *Handler) handleClearDeployments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	keepActive := r.URL.Query().Get("keepActive") != "false"
	if err := h.service.ClearServiceDeployments(r.Context(), id, keepActive); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Deployment history cleared"})
}

func (h *Handler) handleGetDeploymentLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ValidDeploymentLogID(id) {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid deployment id")
		return
	}
	if _, ok := h.ensureDeploymentAccess(w, r, id); !ok {
		return
	}
	logs, err := h.service.GetDeploymentLogs(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"deploymentId": id,
		"logs":         logs,
	})
}

func (h *Handler) handleStreamDeploymentLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ValidDeploymentLogID(id) {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid deployment id")
		return
	}
	if _, ok := h.ensureDeploymentAccess(w, r, id); !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Escape the server-wide WriteDeadline: SSE keeps an open response by
	// design and the server's 60s WriteTimeout would otherwise sever every
	// stream a minute after it opened.
	if rc := http.NewResponseController(w); rc != nil {
		if err := rc.SetWriteDeadline(time.Time{}); err != nil {
			log.Printf("[SSE] could not clear write deadline for deployment log stream: %v", err)
		}
	}

	// Send current accumulated logs first
	currentLogs, _ := h.service.GetDeploymentLogs(r.Context(), id)
	if currentLogs != "" {
		lines := strings.Split(strings.TrimSpace(currentLogs), "\n")
		for _, l := range lines {
			trimmed := strings.TrimSpace(l)
			if trimmed != "" {
				fmt.Fprintf(w, "data: %s\n\n", trimmed)
			}
		}
		flusher.Flush()
	}

	ch, unsub := h.service.SubscribeLogs(id)
	defer unsub()

	// Keep-alive comment ping so intermediaries do not drop a quiet stream;
	// a failed write means the client is gone.
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()

	notify := r.Context().Done()
	for {
		select {
		case <-notify:
			return
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case line, ok := <-ch:
			if !ok {
				return
			}
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				fmt.Fprintf(w, "data: %s\n\n", trimmed)
				flusher.Flush()
			}
		}
	}
}

func (h *Handler) handleListDeployments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := h.ensureServiceAccess(w, r, id); !ok {
		return
	}
	deployments, err := h.service.ListDeployments(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range deployments {
		deployments[i] = redactDeploymentSnapshot(deployments[i])
	}
	httputil.WriteJSON(w, http.StatusOK, deployments)
}

func (h *Handler) handleStart(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	svc, err := h.service.StartService(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
}

func (h *Handler) handleStop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	svc, err := h.service.StopService(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
}

func (h *Handler) handleRestart(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	svc, err := h.service.RestartService(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
}

func (h *Handler) handleGetJournal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := h.ensureServiceAccess(w, r, id); !ok {
		return
	}
	lines := 100
	if lStr := r.URL.Query().Get("lines"); lStr != "" {
		if val, err := strconv.Atoi(lStr); err == nil && val > 0 {
			lines = val
		}
	}
	// Bound the work a single request can ask journalctl for.
	const maxJournalLines = 5000
	if lines > maxJournalLines {
		lines = maxJournalLines
	}
	out, err := h.service.GetServiceJournal(r.Context(), id, lines)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"serviceId": id,
		"journal":   out,
	})
}

func (h *Handler) handleValidateQuadlet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	svc, ok := h.ensureServiceAccess(w, r, id)
	if !ok {
		return
	}
	var req struct {
		Content string            `json:"content"`
		Files   map[string]string `json:"files"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil && !errors.Is(err, io.EOF) {
		httputil.WriteDecodeError(w, err)
		return
	}

	content := req.Content
	if content == "" && len(req.Files) == 0 && svc != nil {
		content = svc.QuadletConfig
	}

	valid, out, err := h.service.ValidateQuadlet(r.Context(), content, req.Files)
	resp := map[string]interface{}{
		"valid":  valid,
		"output": out,
	}
	if err != nil {
		resp["error"] = err.Error()
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// handleQuadletPreview returns generated unit files plus the real `quadlet
// -dryrun` verdict — data only, nothing is written to the systemd search path.
func (h *Handler) handleQuadletPreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionRevealSecrets) {
		return
	}
	files, valid, dryrun, verr := h.service.PreviewQuadlet(r.Context(), id)
	if files == nil && verr != nil {
		httputil.WriteError(w, http.StatusBadRequest, verr.Error())
		return
	}
	resp := map[string]interface{}{
		"files":  files,
		"valid":  valid,
		"dryrun": dryrun,
	}
	if verr != nil {
		resp["error"] = verr.Error()
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleValidateQuadletGlobal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string            `json:"content"`
		Files   map[string]string `json:"files"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	valid, out, err := h.service.ValidateQuadlet(r.Context(), req.Content, req.Files)
	resp := map[string]interface{}{
		"valid":  valid,
		"output": out,
	}
	if err != nil {
		resp["error"] = err.Error()
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleValidateManifest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var existingSvc *Service
	if id != "" {
		svc, ok := h.ensureServiceAccess(w, r, id)
		if !ok {
			return
		}
		existingSvc = svc
	}
	var req struct {
		Type string `json:"type"` // "kubernetes" | "compose"
		Yaml string `json:"yaml"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil && !errors.Is(err, io.EOF) {
		httputil.WriteDecodeError(w, err)
		return
	}

	content := req.Yaml
	manifestType := strings.ToLower(strings.TrimSpace(req.Type))

	// If payload body was empty, reuse service yaml verified above
	if strings.TrimSpace(content) == "" && existingSvc != nil {
		if manifestType == "compose" || existingSvc.Type == "compose" {
			content = existingSvc.ComposeYaml
			manifestType = "compose"
		} else {
			content = existingSvc.K8sYaml
			manifestType = "kubernetes"
		}
	}

	var res ManifestValidationResult
	if manifestType == "compose" {
		res = ValidateComposeManifest(r.Context(), content)
	} else {
		res = ValidateKubernetesPodManifest(r.Context(), content)
	}

	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) handleDemoteQuadlet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	svc, err := h.service.DemoteQuadlet(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
}

func (h *Handler) handleGroupIntoPod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	var req struct {
		PodName   string   `json:"podName"`
		CreatePod bool     `json:"createPod"`
		Ports     []string `json:"ports"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	svc, err := h.service.GroupIntoPod(r.Context(), id, req.PodName, req.CreatePod, req.Ports)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
}

func (h *Handler) handleUngroupFromPod(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	svc, err := h.service.UngroupFromPod(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
}

// handleRevealEnv returns decrypted values for the requested env keys. This is
// the only read path that hands out secret values; list/get never do.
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

// handleRotateWebhook issues a fresh webhook token; older tokens stop working.
func (h *Handler) handleRotateWebhook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionRevealSecrets) {
		return
	}
	token, err := h.service.RotateWebhookToken(r.Context(), id)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"webhookToken": token,
		"hasWebhook":   true,
	})
}

// handleRotateWebhookSecret issues a fresh signature secret and returns it once.
func (h *Handler) handleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionRevealSecrets) {
		return
	}
	secret, err := h.service.RotateWebhookSecret(r.Context(), id)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"webhookSecret":    secret,
		"hasWebhookSecret": true,
	})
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
