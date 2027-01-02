package runtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/pkg/httputil"
)

// Handler handles container runtime, host telemetry, and resource management.
type Handler struct {
	service       *Service
	middleware    *auth.Middleware
	ticketManager *TerminalTicketManager
	// ticketLimiter caps terminal ticket issuance per client IP. Tickets are
	// single-use and short-lived, so a flood of requests would otherwise just
	// churn ticket state (memory + CPU) and bloat audit logs.
	ticketLimiter *ipWindowLimiter
	activeStreams atomic.Int32
	bootID        string
}

// NewHandler creates a new runtime domain handler.
func NewHandler(service *Service, mw *auth.Middleware) *Handler {
	var b [8]byte
	bootID := ""
	if _, err := rand.Read(b[:]); err == nil {
		bootID = hex.EncodeToString(b[:])
	} else {
		bootID = fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return &Handler{
		service:       service,
		middleware:    mw,
		ticketManager: NewTerminalTicketManager(30 * time.Second),
		// 20 ticket issuances per minute per IP: far above normal interactive
		// use (one per terminal open), low enough to make bulk abuse futile.
		ticketLimiter: newIPWindowLimiter(20, time.Minute),
		bootID:        bootID,
	}
}

// RegisterRoutes registers runtime endpoints on the mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	// Public health check
	mux.HandleFunc("GET /api/health", h.handleHealth)

	// Protected host & container telemetry
	mux.HandleFunc("GET /api/system", h.middleware.RequireAuth(h.handleSystem))
	mux.HandleFunc("GET /api/system/metrics/history", h.middleware.RequirePermission(auth.PermissionViewMonitoring, h.handleSystemMetricsHistory))
	mux.HandleFunc("GET /api/services/{id}/metrics/history", h.middleware.RequirePermission(auth.PermissionViewMonitoring, h.handleServiceMetricsHistory))
	mux.HandleFunc("GET /api/stats", h.middleware.RequireAuth(h.handleStats))
	mux.HandleFunc("GET /api/containers", h.middleware.RequireAuth(h.handleContainers))
	// EventSource cannot set an Authorization header; the query-token fallback
	// is scoped to exactly this SSE route.
	mux.HandleFunc("GET /api/stats/stream", h.middleware.RequireAuthAllowQuery(h.handleStream))

	// Host container & pod lifecycle actions (requires canControlRuntime or admin)
	mux.HandleFunc("POST /api/containers/{id}/start", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleContainerStart))
	mux.HandleFunc("POST /api/containers/{id}/stop", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleContainerStop))
	mux.HandleFunc("POST /api/containers/{id}/restart", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleContainerRestart))
	mux.HandleFunc("DELETE /api/containers/{id}", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleContainerDelete))
	mux.HandleFunc("POST /api/containers/prune", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePruneContainers))
	mux.HandleFunc("GET /api/containers/{id}/logs", h.middleware.RequireAuth(h.handleContainerLogs))
	mux.HandleFunc("POST /api/containers/{id}/terminal-ticket", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleContainerTerminalTicket))
	mux.HandleFunc("GET /api/containers/{id}/exec", h.handleContainerExec) // auth & PermissionControlRuntime handled inside WebSocket upgrade

	// Podman host resources (pods/volumes are project-filtered for non-admins;
	// global images, networks, and host disk usage are strictly admin-only)
	mux.HandleFunc("GET /api/pods", h.middleware.RequirePermission(auth.PermissionAccessRuntime, h.handleListPods))
	mux.HandleFunc("POST /api/pods", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleCreatePod))
	mux.HandleFunc("POST /api/pods/{id}/start", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePodStart))
	mux.HandleFunc("POST /api/pods/{id}/stop", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePodStop))
	mux.HandleFunc("POST /api/pods/{id}/restart", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePodRestart))
	mux.HandleFunc("DELETE /api/pods/{id}", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePodDelete))
	mux.HandleFunc("GET /api/images", h.middleware.RequireAdmin(h.handleListImages))
	mux.HandleFunc("POST /api/images/prune", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePruneImages))
	mux.HandleFunc("DELETE /api/images/{id}", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleImageRemove))
	mux.HandleFunc("GET /api/volumes", h.middleware.RequirePermission(auth.PermissionAccessRuntime, h.handleListVolumes))
	mux.HandleFunc("POST /api/volumes/prune", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePruneVolumes))
	mux.HandleFunc("DELETE /api/volumes/{name}", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleVolumeDelete))
	mux.HandleFunc("GET /api/networks", h.middleware.RequireAdmin(h.handleListNetworks))
	mux.HandleFunc("POST /api/networks", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleNetworkCreate))
	mux.HandleFunc("POST /api/networks/{name}/connect", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleNetworkConnect))
	mux.HandleFunc("POST /api/networks/{name}/disconnect", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleNetworkDisconnect))
	mux.HandleFunc("DELETE /api/networks/{name}", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handleNetworkRemove))
	mux.HandleFunc("POST /api/system/prune", h.middleware.RequirePermission(auth.PermissionControlRuntime, h.handlePruneSystem))
	mux.HandleFunc("GET /api/system/df", h.middleware.RequireAdmin(h.handleGetDiskUsage))

	// Protected Quadlet systemd resources (host systemd unit access admin-only)
	mux.HandleFunc("GET /api/quadlets", h.middleware.RequireAdmin(h.handleListQuadlets))
	mux.HandleFunc("POST /api/quadlets/{name}/start", h.middleware.RequireAdmin(h.handleQuadletStart))
	mux.HandleFunc("POST /api/quadlets/{name}/stop", h.middleware.RequireAdmin(h.handleQuadletStop))
	mux.HandleFunc("POST /api/quadlets/{name}/restart", h.middleware.RequireAdmin(h.handleQuadletRestart))
	mux.HandleFunc("POST /api/quadlets/reload", h.middleware.RequireAdmin(h.handleQuadletReload))
	mux.HandleFunc("GET /api/quadlets/{name}/content", h.middleware.RequireAdmin(h.handleQuadletContent))
	mux.HandleFunc("DELETE /api/quadlets/{name}", h.middleware.RequireAdmin(h.handleQuadletDelete))
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	// Liveness is unconditional (this process answered). Podman socket
	// reachability is reported separately so a wedged engine is visible to
	// monitors instead of hiding behind a green "healthy" (the old endpoint
	// hardcoded success and probed nothing).
	socketOK := h.service.PingSocket()
	status := "healthy"
	if !socketOK {
		status = "degraded"
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"status":           status,
		"timestamp":        time.Now().UTC().Format(time.RFC3339),
		"socket":           h.service.SocketPath(),
		"podman_socket_ok": socketOK,
		"bootId":           h.bootID,
	})
}

func (h *Handler) handleSystem(w http.ResponseWriter, r *http.Request) {
	info, err := h.service.GetSystemInfo(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, info)
}

func isControlPlaneName(name string) bool {
	clean := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "/"))
	switch clean {
	case "gopod", "gopod-caddy", "gopod-buildkit", "gopod-dev", "gopod-caddy-dev", "pod_gopod":
		return true
	default:
		return false
	}
}

func (h *Handler) canAccessContainerLabelsScoped(r *http.Request, labels map[string]string) bool {
	if h.middleware == nil || h.middleware.IsAdmin(r) {
		return true
	}
	if len(labels) == 0 {
		return false
	}
	projID := strings.TrimSpace(labels["io.gopod.project"])
	svcID := strings.TrimSpace(labels["io.gopod.service"])
	if svcID == "" {
		svcID = strings.TrimSpace(labels["com.docker.compose.project"])
	}
	if svcID == "" {
		svcID = strings.TrimSpace(labels["io.podman.compose.project"])
	}
	if projID == "" && svcID != "" && h.service != nil {
		if resolvedProj, ok := h.service.ResolveServiceProject(r.Context(), svcID); ok {
			projID = resolvedProj
		}
	}
	if projID == "" || projID == "system" {
		return false
	}
	return h.middleware.CanAccessService(r, projID, svcID)
}

func isControlPlaneContainer(names []string) bool {
	for _, n := range names {
		if isControlPlaneName(n) {
			return true
		}
	}
	return false
}

func (h *Handler) ensureContainerMutationAccess(w http.ResponseWriter, r *http.Request, id string, allowServiceID bool) bool {
	if h.middleware == nil || h.middleware.IsAdmin(r) {
		return true
	}
	if isControlPlaneName(id) {
		httputil.WriteError(w, http.StatusForbidden, "Control-plane container access requires administrator privileges")
		return false
	}
	if h.service == nil || h.service.Client() == nil {
		httputil.WriteError(w, http.StatusForbidden, "Access to container denied")
		return false
	}
	if containers, err := h.service.GetContainers(r.Context()); err == nil {
		for _, c := range containers {
			matched := c.ID == id || (len(id) >= 12 && (strings.HasPrefix(c.ID, id) || strings.HasPrefix(id, c.ID)))
			for _, n := range c.Names {
				cleanName := strings.TrimPrefix(n, "/")
				if n == id || cleanName == id {
					matched = true
				}
			}
			if !matched {
				continue
			}
			for _, n := range c.Names {
				if isControlPlaneName(n) {
					httputil.WriteError(w, http.StatusForbidden, "Control-plane container access requires administrator privileges")
					return false
				}
			}
			if !h.canAccessContainerLabelsScoped(r, c.Labels) {
				httputil.WriteError(w, http.StatusForbidden, "Access to container denied")
				return false
			}
			return true
		}
	}
	st, err := h.service.InspectContainerState(r.Context(), id)
	if err == nil && st != nil {
		if !h.canAccessContainerLabelsScoped(r, st.Labels) {
			httputil.WriteError(w, http.StatusForbidden, "Access to container denied")
			return false
		}
		return true
	}
	if allowServiceID && h.service != nil {
		if projID, ok := h.service.ResolveServiceProject(r.Context(), id); ok && h.middleware.CanAccessService(r, projID, id) {
			return true
		}
	}
	httputil.WriteError(w, http.StatusForbidden, "Access to container denied")
	return false
}

func (h *Handler) ensurePodMutationAccess(w http.ResponseWriter, r *http.Request, id string) bool {
	if h.middleware == nil || h.middleware.IsAdmin(r) {
		return true
	}
	if isControlPlaneName(id) {
		httputil.WriteError(w, http.StatusForbidden, "Control-plane pod access requires administrator privileges")
		return false
	}
	if h.service == nil || h.service.Client() == nil {
		httputil.WriteError(w, http.StatusForbidden, "Access to pod denied")
		return false
	}
	pods, err := h.service.GetPods(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusForbidden, "Access to pod denied")
		return false
	}
	for _, p := range pods {
		if p.ID == id || p.Name == id || (len(id) >= 12 && (strings.HasPrefix(p.ID, id) || strings.HasPrefix(id, p.ID))) {
			if isControlPlaneName(p.Name) || !h.canAccessContainerLabelsScoped(r, p.Labels) {
				httputil.WriteError(w, http.StatusForbidden, "Access to pod denied")
				return false
			}
			return true
		}
	}
	httputil.WriteError(w, http.StatusForbidden, "Access to pod denied")
	return false
}

func (h *Handler) filterStatsForCaller(r *http.Request, stats []podman.ContainerStat) []podman.ContainerStat {
	if h.middleware == nil || h.middleware.IsAdmin(r) {
		return stats
	}
	containers, err := h.service.GetContainers(r.Context())
	if err != nil {
		return []podman.ContainerStat{}
	}
	allowedIDs := make(map[string]bool)
	for _, c := range containers {
		if isControlPlaneContainer(c.Names) {
			continue
		}
		if h.canAccessContainerLabelsScoped(r, c.Labels) {
			allowedIDs[c.ID] = true
			for _, name := range c.Names {
				allowedIDs[name] = true
				allowedIDs[strings.TrimPrefix(name, "/")] = true
			}
		}
	}
	out := make([]podman.ContainerStat, 0, len(stats))
	for _, st := range stats {
		if allowedIDs[st.ID] || allowedIDs[st.Name] {
			out = append(out, st)
		}
	}
	return out
}

func (h *Handler) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.service.GetContainerStats(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats = h.filterStatsForCaller(r, stats)
	httputil.WriteJSON(w, http.StatusOK, stats)
}

func (h *Handler) handleContainers(w http.ResponseWriter, r *http.Request) {
	containers, err := h.service.GetContainers(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.middleware != nil && !h.middleware.IsAdmin(r) {
		filtered := make([]podman.ContainerItem, 0, len(containers))
		for _, c := range containers {
			if isControlPlaneContainer(c.Names) {
				continue
			}
			if h.canAccessContainerLabelsScoped(r, c.Labels) {
				filtered = append(filtered, c)
			}
		}
		containers = filtered
	}
	httputil.WriteJSON(w, http.StatusOK, containers)
}

func (h *Handler) handleContainerLifecycle(w http.ResponseWriter, r *http.Request, action string, run func(context.Context, string) error) {
	id := r.PathValue("id")
	if !h.ensureContainerMutationAccess(w, r, id, false) {
		return
	}
	if err := run(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Container " + action})
}

func (h *Handler) handleContainerStart(w http.ResponseWriter, r *http.Request) {
	h.handleContainerLifecycle(w, r, "started", h.service.StartContainer)
}

func (h *Handler) handleContainerStop(w http.ResponseWriter, r *http.Request) {
	h.handleContainerLifecycle(w, r, "stopped", h.service.StopContainer)
}

func (h *Handler) handleContainerRestart(w http.ResponseWriter, r *http.Request) {
	h.handleContainerLifecycle(w, r, "restarted", h.service.RestartContainer)
}

func (h *Handler) handleContainerDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensureContainerMutationAccess(w, r, id, false) {
		return
	}
	force := r.URL.Query().Get("force") == "true"
	if err := h.service.DeleteContainer(r.Context(), id, force); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Container removed"})
}

func (h *Handler) handlePruneContainers(w http.ResponseWriter, r *http.Request) {
	if err := h.service.PruneContainers(r.Context()); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Containers pruned successfully"})
}

// maxContainerLogTail caps a client-requested tail count. Without an upper
// bound `?tail=100000000` is fed straight into the libpod logs endpoint, and
// the response is fully buffered in memory (io.ReadAll): a single request
// against a chatty container can spike RSS by the container's whole output.
const maxContainerLogTail = 10000

func (h *Handler) handleContainerLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.middleware != nil && !h.middleware.IsAdmin(r) && isControlPlaneName(id) {
		httputil.WriteError(w, http.StatusForbidden, "Access to control-plane container logs denied")
		return
	}
	if h.middleware != nil && !h.middleware.IsAdmin(r) {
		st, inspectErr := h.service.InspectContainerState(r.Context(), id)
		if inspectErr != nil {
			if errors.Is(inspectErr, podman.ErrNotFound) {
				httputil.WriteError(w, http.StatusNotFound, "Container not found")
				return
			}
			httputil.WriteError(w, http.StatusForbidden, "Access to container logs denied")
			return
		}
		if st == nil || !h.canAccessContainerLabelsScoped(r, st.Labels) {
			httputil.WriteError(w, http.StatusForbidden, "Access to container logs denied")
			return
		}
	}
	tail := 100
	if tStr := r.URL.Query().Get("tail"); tStr != "" {
		if t, err := strconv.Atoi(tStr); err == nil && t > 0 {
			tail = t
		}
	}
	if tail > maxContainerLogTail {
		tail = maxContainerLogTail
	}
	timestamps := r.URL.Query().Get("timestamps") == "true"
	logs, err := h.service.GetContainerLogsWithOptions(r.Context(), id, tail, timestamps)
	if err != nil {
		// A vanished container is expected between list and fetch (it may
		// have just exited and been removed); surface it as a clean 404
		// instead of a red 500.
		if errors.Is(err, podman.ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, "Container not found (it may have just exited and been removed)")
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"logs": logs})
}

func (h *Handler) handleListPods(w http.ResponseWriter, r *http.Request) {
	pods, err := h.service.GetPods(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.middleware != nil && !h.middleware.IsAdmin(r) {
		filtered := make([]podman.PodItem, 0, len(pods))
		for _, p := range pods {
			if isControlPlaneName(p.Name) || !h.canAccessContainerLabelsScoped(r, p.Labels) {
				continue
			}
			filtered = append(filtered, p)
		}
		pods = filtered
	}
	httputil.WriteJSON(w, http.StatusOK, pods)
}

type createPodRequest struct {
	Name    string            `json:"name"`
	Ports   []string          `json:"ports"`
	Network string            `json:"network"`
	Labels  map[string]string `json:"labels"`
}

func (h *Handler) handleCreatePod(w http.ResponseWriter, r *http.Request) {
	var req createPodRequest
	if err := httputil.DecodeJSONBody(w, r, &req, 0); err != nil {
		httputil.WriteDecodeError(w, err)
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "Pod name is required")
		return
	}
	id, err := h.service.CreatePod(r.Context(), req.Name, req.Ports, req.Network, req.Labels)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]string{"id": id, "name": req.Name})
}

func (h *Handler) handlePodLifecycle(w http.ResponseWriter, r *http.Request, action string, run func(context.Context, string) error) {
	id := r.PathValue("id")
	if !h.ensurePodMutationAccess(w, r, id) {
		return
	}
	if err := run(r.Context(), id); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": action, "id": id})
}

func (h *Handler) handlePodStart(w http.ResponseWriter, r *http.Request) {
	h.handlePodLifecycle(w, r, "started", h.service.StartPod)
}

func (h *Handler) handlePodStop(w http.ResponseWriter, r *http.Request) {
	h.handlePodLifecycle(w, r, "stopped", h.service.StopPod)
}

func (h *Handler) handlePodRestart(w http.ResponseWriter, r *http.Request) {
	h.handlePodLifecycle(w, r, "restarted", h.service.RestartPod)
}

func (h *Handler) handlePodDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !h.ensurePodMutationAccess(w, r, id) {
		return
	}
	force := r.URL.Query().Get("force") == "true"
	if err := h.service.DeletePod(r.Context(), id, force); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": id})
}

func (h *Handler) handleListImages(w http.ResponseWriter, r *http.Request) {
	images, err := h.service.GetImages(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, images)
}

func (h *Handler) handlePruneImages(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") == "true"
	if err := h.service.PruneImages(r.Context(), all); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Images pruned successfully"})
}

func (h *Handler) handleListVolumes(w http.ResponseWriter, r *http.Request) {
	volumes, err := h.service.GetVolumes(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if h.middleware != nil && !h.middleware.IsAdmin(r) {
		filtered := make([]podman.VolumeItem, 0, len(volumes))
		for _, v := range volumes {
			if !h.canAccessContainerLabelsScoped(r, v.Labels) {
				continue
			}
			filtered = append(filtered, v)
		}
		volumes = filtered
	}
	httputil.WriteJSON(w, http.StatusOK, volumes)
}

func (h *Handler) handlePruneVolumes(w http.ResponseWriter, r *http.Request) {
	if err := h.service.PruneVolumes(r.Context()); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Volumes pruned successfully"})
}

func (h *Handler) handleListNetworks(w http.ResponseWriter, r *http.Request) {
	networks, err := h.service.GetNetworks(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, networks)
}

func (h *Handler) handleImageRemove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	force := r.URL.Query().Get("force") == "true"
	if err := h.service.RemoveImage(r.Context(), id, force); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Image removed", "id": id})
}

func (h *Handler) handleVolumeDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := h.service.DeleteVolume(r.Context(), name, false); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Volume removed", "name": name})
}

func (h *Handler) handleNetworkRemove(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := h.service.RemoveNetwork(r.Context(), name); err != nil {
		if errors.Is(err, ErrManagedNetwork) {
			httputil.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Network removed", "name": name})
}

func (h *Handler) handleNetworkCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Internal bool   `json:"internal"`
		Subnet   string `json:"subnet"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if err := h.service.CreateNetwork(r.Context(), req.Name, req.Internal, req.Subnet); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"message": "Network created", "name": req.Name})
}

func (h *Handler) handleNetworkConnect(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req struct {
		Container string `json:"container"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if err := h.service.ConnectNetwork(r.Context(), name, req.Container); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"message": "Container connected", "network": name, "container": req.Container})
}

func (h *Handler) handleNetworkDisconnect(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req struct {
		Container string `json:"container"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if err := h.service.DisconnectNetwork(r.Context(), name, req.Container); err != nil {
		if errors.Is(err, ErrManagedNetwork) {
			httputil.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"message": "Container disconnected", "network": name, "container": req.Container})
}

func (h *Handler) handlePruneSystem(w http.ResponseWriter, r *http.Request) {
	if err := h.service.PruneSystem(r.Context()); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "System pruned successfully"})
}

func (h *Handler) handleGetDiskUsage(w http.ResponseWriter, r *http.Request) {
	df, err := h.service.GetDiskUsage(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, df)
}

func (h *Handler) handleSystemMetricsHistory(w http.ResponseWriter, r *http.Request) {
	rangeStr := r.URL.Query().Get("range")
	samples, err := h.service.QueryMetricsHistory(r.Context(), "host", "host", rangeStr)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, samples)
}

func (h *Handler) handleServiceMetricsHistory(w http.ResponseWriter, r *http.Request) {
	serviceID := r.PathValue("id")
	if strings.TrimSpace(serviceID) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service id is required")
		return
	}
	if h.middleware != nil {
		projID, ok := h.service.ResolveServiceProject(r.Context(), serviceID)
		if !ok {
			httputil.WriteError(w, http.StatusNotFound, "Service not found")
			return
		}
		if !h.middleware.CanAccessService(r, projID, serviceID) {
			httputil.WriteError(w, http.StatusForbidden, "Access to service metrics denied")
			return
		}
	}
	rangeStr := r.URL.Query().Get("range")
	samples, err := h.service.QueryMetricsHistory(r.Context(), "service", serviceID, rangeStr)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, samples)
}

// ── Quadlet Handlers ──

func (h *Handler) handleListQuadlets(w http.ResponseWriter, r *http.Request) {
	quadlets, err := h.service.ListQuadlets(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, quadlets)
}

func (h *Handler) handleQuadletLifecycle(w http.ResponseWriter, r *http.Request, action string, run func(context.Context, string) error) {
	if err := run(r.Context(), r.PathValue("name")); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Quadlet " + action + " successfully"})
}

func (h *Handler) handleQuadletStart(w http.ResponseWriter, r *http.Request) {
	h.handleQuadletLifecycle(w, r, "started", h.service.StartQuadlet)
}

func (h *Handler) handleQuadletStop(w http.ResponseWriter, r *http.Request) {
	h.handleQuadletLifecycle(w, r, "stopped", h.service.StopQuadlet)
}

func (h *Handler) handleQuadletRestart(w http.ResponseWriter, r *http.Request) {
	h.handleQuadletLifecycle(w, r, "restarted", h.service.RestartQuadlet)
}

func (h *Handler) handleQuadletReload(w http.ResponseWriter, r *http.Request) {
	if err := h.service.ReloadQuadlets(r.Context()); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Systemd user daemon reloaded"})
}

func (h *Handler) handleQuadletContent(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	content, err := h.service.GetQuadletContent(name)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"name": name, "content": content})
}

func (h *Handler) handleQuadletDelete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "quadlet unit name is required")
		return
	}
	if err := h.service.DeleteQuadlet(r.Context(), name); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message": "Quadlet unit removed successfully"})
}
