package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/activity"
)

func (s *WorkloadService) ValidateQuadlet(ctx context.Context, content string, files map[string]string) (bool, string, error) {
	if len(files) == 0 {
		files = SplitQuadletUnits(content, "validation")
	}
	return ValidateQuadletFiles(files)
}

// PreviewQuadlet compiles the service's declarative configuration to unit files
// through the ONE shared generator and validates the result with the real
// `quadlet -dryrun`. Pod services render the pod plus one .container per
// attached child. The output is data only: nothing touches the systemd search
// path or the user manager.
func (s *WorkloadService) PreviewQuadlet(ctx context.Context, id string) (map[string]string, bool, string, error) {
	if s.deployer == nil {
		return nil, false, "", errors.New("deployer not initialized")
	}
	svc, err := s.GetService(ctx, id)
	if err != nil {
		return nil, false, "", err
	}
	if svc == nil {
		return nil, false, "", errors.New("service not found")
	}

	cleanName := QuadletUnitName(*svc)
	var content string
	if svc.Type == "pod" {
		content = buildPodQuadletBundle(
			*svc,
			PodNameForService(*svc),
			extractPodPorts(*svc),
			s.deployer.podMemberServices(ctx, *svc),
		)
	} else {
		content = s.deployer.prepareQuadletContent(ctx, *svc, cleanName)
	}
	if strings.TrimSpace(content) == "" {
		return nil, false, "", errors.New("service has no quadlet configuration to preview")
	}

	files := SplitQuadletUnits(content, cleanName)
	if len(files) == 0 {
		return nil, false, "", errors.New("quadlet configuration produced no unit files")
	}
	valid, dryrun, verr := ValidateQuadletFiles(files)
	return files, valid, dryrun, verr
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
	systemdDir := os.Getenv("QUADLET_DIR")
	if systemdDir == "" {
		if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
			systemdDir = filepath.Join(homeDir, ".config", "containers", "systemd")
		}
	}

	// 1. Discover all candidate systemd units and unit files
	var cands []string
	var filesToDelete []string
	if s.deployer != nil {
		cands, _, filesToDelete = s.deployer.findServiceUnitFilesAndCandidates(*svc)
	} else {
		cands = getQuadletCandidateUnitNames(*svc, cleanName)
	}

	// 2. Stop and disable all candidate systemd services
	if s.deployer != nil && s.deployer.hasUserManager() {
		for _, cand := range cands {
			_, _ = s.deployer.systemctlUser(ctx, "stop", cand)
			_, _ = s.deployer.systemctlUser(ctx, "kill", "--kill-who=all", "--signal=SIGKILL", cand)
			_, _ = s.deployer.systemctlUser(ctx, "disable", cand)
			_, _ = s.deployer.systemctlUser(ctx, "reset-failed", cand)
		}
	}

	// 3. Remove discovered quadlet unit files
	for _, fpath := range filesToDelete {
		_ = os.Remove(fpath)
	}
	if systemdDir != "" {
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.container", cleanName)))
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.pod", cleanName)))
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("pod_%s.pod", cleanName)))
		_ = os.Remove(filepath.Join(systemdDir, fmt.Sprintf("%s.container", svc.Name)))
		if svc.QuadletConfig != "" {
			units := SplitQuadletUnits(svc.QuadletConfig, cleanName)
			for fname := range units {
				_ = os.Remove(filepath.Join(systemdDir, fname))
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
		quadletDir := filepath.Join(s.deployer.dataDir, "quadlets")
		_ = os.Remove(filepath.Join(quadletDir, fmt.Sprintf("%s.container", cleanName)))
		_ = os.Remove(filepath.Join(quadletDir, fmt.Sprintf("%s.pod", cleanName)))
	}

	// 4. Reload daemon and reset failed (supports both native systemctl and D-Bus user bus)
	if s.deployer != nil && s.deployer.hasUserManager() {
		_, _ = s.deployer.systemctlUser(ctx, "daemon-reload")
		for _, cand := range cands {
			_, _ = s.deployer.systemctlUser(ctx, "reset-failed", cand)
		}
		_, _ = s.deployer.systemctlUser(ctx, "reset-failed")
	} else if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload").Run()
		for _, cand := range cands {
			_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", cand).Run()
		}
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed").Run()
	}

	// 4. Parse quadlet configuration to preserve image and ports
	if svc.QuadletConfig != "" {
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

	// 5. Restore origin workload anchor type
	targetType := "image"
	if svc.SourceType == "compose" || strings.TrimSpace(svc.ComposeYaml) != "" {
		targetType = "compose"
	} else if svc.SourceType == "kubernetes" || strings.TrimSpace(svc.K8sYaml) != "" {
		targetType = "kubernetes"
	} else if svc.SourceType == "pod" {
		targetType = "pod"
	} else if svc.SourceType == "git" || svc.SourceType == "dockerfile" || svc.GitRepo != "" {
		targetType = "application"
	} else if svc.SourceType == "image" {
		targetType = "image"
	}

	svc.Type = targetType
	if targetType == "pod" {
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

	// 5. Deploy container directly via Podman
	if s.deployer != nil {
		_, _ = s.deployer.DeployService(ctx, *svc, fmt.Sprintf("demote-%d", time.Now().Unix()))
		svc.Status = s.deployer.GetRuntimeStatus(ctx, *svc)
		_ = s.repo.Update(ctx, *svc)
	}

	if s.audit != nil {
		_ = s.audit.Record(ctx, "service.demote", "operator", svc.Name, "runtime", "127.0.0.1", "success")
	}
	activity.RecordActivity(ctx, "operator", "service.demote", "service", svc.ID, svc.ProjectID, svc.ID, "success",
		fmt.Sprintf("Service '%s' demoted from quadlet (type=%s)", svc.Name, svc.Type), "127.0.0.1")

	return svc, nil
}

// GroupIntoPod groups a service into a Podman pod.
