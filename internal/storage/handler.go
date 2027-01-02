package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler handles storage snapshots and backup schedules.
type Handler struct {
	service    *Service
	middleware *auth.Middleware
}

// NewHandler creates a new storage domain handler.
func NewHandler(service *Service, mw *auth.Middleware) *Handler {
	return &Handler{
		service:    service,
		middleware: mw,
	}
}

// RegisterRoutes registers storage endpoints on the mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/storage/snapshots", h.middleware.RequireAuth(h.handleListSnapshots))
	mux.HandleFunc("POST /api/storage/snapshots", h.middleware.RequireAuth(h.handleCreateSnapshot))
	mux.HandleFunc("POST /api/storage/snapshots/{id}/restore", h.middleware.RequireAuth(h.handleRestoreSnapshot))
	mux.HandleFunc("GET /api/storage/snapshots/{id}/download", h.middleware.RequireAuth(h.handleDownloadSnapshot))
	mux.HandleFunc("DELETE /api/storage/snapshots/{id}", h.middleware.RequireAuth(h.handleDeleteSnapshot))
	mux.HandleFunc("POST /api/storage/database/dump", h.middleware.RequireAuth(h.handleCreateDatabaseDump))

	mux.HandleFunc("GET /api/storage/schedules", h.middleware.RequireAuth(h.handleListSchedules))
	mux.HandleFunc("POST /api/storage/schedules", h.middleware.RequireAuth(h.handleCreateSchedule))
	mux.HandleFunc("POST /api/storage/schedules/{id}/toggle", h.middleware.RequireAuth(h.handleToggleSchedule))
	mux.HandleFunc("DELETE /api/storage/schedules/{id}", h.middleware.RequireAuth(h.handleDeleteSchedule))

	mux.HandleFunc("GET /api/storage/destinations", h.middleware.RequireAdmin(h.handleListDestinations))
	mux.HandleFunc("POST /api/storage/destinations", h.middleware.RequireAdmin(h.handleCreateDestination))
	mux.HandleFunc("POST /api/storage/destinations/test", h.middleware.RequireAdmin(h.handleTestDestinationStruct))
	mux.HandleFunc("POST /api/storage/destinations/{id}/test", h.middleware.RequireAdmin(h.handleTestDestination))
	mux.HandleFunc("DELETE /api/storage/destinations/{id}", h.middleware.RequireAdmin(h.handleDeleteDestination))

	// Frontend compatibility aliases (/api/volumes/*)
	mux.HandleFunc("GET /api/volumes/snapshots", h.middleware.RequireAuth(h.handleListSnapshots))
	mux.HandleFunc("POST /api/volumes/snapshots", h.middleware.RequireAuth(h.handleCreateSnapshot))
	mux.HandleFunc("POST /api/volumes/snapshot", h.middleware.RequireAuth(h.handleCreateSnapshot))
	mux.HandleFunc("POST /api/volumes/snapshots/{id}/restore", h.middleware.RequireAuth(h.handleRestoreSnapshot))
	mux.HandleFunc("GET /api/volumes/snapshots/{id}/download", h.middleware.RequireAuth(h.handleDownloadSnapshot))
	mux.HandleFunc("DELETE /api/volumes/snapshots/{id}", h.middleware.RequireAuth(h.handleDeleteSnapshot))
	mux.HandleFunc("POST /api/volumes/database/dump", h.middleware.RequireAuth(h.handleCreateDatabaseDump))
	mux.HandleFunc("GET /api/volumes/schedules", h.middleware.RequireAuth(h.handleListSchedules))
	mux.HandleFunc("POST /api/volumes/schedules", h.middleware.RequireAuth(h.handleCreateSchedule))
	mux.HandleFunc("POST /api/volumes/schedules/{id}/toggle", h.middleware.RequireAuth(h.handleToggleSchedule))
	mux.HandleFunc("DELETE /api/volumes/schedules/{id}", h.middleware.RequireAuth(h.handleDeleteSchedule))

	// Destination aliases on the same compatibility prefix.
	mux.HandleFunc("GET /api/volumes/destinations", h.middleware.RequireAdmin(h.handleListDestinations))
	mux.HandleFunc("POST /api/volumes/destinations", h.middleware.RequireAdmin(h.handleCreateDestination))
	mux.HandleFunc("POST /api/volumes/destinations/test", h.middleware.RequireAdmin(h.handleTestDestinationStruct))
	mux.HandleFunc("POST /api/volumes/destinations/{id}/test", h.middleware.RequireAdmin(h.handleTestDestination))
	mux.HandleFunc("DELETE /api/volumes/destinations/{id}", h.middleware.RequireAdmin(h.handleDeleteDestination))

	// System / Self-Backup endpoints (admin-only disaster recovery)
	mux.HandleFunc("POST /api/system/backup", h.middleware.RequireAdmin(h.handleCreateSystemBackup))
	mux.HandleFunc("GET /api/system/backups", h.middleware.RequireAdmin(h.handleListSystemBackups))
	mux.HandleFunc("GET /api/system/backups/{id}/verify", h.middleware.RequireAdmin(h.handleVerifySystemBackup))
	mux.HandleFunc("POST /api/system/backups/{id}/test-decrypt", h.middleware.RequireAdmin(h.handleTestDecryptBackupKey))
	mux.HandleFunc("GET /api/system/backup/recovery-key", h.middleware.RequireAdmin(h.handleGetRecoveryKeyStatus))
	mux.HandleFunc("POST /api/system/backup/recovery-key/generate", h.middleware.RequireAdmin(h.handleGenerateRecoveryKey))
	mux.HandleFunc("DELETE /api/system/backup/recovery-key", h.middleware.RequireAdmin(h.handleDisableRecoveryKey))
	mux.HandleFunc("GET /api/system/backup/schedule", h.middleware.RequireAdmin(h.handleGetSystemBackupSchedule))
	mux.HandleFunc("POST /api/system/backup/schedule", h.middleware.RequireAdmin(h.handleSaveSystemBackupSchedule))
	mux.HandleFunc("GET /api/system/security/key-status", h.middleware.RequireAdmin(h.handleGetKeyStatus))
}

// ── Snapshots ──

func (h *Handler) ensureProjectAccess(w http.ResponseWriter, r *http.Request, projectID string) bool {
	if h.middleware != nil && !h.middleware.CanAccessProject(r, projectID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
		return false
	}
	return true
}

func (h *Handler) ensureBackupPermission(w http.ResponseWriter, r *http.Request, projectID, serviceID string) bool {
	if h.middleware == nil {
		return true
	}
	if !h.middleware.HasPermission(r, auth.PermissionManageBackups) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canManageBackups' required")
		return false
	}
	if !h.middleware.CanAccessService(r, projectID, serviceID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
		return false
	}
	return true
}

func (h *Handler) ensureSnapshotAccess(w http.ResponseWriter, r *http.Request, snapID string, requireManage bool) bool {
	snap, err := h.service.GetSnapshot(r.Context(), snapID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to verify snapshot access")
		return false
	}
	if snap == nil {
		httputil.WriteError(w, http.StatusNotFound, ErrSnapshotNotFound.Error())
		return false
	}
	if h.middleware == nil {
		return true
	}
	if requireManage && !h.middleware.HasPermission(r, auth.PermissionManageBackups) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canManageBackups' required")
		return false
	}
	if !h.middleware.CanAccessService(r, snap.ProjectID, snap.ServiceID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
		return false
	}
	return true
}

func (h *Handler) ensureScheduleAccess(w http.ResponseWriter, r *http.Request, schedID string, requireManage bool) bool {
	sched, err := h.service.GetSchedule(r.Context(), schedID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "Failed to verify schedule access")
		return false
	}
	if sched == nil {
		httputil.WriteError(w, http.StatusNotFound, ErrScheduleNotFound.Error())
		return false
	}
	if h.middleware == nil {
		return true
	}
	if requireManage && !h.middleware.HasPermission(r, auth.PermissionManageBackups) {
		httputil.WriteError(w, http.StatusForbidden, "Permission 'canManageBackups' required")
		return false
	}
	if !h.middleware.CanAccessService(r, sched.ProjectID, sched.ServiceID) {
		httputil.WriteError(w, http.StatusForbidden, "Access to project denied")
		return false
	}
	return true
}

func (h *Handler) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	projectID := r.URL.Query().Get("projectId")
	if projectID != "" && !h.ensureProjectAccess(w, r, projectID) {
		return
	}
	serviceID := r.URL.Query().Get("serviceId")
	snapshots, err := h.service.ListSnapshots(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.middleware != nil {
		if restricted, allowed := h.middleware.AllowedProjectSet(r); restricted {
			filtered := make([]VolumeSnapshot, 0, len(snapshots))
			for _, s := range snapshots {
				if allowed[s.ProjectID] && h.middleware.CanAccessService(r, s.ProjectID, s.ServiceID) {
					filtered = append(filtered, s)
				}
			}
			snapshots = filtered
		}
	}
	if serviceID != "" {
		filtered := make([]VolumeSnapshot, 0, len(snapshots))
		for _, s := range snapshots {
			if s.ServiceID == serviceID {
				filtered = append(filtered, s)
			}
		}
		snapshots = filtered
	}
	httputil.WriteJSON(w, http.StatusOK, snapshots)
}

func (h *Handler) handleCreateDatabaseDump(w http.ResponseWriter, r *http.Request) {
	var req DatabaseDumpRequest
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if !h.ensureBackupPermission(w, r, req.ProjectID, req.ServiceID) {
		return
	}
	snap, err := h.service.CreateDatabaseDump(r.Context(), req)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, snap)
}

func (h *Handler) handleCreateSnapshot(w http.ResponseWriter, r *http.Request) {
	var snap VolumeSnapshot
	if err := httputil.DecodeJSONBody(w, r, &snap, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if !h.ensureBackupPermission(w, r, snap.ProjectID, snap.ServiceID) {
		return
	}

	created, err := h.service.CreateSnapshot(r.Context(), snap)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleDeleteSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureSnapshotAccess(w, r, id, true) {
		return
	}
	if err := h.service.DeleteSnapshot(r.Context(), id); err != nil {
		if errors.Is(err, ErrSnapshotNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Snapshot deleted"})
}

func (h *Handler) handleRestoreSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureSnapshotAccess(w, r, id, true) {
		return
	}
	var opts DatabaseRestoreRequest
	if err := httputil.DecodeJSONBody(w, r, &opts, 0); err != nil && !errors.Is(err, io.EOF) {
		httputil.WriteDecodeError(w, err)
		return
	}
	if targetSvc := strings.TrimSpace(opts.ServiceID); targetSvc != "" && h.middleware != nil && !h.middleware.IsAdmin(r) {
		if !h.middleware.HasPermission(r, auth.PermissionManageBackups) {
			httputil.WriteError(w, http.StatusForbidden, "Permission 'canManageBackups' required")
			return
		}
		projID, ok := h.service.ResolveServiceProject(r.Context(), targetSvc)
		if !ok || !h.middleware.CanAccessService(r, projID, targetSvc) {
			httputil.WriteError(w, http.StatusForbidden, "Access to target restore service denied")
			return
		}
	}
	if err := h.service.RestoreSnapshotWithOptions(r.Context(), id, opts); err != nil {
		switch {
		case errors.Is(err, ErrSnapshotNotFound):
			httputil.WriteError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, ErrSystemRestoreUnsupported):
			// Rejection is a client-side semantic mistake, not a server fault.
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Snapshot restored successfully"})
}

func (h *Handler) handleDownloadSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureSnapshotAccess(w, r, id, false) {
		return
	}
	filePath, filename, err := h.service.GetSnapshotFilePath(r.Context(), id)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	http.ServeFile(w, r, filePath)
}

// ── Schedules ──

func (h *Handler) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	projectID := r.URL.Query().Get("projectId")
	if projectID != "" && !h.ensureProjectAccess(w, r, projectID) {
		return
	}
	serviceID := r.URL.Query().Get("serviceId")
	schedules, err := h.service.ListSchedules(r.Context(), projectID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.middleware != nil {
		if restricted, allowed := h.middleware.AllowedProjectSet(r); restricted {
			filtered := make([]VolumeSchedule, 0, len(schedules))
			for _, s := range schedules {
				if allowed[s.ProjectID] && h.middleware.CanAccessService(r, s.ProjectID, s.ServiceID) {
					filtered = append(filtered, s)
				}
			}
			schedules = filtered
		}
	}
	if serviceID != "" {
		filtered := make([]VolumeSchedule, 0, len(schedules))
		for _, s := range schedules {
			if s.ServiceID == serviceID {
				filtered = append(filtered, s)
			}
		}
		schedules = filtered
	}
	httputil.WriteJSON(w, http.StatusOK, schedules)
}

func (h *Handler) handleCreateSchedule(w http.ResponseWriter, r *http.Request) {
	var sched VolumeSchedule
	if err := httputil.DecodeJSONBody(w, r, &sched, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if !h.ensureBackupPermission(w, r, sched.ProjectID, sched.ServiceID) {
		return
	}

	created, err := h.service.CreateSchedule(r.Context(), sched)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureScheduleAccess(w, r, id, true) {
		return
	}
	if err := h.service.DeleteSchedule(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Schedule deleted"})
}

func (h *Handler) handleToggleSchedule(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureScheduleAccess(w, r, id, true) {
		return
	}
	sched, err := h.service.ToggleSchedule(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrScheduleNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sched)
}

// ── Destinations ──

// handleListDestinations returns every destination with its secret redacted.
func (h *Handler) handleListDestinations(w http.ResponseWriter, r *http.Request) {
	dests, err := h.service.ListDestinations(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, dests)
}

// handleCreateDestination stores a new S3-compatible destination. The secret
// in the response is empty by contract: writes are accepted, reads are not.
func (h *Handler) handleCreateDestination(w http.ResponseWriter, r *http.Request) {
	var d BackupDestination
	if err := httputil.DecodeJSONBody(w, r, &d, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	created, err := h.service.CreateDestination(r.Context(), d)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

// handleDeleteDestination removes the destination; schedules referencing it
// degrade to local-only snapshots.
func (h *Handler) handleDeleteDestination(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.service.DeleteDestination(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Destination deleted"})
}

// handleTestDestinationStruct probes an unsaved destination from a form.
func (h *Handler) handleTestDestinationStruct(w http.ResponseWriter, r *http.Request) {
	var d BackupDestination
	if err := httputil.DecodeJSONBody(w, r, &d, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if err := h.service.TestDestinationStruct(r.Context(), d); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Destination reachable"})
}

// handleTestDestination probes a saved destination by id. An optional
// secretKey body field re-checks credentials before they are persisted.
func (h *Handler) handleTestDestination(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		SecretKey string `json:"secretKey"`
	}
	if r.ContentLength > 0 {
		if err := httputil.DecodeJSONBody(w, r, &body, 0); err != nil {
			httputil.WriteDecodeError(w, err)
			return
		}
	}
	if err := h.service.TestDestination(r.Context(), id, body.SecretKey); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Destination reachable"})
}

// ── System / Self-Backup Handlers ──

func (h *Handler) handleCreateSystemBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DestinationID string `json:"destinationId"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	// A cancelled HTTP request must not abort the backup mid-flight: the local
	// archive would be deleted and a possibly-uploaded remote copy orphaned.
	// Values are kept so db/drive layers preserve any propagated context.
	ctx := context.WithoutCancel(r.Context())
	snap, err := h.service.CreateSystemBackup(ctx, req.DestinationID)
	if err != nil {
		switch {
		case errors.Is(err, ErrBackupInProgress):
			httputil.WriteError(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrInconsistentDatabase):
			httputil.WriteError(w, http.StatusServiceUnavailable, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, snap)
}

func (h *Handler) handleListSystemBackups(w http.ResponseWriter, r *http.Request) {
	snaps, err := h.service.ListSystemBackups(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, snaps)
}

// handleVerifySystemBackup inspects one stored disaster recovery archive on
// request. Verification is read-only work but potentially seconds-long; the
// request context is detached so a closing browser tab never aborts the
// integrity probe halfway through.
func (h *Handler) handleVerifySystemBackup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := context.WithoutCancel(r.Context())
	report, err := h.service.VerifySystemBackup(ctx, id)
	if err != nil {
		if errors.Is(err, ErrSnapshotNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// A broken archive is still a successful verification: the report itself
	// carries the failure for the UI to render.
	httputil.WriteJSON(w, http.StatusOK, report)
}

func (h *Handler) handleGetSystemBackupSchedule(w http.ResponseWriter, r *http.Request) {
	sched, err := h.service.GetSystemBackupSchedule(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sched)
}

func (h *Handler) handleSaveSystemBackupSchedule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Cron           string `json:"cron"`
		RetentionCount int    `json:"retentionCount"`
		DestinationID  string `json:"destinationId"`
		Enabled        bool   `json:"enabled"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	sched, err := h.service.SaveSystemBackupSchedule(r.Context(), req.Cron, req.RetentionCount, req.DestinationID, req.Enabled)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, sched)
}

func (h *Handler) handleGetKeyStatus(w http.ResponseWriter, r *http.Request) {
	status := h.service.GetKeyStatus()
	httputil.WriteJSON(w, http.StatusOK, status)
}

func (h *Handler) handleGetRecoveryKeyStatus(w http.ResponseWriter, r *http.Request) {
	status := h.service.GetRecoveryKeyStatus(r.Context())
	httputil.WriteJSON(w, http.StatusOK, status)
}

func (h *Handler) handleGenerateRecoveryKey(w http.ResponseWriter, r *http.Request) {
	generated, err := h.service.GenerateRecoveryKey(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, generated)
}

func (h *Handler) handleDisableRecoveryKey(w http.ResponseWriter, r *http.Request) {
	if err := h.service.DisableRecoveryKey(r.Context()); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Backup recovery key disabled"})
}

func (h *Handler) handleTestDecryptBackupKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Secret string `json:"secret"`
	}
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if strings.TrimSpace(req.Secret) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "secret is required")
		return
	}
	res, err := h.service.TestDecryptBackupKey(r.Context(), id, req.Secret)
	if err != nil {
		if errors.Is(err, ErrSnapshotNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}
