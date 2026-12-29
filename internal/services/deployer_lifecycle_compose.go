package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (d *Deployer) isComposeWorkload(s Service) bool {
	return s.Type == "compose" || (s.Type != "quadlet" && strings.TrimSpace(s.ComposeYaml) != "")
}

func (d *Deployer) resolveComposeRuntimeFile(s Service, projectName string) (string, bool) {
	composeDir := filepath.Join(d.dataDir, "compose", s.ProjectID, projectName)
	if isGitCompose(s) {
		relPath, err := validateComposeRelPath(s.ComposePath)
		if err == nil {
			gitRuntimeFile := filepath.Join(composeDir, "code", filepath.Dir(relPath), ".gopod.compose.yml")
			if abs, err2 := filepath.Abs(gitRuntimeFile); err2 == nil {
				gitRuntimeFile = abs
			}
			if _, statErr := os.Stat(gitRuntimeFile); statErr == nil {
				return gitRuntimeFile, true
			}
		}
	}

	composeFile := filepath.Join(composeDir, "docker-compose.yml")
	if abs, err := filepath.Abs(composeFile); err == nil {
		composeFile = abs
	}
	if _, err := os.Stat(composeFile); err == nil {
		return composeFile, true
	}

	legacyFile := filepath.Join(d.dataDir, "compose", s.ProjectID, s.Name, "docker-compose.yml")
	if _, err := os.Stat(legacyFile); err == nil {
		return legacyFile, true
	}
	return composeFile, false
}

func (d *Deployer) startComposeService(ctx context.Context, s Service) error {
	projectName := s.ID
	if projectName == "" {
		projectName = SanitizeQuadletSlug(s.Name)
	}

	composeFile, found := d.resolveComposeRuntimeFile(s, projectName)
	if !found {
		_, err := d.DeployService(ctx, s, fmt.Sprintf("start-%d", time.Now().Unix()))
		return err
	}

	runner := "podman-compose"
	usePod := s.InPod || s.RuntimeTarget == "pod"
	podVal := "false"
	if usePod {
		podVal = "true"
	}
	args := []string{"--in-pod", podVal, "-p", projectName, "-f", composeFile, "up", "-d"}
	if _, err := exec.LookPath("podman-compose"); err != nil {
		runner = "podman"
		args = []string{"compose", "-p", projectName, "-f", composeFile, "up", "-d"}
	}

	cmd := exec.CommandContext(ctx, runner, args...)
	cmd.Dir = filepath.Dir(composeFile)
	d.setupCmdEnv(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		outStr := string(out)
		if !strings.Contains(outStr, "pod already exists") && !strings.Contains(outStr, "already in use") {
			return fmt.Errorf("compose start error: %s (%w)", strings.TrimSpace(outStr), err)
		}
	}
	return nil
}

func (d *Deployer) stopComposeService(ctx context.Context, s Service) error {
	projectName := s.ID
	if projectName == "" {
		projectName = s.Name
	}

	composeFile, found := d.resolveComposeRuntimeFile(s, projectName)
	if found {
		runner := "podman-compose"
		args := []string{"-p", projectName, "-f", composeFile, "stop"}
		if _, err := exec.LookPath("podman-compose"); err != nil {
			runner = "podman"
			args = []string{"compose", "-p", projectName, "-f", composeFile, "stop"}
		}
		cmd := exec.CommandContext(ctx, runner, args...)
		cmd.Dir = filepath.Dir(composeFile)
		d.setupCmdEnv(cmd)
		_ = cmd.Run()
	}

	if d.podmanClient != nil {
		containers, _ := d.podmanClient.GetContainers(ctx)
		for _, c := range containers {
			// Label-only matching: compose stacks are identified by their
			// project label (projectName = service ID, globally unique). Only
			// the podman-compose auto-naming convention (<project>_<svc>_N)
			// remains as an anchored, project-scoped name fallback.
			isMatch := containerOwnedBy(c, s)
			if !isMatch && c.Labels != nil {
				if c.Labels["com.docker.compose.project"] == projectName ||
					c.Labels["io.podman.compose.project"] == projectName {
					isMatch = true
				}
			}
			if !isMatch && len(c.Names) > 0 {
				firstName := strings.TrimPrefix(c.Names[0], "/")
				if strings.HasPrefix(firstName, projectName+"_") {
					isMatch = true
				}
			}
			if isMatch {
				_ = d.podmanClient.StopContainer(ctx, c.ID)
			}
		}
	}
	return nil
}

func (d *Deployer) teardownComposeService(ctx context.Context, s Service, deleteVolumes bool) {
	projectName := s.ID
	if projectName == "" {
		projectName = SanitizeQuadletSlug(s.Name)
	}
	composeDir := filepath.Join(d.dataDir, "compose", s.ProjectID, projectName)
	composeFile, found := d.resolveComposeRuntimeFile(s, projectName)

	if found {
		var downArgs []string
		if _, err := exec.LookPath("podman-compose"); err == nil {
			downArgs = []string{"-p", projectName, "-f", composeFile, "down"}
			if deleteVolumes {
				downArgs = append(downArgs, "-v")
			}
			cmd := exec.CommandContext(ctx, "podman-compose", downArgs...)
			cmd.Dir = filepath.Dir(composeFile)
			d.setupCmdEnv(cmd)
			_ = cmd.Run()
		} else if _, err := exec.LookPath("podman"); err == nil {
			downArgs = []string{"compose", "-p", projectName, "-f", composeFile, "down"}
			if deleteVolumes {
				downArgs = append(downArgs, "-v")
			}
			cmd := exec.CommandContext(ctx, "podman", downArgs...)
			cmd.Dir = filepath.Dir(composeFile)
			d.setupCmdEnv(cmd)
			_ = cmd.Run()
		}
	}

	if d.podmanClient != nil {
		_ = d.podmanClient.DeletePod(ctx, "pod_"+projectName, true)
	}
	_ = os.RemoveAll(composeDir)
}
