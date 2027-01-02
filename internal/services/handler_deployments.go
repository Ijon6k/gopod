package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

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
				fmt.Fprintf(w, "data: %s\n\n", trimmed) //nolint:gosec // text/event-stream payload, not HTML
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

func (h *Handler) handleListAllDeployments(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	deployments, err := h.service.ListAllDeployments(r.Context(), limit)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.middleware != nil {
		restrictedProj, allowedProj := h.middleware.AllowedProjectSet(r)
		if restrictedProj {
			filtered := make([]Deployment, 0, len(deployments))
			for _, dep := range deployments {
				if allowedProj[dep.ProjectID] && h.middleware.CanAccessService(r, dep.ProjectID, dep.ServiceID) {
					filtered = append(filtered, redactDeploymentSnapshot(dep))
				}
			}
			httputil.WriteJSON(w, http.StatusOK, filtered)
			return
		}
	}
	for i := range deployments {
		deployments[i] = redactDeploymentSnapshot(deployments[i])
	}
	httputil.WriteJSON(w, http.StatusOK, deployments)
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

func (h *Handler) handleLifecycle(run func(context.Context, string) (*Service, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
			return
		}
		svc, err := run(r.Context(), id)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, RedactService(*svc))
	}
}

func (h *Handler) handleStart(w http.ResponseWriter, r *http.Request) {
	h.handleLifecycle(h.service.StartService)(w, r)
}

func (h *Handler) handleStop(w http.ResponseWriter, r *http.Request) {
	h.handleLifecycle(h.service.StopService)(w, r)
}

func (h *Handler) handleRestart(w http.ResponseWriter, r *http.Request) {
	h.handleLifecycle(h.service.RestartService)(w, r)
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
