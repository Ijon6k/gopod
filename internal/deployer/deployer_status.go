package deployer

import (
	"context"
	"os/exec"
	"strings"

	"github.com/ijon6k/gopod/internal/podman"
)

// GetRuntimeStatus queries real-time status of the workload from Podman or systemd.
func (d *Deployer) GetRuntimeStatus(ctx context.Context, s Service) string {
	unitName := QuadletUnitName(s)

	// 1. Quadlet Unit via systemd (binary or D-Bus user bus)
	if s.Type == "quadlet" || s.RuntimeTarget == "quadlet" || strings.TrimSpace(s.QuadletConfig) != "" {
		if d.hasUserManager() {
			candidates := getQuadletCandidateUnitNames(s, unitName)
			units := d.querySystemdUnits(ctx, candidates...)
			for _, cand := range candidates {
				if st, ok := units[cand]; ok && st.LoadState == "loaded" {
					return evalSystemdState(st)
				}
			}
		}
	}

	// 2. Podman Containers — label-only matching: unlabeled containers
	// belong to other tools/users and are never counted.
	if d.podmanClient != nil {
		containers, err := d.podmanClient.GetContainers(ctx)
		if err == nil {
			var matched []podman.ContainerItem
			for _, c := range containers {
				if containerOwnedBy(c, s) {
					matched = append(matched, c)
				}
			}

			if len(matched) > 0 {
				runningCount := 0
				healthyExitCount := 0
				for _, m := range matched {
					st := strings.ToLower(m.State)
					rawSt := strings.ToLower(m.Status)
					if st == "running" || strings.HasPrefix(rawSt, "up") {
						runningCount++
					} else if s.Type == "compose" && (st == "exited" || st == "stopped") && strings.HasPrefix(rawSt, "exited (0)") {
						healthyExitCount++
					}
				}

				expected := 1
				if s.Type == "compose" {
					if count := CountComposeServices(s.ComposeYaml); count > 0 {
						expected = count
					} else if len(matched) > 1 {
						expected = len(matched)
					}
				} else if len(matched) > 1 {
					expected = len(matched)
				}

				if runningCount == 0 {
					return "stopped"
				}
				if runningCount+healthyExitCount < expected {
					return "degraded"
				}
				return "running"
			}
		}

		// 3. Podman Pods (only for pod services/targets; member failures must not inherit pod running state)
		if s.Type == "pod" || s.RuntimeTarget == "pod" {
			pods, err := d.podmanClient.GetPods(ctx)
			if err == nil {
				canonicalPod := PodNameForService(s)
				for _, p := range pods {
					if !podOwnedBy(p, s) && p.Name != canonicalPod && !podLegacyCandidateOwned(p, s) {
						continue
					}
					pSt := strings.ToLower(p.Status)
					if pSt == "degraded" {
						return "degraded"
					}
					if pSt == "running" {
						return "running"
					}
					return "stopped"
				}
			}
		}
	}

	// 4. No systemd manager reachable and no matching container running:
	// report stopped, never "ready". A compiled unit file alone supervises
	// nothing; claiming ready while the port is dead is misinformation.
	if s.Type == "quadlet" || s.RuntimeTarget == "quadlet" || strings.TrimSpace(s.QuadletConfig) != "" {
		if _, err := exec.LookPath("systemctl"); err != nil {
			return "stopped"
		}
	}

	if s.Status == "deploying" || s.Status == "building" {
		return s.Status
	}
	return "stopped"
}

// BatchRuntimeStatus queries real-time status of multiple workloads in a single pass.
func (d *Deployer) BatchRuntimeStatus(ctx context.Context, svcs []Service) map[string]string {
	result := make(map[string]string)
	if len(svcs) == 0 {
		return result
	}

	var containers []podman.ContainerItem
	var pods []podman.PodItem
	if d.podmanClient != nil {
		containers, _ = d.podmanClient.GetContainers(ctx)
		pods, _ = d.podmanClient.GetPods(ctx)
	}

	hasUserManager := d.hasUserManager()

	var allUnitCandidates []string
	serviceCandMap := make(map[string][]string)
	if hasUserManager {
		for _, s := range svcs {
			if s.Type == "quadlet" || s.RuntimeTarget == "quadlet" || strings.TrimSpace(s.QuadletConfig) != "" {
				uName := QuadletUnitName(s)
				cands := getQuadletCandidateUnitNames(s, uName)
				serviceCandMap[s.ID] = cands
				allUnitCandidates = append(allUnitCandidates, cands...)
			}
		}
	}

	var systemdUnitMap map[string]SystemdUnitState
	if len(allUnitCandidates) > 0 {
		systemdUnitMap = d.querySystemdUnits(ctx, allUnitCandidates...)
	}

	for _, s := range svcs {
		// 1. Quadlet Unit (fall through to Podman container/pod inspection when
		// systemd user manager is absent or no unit is loaded)
		if cands, ok := serviceCandMap[s.ID]; ok && len(systemdUnitMap) > 0 {
			matched := false
			for _, cand := range cands {
				if st, exists := systemdUnitMap[cand]; exists && st.LoadState == "loaded" {
					result[s.ID] = evalSystemdState(st)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}

		// 2. Match Containers — label-only matching: unlabeled
		// containers are never counted.
		matchedCount := 0
		runningCount := 0
		healthyExitCount := 0
		for _, c := range containers {
			if !containerOwnedBy(c, s) {
				continue
			}
			matchedCount++
			st := strings.ToLower(c.State)
			rawSt := strings.ToLower(c.Status)
			if st == "running" || strings.HasPrefix(rawSt, "up") {
				runningCount++
			} else if s.Type == "compose" && (st == "exited" || st == "stopped") && strings.HasPrefix(rawSt, "exited (0)") {
				healthyExitCount++
			}
		}

		if matchedCount > 0 {
			expected := 1
			if s.Type == "compose" {
				if count := CountComposeServices(s.ComposeYaml); count > 0 {
					expected = count
				} else if matchedCount > 1 {
					expected = matchedCount
				}
			} else if matchedCount > 1 {
				expected = matchedCount
			}

			if runningCount == 0 {
				result[s.ID] = "stopped"
			} else if runningCount+healthyExitCount < expected {
				result[s.ID] = "degraded"
			} else {
				result[s.ID] = "running"
			}
			continue
		}

		// 3. Match Pods (only for pod services/targets; member failures must not inherit pod running state)
		podMatched := false
		podStatus := ""
		if s.Type == "pod" || s.RuntimeTarget == "pod" {
			canonicalPod := PodNameForService(s)
			for _, p := range pods {
				if !podOwnedBy(p, s) && p.Name != canonicalPod && !podLegacyCandidateOwned(p, s) {
					continue
				}
				podMatched = true
				pSt := strings.ToLower(p.Status)
				switch pSt {
				case "degraded":
					podStatus = "degraded"
				case "running":
					podStatus = "running"
				default:
					podStatus = "stopped"
				}
				break
			}
		}
		if podMatched {
			result[s.ID] = podStatus
			continue
		}

		if s.Status == "deploying" || s.Status == "building" {
			result[s.ID] = s.Status
			continue
		}

		result[s.ID] = "stopped"
	}

	return result
}
