package deployer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

func injectKubeOwnershipLabels(rawYAML, projectID, serviceID string) string {
	trimmed := strings.TrimSpace(rawYAML)
	if trimmed == "" {
		return rawYAML
	}
	dec := yaml.NewDecoder(strings.NewReader(trimmed))
	var docs []string
	for {
		var doc map[string]any
		if err := dec.Decode(&doc); err != nil {
			break
		}
		if doc == nil {
			continue
		}
		meta, _ := doc["metadata"].(map[string]any)
		if meta == nil {
			meta = make(map[string]any)
		}
		labels, _ := meta["labels"].(map[string]any)
		if labels == nil {
			labels = make(map[string]any)
		}
		labels["io.gopod.project"] = projectID
		labels["io.gopod.service"] = serviceID
		meta["labels"] = labels
		doc["metadata"] = meta

		var out bytes.Buffer
		if err := yaml.NewEncoder(&out).Encode(doc); err == nil {
			docs = append(docs, strings.TrimSpace(out.String()))
		}
	}
	if len(docs) == 0 {
		return rawYAML
	}
	return strings.Join(docs, "\n---\n") + "\n"
}

// deployKube manages Kubernetes Manifest workloads deployed via `podman play kube` (PaaS Parity).
func (d *Deployer) deployKube(ctx context.Context, s Service, depID, trigger string, logLine func(string)) (*DeployResult, error) {
	manifestName := s.ID
	if manifestName == "" {
		manifestName = GenerateContainerName(s.ProjectID, s.Name)
	}

	kubeDir := filepath.Join(d.dataDir, "kube", s.ProjectID, manifestName)
	if err := os.MkdirAll(kubeDir, 0755); err != nil {
		logLine(fmt.Sprintf("[ERROR] Failed to create kube workspace directory: %v", err))
		return nil, err
	}

	kubeFile := filepath.Join(kubeDir, "manifest.yaml")
	content := strings.TrimSpace(s.K8sYaml)
	if content == "" {
		content = fmt.Sprintf(`apiVersion: v1
kind: Pod
metadata:
  name: %s
  labels:
    io.gopod.project: "%s"
    io.gopod.service: "%s"
spec:
  containers:
    - name: %s
      image: %s
`, manifestName, s.ProjectID, s.ID, s.Name, s.Image)
	} else {
		content = injectKubeOwnershipLabels(content, s.ProjectID, s.ID)
	}

	if err := os.WriteFile(kubeFile, []byte(content), 0600); err != nil {
		logLine(fmt.Sprintf("[ERROR] Failed to write Kubernetes manifest file: %v", err))
		return nil, err
	}
	_ = os.Chmod(kubeFile, 0600)

	logLine(fmt.Sprintf("[INFO] Kubernetes manifest written to %s", kubeFile))

	if d.podmanClient != nil {
		_ = d.podmanClient.EnsureNetwork(ctx, "gopod-net")
	}

	args := []string{"play", "kube", "--network", "gopod-net", "--replace"}
	if trigger == "fresh-volumes" || trigger == "fresh_volumes" {
		args = append(args, "--force")
	}
	args = append(args, kubeFile)

	logLine(fmt.Sprintf("[STEP] Executing: podman %s...", strings.Join(args, " ")))

	cmd := exec.CommandContext(ctx, "podman", args...)
	d.setupCmdEnv(cmd)

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		logLine(fmt.Sprintf("[ERROR] podman play kube start failed: %v", err))
		return nil, err
	}

	errLines := d.streamPipes(stdout, stderr, logLine)
	if err := cmd.Wait(); err != nil {
		logLine(fmt.Sprintf("[ERROR] podman play kube exited with error: %v", err))
		return nil, err
	}

	// Verify outcome
	hasFatal := false
	var sampleErr string
	for _, l := range errLines {
		lower := strings.ToLower(l)
		if strings.HasPrefix(l, "Error:") || strings.Contains(lower, "failed to start") {
			hasFatal = true
			if sampleErr == "" {
				sampleErr = l
			}
		}
	}

	if hasFatal {
		errMsg := fmt.Sprintf("Kubernetes deployment failed: %s", sampleErr)
		logLine(fmt.Sprintf("[ERROR] %s", errMsg))
		return nil, errors.New(errMsg)
	}

	logLine("[OK] Kubernetes manifest played successfully into Podman runtime.")
	return &DeployResult{
		ContainerName: manifestName,
		CommitHash:    "",
		CommitMessage: "Kubernetes manifest play",
		Version:       "kube",
	}, nil
}
