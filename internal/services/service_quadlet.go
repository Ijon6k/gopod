package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ijon6k/gopod/internal/activity"
	"github.com/ijon6k/gopod/internal/quadlet"
)

func (s *WorkloadService) ValidateQuadlet(ctx context.Context, content string, files map[string]string) (bool, string, error) {
	valid, out, _, err := s.ValidateQuadletWithMode(ctx, content, files)
	return valid, out, err
}

func (s *WorkloadService) ValidateQuadletWithMode(ctx context.Context, content string, files map[string]string) (bool, string, string, error) {
	if len(files) == 0 {
		files = SplitQuadletUnits(content, "validation")
	}
	return ValidateQuadletFilesWithMode(files)
}

// PreviewQuadlet compiles the service's declarative configuration to unit files
// through the ONE shared generator and validates the result with the real
// `quadlet -dryrun`. Pod services render the pod plus one .container per
// attached child. The output is data only: nothing touches the systemd search
// path or the user manager.
func (s *WorkloadService) PreviewQuadlet(ctx context.Context, id string) (map[string]string, bool, string, error) {
	files, valid, dryrun, _, verr := s.PreviewQuadletWithMode(ctx, id)
	return files, valid, dryrun, verr
}

func (s *WorkloadService) PreviewQuadletWithMode(ctx context.Context, id string) (map[string]string, bool, string, string, error) {
	if s.deployer == nil {
		return nil, false, "", "ast", errors.New("deployer not initialized")
	}
	svc, err := s.GetService(ctx, id)
	if err != nil {
		return nil, false, "", "ast", err
	}
	if svc == nil {
		return nil, false, "", "ast", errors.New("service not found")
	}

	cleanName := QuadletUnitName(*svc)
	var content string
	if svc.Type == "pod" {
		content = buildPodQuadletBundle(
			*svc,
			PodNameForService(*svc),
			extractPodPorts(*svc),
			s.deployer.PodMemberServices(ctx, *svc),
		)
	} else {
		content = s.deployer.PrepareQuadletContent(ctx, *svc, cleanName)
	}
	if strings.TrimSpace(content) == "" {
		return nil, false, "", "ast", errors.New("service has no quadlet configuration to preview")
	}

	files := SplitQuadletUnits(content, cleanName)
	if len(files) == 0 {
		return nil, false, "", "ast", errors.New("quadlet configuration produced no unit files")
	}
	valid, dryrun, mode, verr := ValidateQuadletFilesWithMode(files)
	return files, valid, dryrun, mode, verr
}

// GetQuadletStatus returns live systemd supervision properties for a service.
func (s *WorkloadService) GetQuadletStatus(ctx context.Context, id string) (*QuadletSupervisionDetail, error) {
	if s.deployer == nil {
		return nil, errors.New("deployer not initialized")
	}
	svc, err := s.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}
	detail := s.deployer.GetQuadletSupervisionDetail(ctx, *svc)
	return &detail, nil
}

// ControlQuadlet runs a native systemd user manager action ("start", "stop",
// "restart", or "daemon-reload") for a Quadlet service.
func (s *WorkloadService) ControlQuadlet(ctx context.Context, id, action string) (*QuadletSupervisionDetail, error) {
	if s.deployer == nil {
		return nil, errors.New("deployer not initialized")
	}
	svc, err := s.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}
	detail, err := s.deployer.ControlQuadletUnit(ctx, *svc, action)
	if err != nil {
		return &detail, err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "service.quadlet."+action, "operator", svc.Name, "runtime", "127.0.0.1", "success")
	}
	return &detail, nil
}

// DemoteQuadlet converts a Quadlet service back to a standalone container managed by Podman.
func (s *WorkloadService) DemoteQuadlet(ctx context.Context, id string) (*Service, error) {
	svc, err := s.GetService(ctx, id)
	if err != nil {
		return nil, err
	}
	if svc == nil {
		return nil, errors.New("service not found")
	}

	cleanName := QuadletUnitName(*svc)
	systemdDir := quadlet.Dir()

	// 1. Discover all candidate systemd units and unit files
	var cands []string
	var filesToDelete []string
	if s.deployer != nil {
		cands, _, filesToDelete = s.deployer.FindServiceUnitFilesAndCandidates(*svc)
	} else {
		cands = getQuadletCandidateUnitNames(*svc, cleanName)
	}

	// 2. Stop and disable all candidate systemd services
	if s.deployer != nil && s.deployer.HasUserManager() {
		for _, cand := range cands {
			_, _ = s.deployer.SystemctlUser(ctx, "stop", cand)
			_, _ = s.deployer.SystemctlUser(ctx, "kill", "--kill-who=all", "--signal=SIGKILL", cand)
			_, _ = s.deployer.SystemctlUser(ctx, "disable", cand)
			_, _ = s.deployer.SystemctlUser(ctx, "reset-failed", cand)
		}
	}

	// 3. Remove discovered quadlet unit files
	for _, fpath := range filesToDelete {
		_ = os.Remove(fpath)
	}
	if systemdDir != "" {
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.container", cleanName)))
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.pod", cleanName)))
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.env", cleanName)))
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("pod_%s.pod", cleanName)))
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.container", svc.Name)))
		if svc.QuadletConfig != "" {
			units := SplitQuadletUnits(svc.QuadletConfig, cleanName)
			for fname, uBody := range units {
				_ = os.Remove(filepath.Join(systemdDir, fname))
				for _, ef := range ParseQuadlet(uBody).EnvironmentFiles {
					if base := filepath.Base(strings.TrimSpace(ef)); strings.HasSuffix(base, ".env") {
						_ = os.Remove(filepath.Join(systemdDir, base))
					}
				}
			}
			parsed := ParseQuadlet(svc.QuadletConfig)
			if parsed.ContainerName != "" {
				_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.container", parsed.ContainerName)))
			}
			if parsed.Pod != "" {
				_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.pod", parsed.Pod)))
			}
		}
	}
	if s.deployer != nil {
		quadletDir := filepath.Join(s.deployer.DataDir(), "quadlets")
		_ = os.Remove(filepath.Join(quadletDir, fmt.Sprintf("%s.container", cleanName)))
		_ = os.Remove(filepath.Join(quadletDir, fmt.Sprintf("%s.pod", cleanName)))
		_ = os.Remove(filepath.Join(quadletDir, fmt.Sprintf("%s.env", cleanName)))
	}

	// 4. Reload daemon and reset failed (supports both native systemctl and D-Bus user bus)
	if s.deployer != nil && s.deployer.HasUserManager() {
		_, _ = s.deployer.SystemctlUser(ctx, "daemon-reload")
		for _, cand := range cands {
			_, _ = s.deployer.SystemctlUser(ctx, "reset-failed", cand)
		}
		_, _ = s.deployer.SystemctlUser(ctx, "reset-failed")
	} else if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload").Run()
		for _, cand := range cands {
			_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", cand).Run()
		}
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed").Run()
	}

	// 5. Restore origin workload anchor type losslessly (preserving database,
	// Git-backed compose via ComposePath, kubernetes, pod, application, and image)
	targetType := "image"
	if svc.Type == "database" || svc.SourceType == "database" {
		targetType = "database"
	} else if svc.SourceType == "compose" || strings.TrimSpace(svc.ComposeYaml) != "" || strings.TrimSpace(svc.ComposePath) != "" {
		targetType = "compose"
	} else if svc.SourceType == "kubernetes" || strings.TrimSpace(svc.K8sYaml) != "" {
		targetType = "kubernetes"
	} else if svc.SourceType == "pod" || svc.Type == "pod" {
		targetType = "pod"
	} else if svc.SourceType == "git" || svc.SourceType == "dockerfile" || strings.TrimSpace(svc.GitRepo) != "" {
		targetType = "application"
	} else if svc.SourceType == "image" {
		targetType = "image"
	}

	// Only extract image/port overrides from QuadletConfig when demoting back
	// to a standalone image workload; database/compose/git/pod retain their own config.
	if targetType == "image" && svc.QuadletConfig != "" {
		parsed := ParseQuadlet(svc.QuadletConfig)
		if parsed.Image != "" && ValidateContainerImage(parsed.Image) == nil {
			svc.Image = parsed.Image
		}
		if parsed.Port > 0 {
			svc.Port = parsed.Port
		}
		if parsed.HostPort > 0 {
			svc.HostPort = parsed.HostPort
		}
		if len(parsed.Env) > 0 && len(svc.EnvVars) == 0 {
			for k, v := range parsed.Env {
				svc.EnvVars = append(svc.EnvVars, EnvVar{Key: k, Value: v})
			}
		}
	}

	svc.Type = targetType
	if targetType == "pod" || svc.InPod {
		svc.RuntimeTarget = "pod"
		svc.InPod = true
	} else {
		svc.RuntimeTarget = "standalone"
		svc.InPod = false
	}
	svc.QuadletConfig = ""

	if err := s.repo.Update(ctx, *svc); err != nil {
		return nil, err
	}

	// 6. Run post-demote deployment in a monitored way so errors are surfaced
	// cleanly in deployment history instead of being silently discarded.
	if s.deployer != nil {
		if _, depErr := s.Deploy(ctx, svc.ID, "demote-quadlet"); depErr != nil {
			// Still return updated service metadata if demote persisted, but record the error
			svc.Status = s.deployer.GetRuntimeStatus(ctx, *svc)
			_ = s.repo.Update(ctx, *svc)
			activity.RecordActivity(ctx, "operator", "service.demote", "service", svc.ID, svc.ProjectID, svc.ID, "warning",
				fmt.Sprintf("Service '%s' demoted from quadlet (type=%s), redeploy reported: %v", svc.Name, svc.Type, depErr), "127.0.0.1")
			return svc, nil
		}
		if refreshed, gErr := s.GetService(ctx, svc.ID); gErr == nil && refreshed != nil {
			svc = refreshed
		}
	}

	if s.audit != nil {
		_ = s.audit.Record(ctx, "service.demote", "operator", svc.Name, "runtime", "127.0.0.1", "success")
	}
	activity.RecordActivity(ctx, "operator", "service.demote", "service", svc.ID, svc.ProjectID, svc.ID, "success",
		fmt.Sprintf("Service '%s' demoted from quadlet (type=%s)", svc.Name, svc.Type), "127.0.0.1")

	return svc, nil
}

// GroupIntoPod groups a service into a Podman pod.
