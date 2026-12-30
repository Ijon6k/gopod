package services

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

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

	valid, out, mode, err := h.service.ValidateQuadletWithMode(r.Context(), content, req.Files)
	resp := map[string]interface{}{
		"valid":      valid,
		"output":     out,
		"dryRunMode": mode,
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
	files, valid, dryrun, mode, verr := h.service.PreviewQuadletWithMode(r.Context(), id)
	if files == nil && verr != nil {
		httputil.WriteError(w, http.StatusBadRequest, verr.Error())
		return
	}
	resp := map[string]interface{}{
		"files":      files,
		"valid":      valid,
		"dryrun":     dryrun,
		"dryRunMode": mode,
	}
	if verr != nil {
		resp["error"] = verr.Error()
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleQuadletStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := h.ensureServiceAccess(w, r, id); !ok {
		return
	}
	detail, err := h.service.GetQuadletStatus(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, detail)
}

func (h *Handler) handleQuadletControl(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureServicePermission(w, r, id, auth.PermissionDeployServices) {
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	detail, err := h.service.ControlQuadlet(r.Context(), id, req.Action)
	if err != nil {
		httputil.WriteJSON(w, http.StatusBadRequest, map[string]interface{}{
			"error":  err.Error(),
			"status": detail,
		})
		return
	}
	httputil.WriteJSON(w, http.StatusOK, detail)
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
	valid, out, mode, err := h.service.ValidateQuadletWithMode(r.Context(), req.Content, req.Files)
	resp := map[string]interface{}{
		"valid":      valid,
		"output":     out,
		"dryRunMode": mode,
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
