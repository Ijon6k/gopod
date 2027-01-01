package deployer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/ijon6k/gopod/internal/compose"
)

var reComposeProgressLine = regexp.MustCompile(`^([0-9a-f]{12})\s+(?:Downloading|Extracting)\s+\[`)

// newThrottledComposeLogger rate-limits intermediate layer progress bar lines
// (Downloading [...] / Extracting [...]) to once every 500ms per layer so
// deployment log files stay compact while completion and error lines pass
// through immediately.
func newThrottledComposeLogger(logLine func(string)) func(string) {
	var mu sync.Mutex
	lastEmit := make(map[string]time.Time)
	const minInterval = 500 * time.Millisecond

	return func(line string) {
		trimmed := strings.TrimSpace(line)
		if m := reComposeProgressLine.FindStringSubmatch(trimmed); len(m) > 1 {
			layerID := m[1]
			now := time.Now()
			mu.Lock()
			prev, seen := lastEmit[layerID]
			if seen && now.Sub(prev) < minInterval {
				mu.Unlock()
				return
			}
			lastEmit[layerID] = now
			mu.Unlock()
		}
		logLine(line)
	}
}

// formatComposeEnvFile delegates to internal/compose.FormatEnvFile.
func formatComposeEnvFile(vars []EnvVar) (string, int, error) {
	entries := make([]compose.EnvEntry, len(vars))
	for i, v := range vars {
		entries[i] = compose.EnvEntry{Key: v.Key, Value: v.Value}
	}
	return compose.FormatEnvFile(entries)
}

func isGitCompose(s Service) bool {
	if s.Type != "compose" {
		return false
	}
	st := strings.ToLower(strings.TrimSpace(s.SourceType))
	if st == "compose" || st == "raw" {
		return false
	}
	if st == "git" || st == "github" || strings.TrimSpace(s.GithubAppID) != "" {
		return true
	}
	return isGitSource(s)
}

func validateComposeRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "docker-compose.yml", nil
	}
	if strings.ContainsRune(trimmed, '\x00') || strings.Contains(trimmed, "\\") {
		return "", errors.New("invalid compose path: illegal characters")
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") {
		return "", errors.New("compose path must be relative to the repository root")
	}
	cleaned := filepath.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", errors.New("compose path escapes repository directory")
	}
	return cleaned, nil
}

func resolveSafeComposePath(codeDir, rawRelPath string) (string, error) {
	relPath, err := validateComposeRelPath(rawRelPath)
	if err != nil {
		return "", err
	}
	absCode, err := filepath.Abs(filepath.Clean(codeDir))
	if err != nil {
		return "", fmt.Errorf("resolve repository directory: %w", err)
	}
	realCode, err := filepath.EvalSymlinks(absCode)
	if err != nil {
		realCode = absCode
	}
	candidate := filepath.Join(realCode, relPath)
	info, err := os.Lstat(candidate)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("compose file %q not found in repository", relPath)
		}
		return "", fmt.Errorf("inspect compose file %q: %w", relPath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("compose path %q points to a directory, expected a YAML file", relPath)
	}
	realFile, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve compose file %q: %w", relPath, err)
	}
	relCheck, err := filepath.Rel(realCode, realFile)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("compose file %q escapes repository root via symlink", relPath)
	}
	return realFile, nil
}

func (d *Deployer) fetchComposeFromGitToDir(ctx context.Context, s Service, codeDir string, logLine func(string)) (workingDir, rawYAML, commitHash, commitMsg string, err error) {
	secretsDir, mkSecErr := os.MkdirTemp(os.TempDir(), ".gopod-compose-secrets-")
	if mkSecErr != nil {
		return "", "", "", "", fmt.Errorf("create temporary git secrets dir: %w", mkSecErr)
	}
	defer os.RemoveAll(secretsDir)

	if logLine == nil {
		logLine = func(string) {}
	}
	cloneOut, cloneErr := d.cloneRepoToDir(ctx, s, codeDir, secretsDir, logLine)
	if cloneErr != nil {
		return "", "", "", "", cloneErr
	}

	resolvedFile, resErr := resolveSafeComposePath(codeDir, s.ComposePath)
	if resErr != nil {
		return "", "", "", "", resErr
	}
	rawBytes, readErr := os.ReadFile(resolvedFile)
	if readErr != nil {
		return "", "", "", "", fmt.Errorf("read compose file: %w", readErr)
	}
	rawYAML = string(rawBytes)
	if strings.TrimSpace(rawYAML) == "" {
		return "", "", "", "", errors.New("compose file in repository is empty")
	}
	var parsedCheck map[string]any
	if yErr := yaml.Unmarshal(rawBytes, &parsedCheck); yErr != nil || parsedCheck == nil {
		return "", "", "", "", fmt.Errorf("invalid Compose YAML in %q: %w", s.ComposePath, yErr)
	}
	if _, hasServices := parsedCheck["services"]; !hasServices {
		return "", "", "", "", fmt.Errorf("compose file %q must define top-level 'services:'", s.ComposePath)
	}
	if s.RestrictPrivileged && composeContainsUnsafeDirectives(rawYAML) {
		return "", "", "", "", errors.New("non-admin policy violation: compose manifest cannot use privileged, host networking/namespaces, cap_add, or host devices")
	}

	return filepath.Dir(resolvedFile), rawYAML, cloneOut.CommitHash, cloneOut.CommitMsg, nil
}

func (d *Deployer) fetchComposeFromGit(ctx context.Context, s Service, logLine func(string)) (composeDir, workingDir, rawYAML, commitHash, commitMsg string, err error) {
	projectName := s.ID
	if projectName == "" {
		projectName = GenerateContainerName(s.ProjectID, s.Name)
	}
	if s.ID != "" {
		if vErr := ValidateIdentifier("service id", s.ID); vErr != nil {
			return "", "", "", "", "", fmt.Errorf("refusing compose git sync: %w", vErr)
		}
	}
	if s.ProjectID != "" {
		if vErr := ValidateIdentifier("project id", s.ProjectID); vErr != nil {
			return "", "", "", "", "", fmt.Errorf("refusing compose git sync: %w", vErr)
		}
	}

	composeDir = filepath.Join(d.dataDir, "compose", s.ProjectID, projectName)
	if abs, absErr := filepath.Abs(composeDir); absErr == nil {
		composeDir = abs
	}
	if mkErr := os.MkdirAll(composeDir, 0755); mkErr != nil {
		return "", "", "", "", "", fmt.Errorf("create compose workspace dir: %w", mkErr)
	}

	codeDir := filepath.Join(composeDir, "code")
	workingDir, rawYAML, commitHash, commitMsg, err = d.fetchComposeFromGitToDir(ctx, s, codeDir, logLine)
	if err != nil {
		return "", "", "", "", "", err
	}
	return composeDir, workingDir, rawYAML, commitHash, commitMsg, nil
}

func swapGitComposeWorkspace(composeDir, codeDir, stagingCodeDir, relWorkDir, rawYAML string, freshVolumes bool) error {
	finalWorkDir := filepath.Join(codeDir, relWorkDir)
	preserveDir := filepath.Join(composeDir, ".preserve-tmp")
	_ = os.RemoveAll(preserveDir)
	defer os.RemoveAll(preserveDir)

	var preserved []string
	if !freshVolumes {
		if _, err := os.Stat(finalWorkDir); err == nil {
			entries, _ := extractComposeVolumeSources(rawYAML)
			for _, entry := range entries {
				if !isRelativeWorkspaceSource(entry.Source, entry.Type) || entry.Source == "." {
					continue
				}
				cleanRel := filepath.Clean(entry.Source)
				oldPath := filepath.Join(finalWorkDir, cleanRel)
				if _, stErr := os.Lstat(oldPath); stErr != nil {
					continue
				}
				// Skip if repo itself already tracks this path unless existing differs.
				if _, repoErr := os.Lstat(filepath.Join(stagingCodeDir, relWorkDir, cleanRel)); repoErr == nil {
					continue
				}
				dstPreserve := filepath.Join(preserveDir, cleanRel)
				if err := os.MkdirAll(filepath.Dir(dstPreserve), 0755); err == nil {
					if err := os.Rename(oldPath, dstPreserve); err == nil {
						preserved = append(preserved, cleanRel)
					}
				}
			}
		}
	}

	_ = os.RemoveAll(codeDir)
	if err := os.Rename(stagingCodeDir, codeDir); err != nil {
		return err
	}
	for _, rel := range preserved {
		srcPreserve := filepath.Join(preserveDir, rel)
		dstFinal := filepath.Join(finalWorkDir, rel)
		if _, err := os.Lstat(dstFinal); os.IsNotExist(err) {
			_ = os.MkdirAll(filepath.Dir(dstFinal), 0755)
			_ = os.Rename(srcPreserve, dstFinal)
		}
	}
	return nil
}

// deployCompose manages Docker/Podman Compose deployment via CLI with -p project name flag.
func (d *Deployer) deployCompose(ctx context.Context, s Service, depID, trigger string, logLine func(string)) (*DeployResult, error) {
	projectName := s.ID
	if projectName == "" {
		projectName = GenerateContainerName(s.ProjectID, s.Name)
	}

	composeDir := filepath.Join(d.dataDir, "compose", s.ProjectID, projectName)
	if abs, err := filepath.Abs(composeDir); err == nil {
		composeDir = abs
	}
	if err := os.MkdirAll(composeDir, 0755); err != nil {
		logLine(fmt.Sprintf("[ERROR] Failed to create compose workspace dir: %v", err))
		return nil, err
	}

	workingDir := composeDir
	composeFile := filepath.Join(workingDir, "docker-compose.yml")
	var content, commitHash, commitMsg, syncedYAML string
	partialResult := func() *DeployResult {
		if commitHash == "" && commitMsg == "" && syncedYAML == "" {
			return nil
		}
		return &DeployResult{
			CommitHash:        commitHash,
			CommitMessage:     commitMsg,
			SyncedComposeYaml: syncedYAML,
		}
	}
	gitBacked := isGitCompose(s)

	if gitBacked {
		if s.ID != "" {
			if vErr := ValidateIdentifier("service id", s.ID); vErr != nil {
				return nil, fmt.Errorf("refusing compose git deploy: %w", vErr)
			}
		}
		if s.ProjectID != "" {
			if vErr := ValidateIdentifier("project id", s.ProjectID); vErr != nil {
				return nil, fmt.Errorf("refusing compose git deploy: %w", vErr)
			}
		}
		stagingCodeDir := filepath.Join(composeDir, ".clone-tmp")
		_ = os.RemoveAll(stagingCodeDir)
		defer os.RemoveAll(stagingCodeDir)

		tmpWorkDir, tmpYAML, ch, cm, err := d.fetchComposeFromGitToDir(ctx, s, stagingCodeDir, logLine)
		if err != nil {
			logLine(fmt.Sprintf("[ERROR] Git compose preparation failed: %v", err))
			return nil, err
		}
		// Record commit metadata immediately so failed rollouts still display
		// the exact commit hash, message, and manifest in deployment history.
		syncedYAML = tmpYAML
		commitHash = ch
		commitMsg = cm
		if vErr := validateOrPrepareComposeVolumes(tmpWorkDir, tmpYAML, false, logLine); vErr != nil {
			logLine(fmt.Sprintf("[ERROR] %v", vErr))
			return partialResult(), vErr
		}
		relWorkDir, err := filepath.Rel(stagingCodeDir, tmpWorkDir)
		if err != nil || relWorkDir == ".." || strings.HasPrefix(relWorkDir, ".."+string(filepath.Separator)) {
			return partialResult(), errors.New("compose working directory escapes repository checkout")
		}
		codeDir := filepath.Join(composeDir, "code")
		fresh := trigger == "fresh-volumes" || trigger == "fresh_volumes"
		if err := swapGitComposeWorkspace(composeDir, codeDir, stagingCodeDir, relWorkDir, tmpYAML, fresh); err != nil {
			logLine(fmt.Sprintf("[ERROR] Failed to prepare compose workspace: %v", err))
			return partialResult(), err
		}
		workingDir = filepath.Join(codeDir, relWorkDir)
		composeFile = filepath.Join(workingDir, ".gopod.compose.yml")
		content = syncedYAML
		logLine(fmt.Sprintf("[INFO] Loaded Compose manifest from repo (%s)", filepath.Base(composeFile)))
	} else {
		content = strings.TrimSpace(s.ComposeYaml)
		if content == "" {
			content = fmt.Sprintf("version: '3.8'\nservices:\n  %s:\n    image: %s\n    restart: always\n", s.Name, s.Image)
		}
	}

	if abs, err := filepath.Abs(composeFile); err == nil {
		composeFile = abs
	}
	if vErr := validateComposeRequiredEnv(content, s.EnvVars); vErr != nil {
		logLine(fmt.Sprintf("[ERROR] %v", vErr))
		return partialResult(), vErr
	}

	content = injectGopodNetworkToCompose(content)

	if err := prepareComposeVolumes(workingDir, content, logLine); err != nil {
		logLine(fmt.Sprintf("[ERROR] %v", err))
		return partialResult(), err
	}

	writeContent := resolveHostComposeContent(d.dataDir, workingDir, content)
	if err := os.WriteFile(composeFile, []byte(writeContent), 0600); err != nil {
		logLine(fmt.Sprintf("[ERROR] Failed to write compose file: %v", err))
		return partialResult(), err
	}
	_ = os.Chmod(composeFile, 0600)

	logLine(fmt.Sprintf("[INFO] Compose file written to %s (project: %s)", composeFile, projectName))

	// Write .env file from service environment variables inside the compose working dir
	envFile := filepath.Join(workingDir, ".env")
	if len(s.EnvVars) > 0 {
		envContent, countVars, err := formatComposeEnvFile(s.EnvVars)
		if err != nil {
			logLine(fmt.Sprintf("[ERROR] Invalid environment variables: %v", err))
			return partialResult(), fmt.Errorf("invalid environment variables: %w", err)
		}
		if err := os.WriteFile(envFile, []byte(envContent), 0600); err != nil {
			logLine(fmt.Sprintf("[ERROR] Failed to write environment file: %v", err))
			return partialResult(), fmt.Errorf("write environment file: %w", err)
		}
		_ = os.Chmod(envFile, 0600)
		logLine(fmt.Sprintf("[INFO] Environment file written to %s (%d variables)", envFile, countVars))
	} else {
		_ = os.Remove(envFile)
	}

	usePod := s.InPod || s.RuntimeTarget == "pod"
	buildArgs := []string{"up", "-d"}
	if gitBacked {
		buildArgs = append(buildArgs, "--build")
	}
	buildArgs = append(buildArgs, "--remove-orphans")

	var runner string
	var args []string
	var downRunner string
	var downArgs []string
	// For standalone stacks, prefer Compose v2 (docker-compose) over podman-compose
	// because podman-compose passes --requires for transitive depends_on graphs
	// which fails on Podman 5 with "not found in input list".
	if !usePod {
		if _, err := exec.LookPath("docker-compose"); err == nil {
			runner = "docker-compose"
			args = append([]string{"-p", projectName, "-f", composeFile}, buildArgs...)
			downRunner = "docker-compose"
			downArgs = []string{"-p", projectName, "-f", composeFile, "down", "-v"}
		}
	}
	if runner == "" {
		if _, err := exec.LookPath("podman-compose"); err == nil {
			runner = "podman-compose"
			podVal := "false"
			if usePod {
				podVal = "true"
			}
			args = append([]string{"--in-pod", podVal, "-p", projectName, "-f", composeFile}, buildArgs...)
			if gitBacked && trigger == "rebuild" {
				args = append(args, "--no-cache")
			}
			downRunner = "podman-compose"
			downArgs = []string{"-p", projectName, "-f", composeFile, "down", "-v"}
		} else {
			runner = "podman"
			args = append([]string{"compose", "-p", projectName, "-f", composeFile}, buildArgs...)
			downRunner = "podman"
			downArgs = []string{"compose", "-p", projectName, "-f", composeFile, "down", "-v"}
		}
	}

	if trigger == "fresh-volumes" || trigger == "fresh_volumes" {
		logLine("[STEP] Fresh Volumes requested: purging ephemeral containers and volumes (down -v)...")
		downCmd := exec.CommandContext(ctx, downRunner, downArgs...)
		downCmd.Dir = workingDir
		d.setupCmdEnv(downCmd)
		dStdout, _ := downCmd.StdoutPipe()
		dStderr, _ := downCmd.StderrPipe()
		if err := downCmd.Start(); err == nil {
			d.streamPipes(dStdout, dStderr, logLine)
			_ = downCmd.Wait()
		}
	}

	// Pre-flight ghost container and conflicting systemd unit cleanup
	d.cleanPreflightConflicts(ctx, s, logLine)

	if d.podmanClient != nil {
		_ = d.podmanClient.EnsureNetwork(ctx, "gopod-net")
	}

	logLine(fmt.Sprintf("[STEP] Executing: %s %s...", runner, strings.Join(args, " ")))

	authFile, hosts, cleanupAuth, authErr := d.writeRegistriesAuthFile(ctx, s, content)
	if authErr != nil {
		logLine(fmt.Sprintf("[WARN] Could not prepare registry auth file: %v", authErr))
	} else if authFile != "" {
		defer cleanupAuth()
		logLine(fmt.Sprintf("[INFO] Using registry credentials for: %s", strings.Join(hosts, ", ")))
	}

	applyComposeEnv := func(c *exec.Cmd) {
		d.setupCmdEnv(c)
		c.Env = append(c.Env, "COMPOSE_PROGRESS=plain", "NO_COLOR=1")
		if authFile != "" {
			c.Env = append(c.Env, "REGISTRY_AUTH_FILE="+authFile, "DOCKER_CONFIG="+filepath.Dir(authFile))
		}
		for _, env := range s.EnvVars {
			if env.Key != "" && !strings.HasPrefix(env.Key, "#") {
				c.Env = append(c.Env, fmt.Sprintf("%s=%s", env.Key, env.Value))
			}
		}
	}

	cmd := exec.CommandContext(ctx, runner, args...)
	cmd.Dir = workingDir
	applyComposeEnv(cmd)

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		logLine(fmt.Sprintf("[WARN] %s start error: %v. Retrying with alternate runner...", runner, err))
		switch runner {
		case "docker-compose":
			runner = "podman-compose"
			args = append([]string{"--in-pod", "false", "-p", projectName, "-f", composeFile}, buildArgs...)
		case "podman-compose":
			runner = "podman"
			args = append([]string{"compose", "-p", projectName, "-f", composeFile}, buildArgs...)
		default:
			runner = "podman-compose"
			args = append([]string{"-p", projectName, "-f", composeFile}, buildArgs...)
			if gitBacked && trigger == "rebuild" {
				args = append(args, "--no-cache")
			}
		}
		cmd = exec.CommandContext(ctx, runner, args...)
		cmd.Dir = workingDir
		applyComposeEnv(cmd)
		stdout, _ = cmd.StdoutPipe()
		stderr, _ = cmd.StderrPipe()
		if err2 := cmd.Start(); err2 != nil {
			logLine(fmt.Sprintf("[ERROR] All compose runners failed: %v", err2))
			return partialResult(), err2
		}
	}

	throttledLogLine := newThrottledComposeLogger(logLine)
	errLines := d.streamPipes(stdout, stderr, throttledLogLine)

	if err := cmd.Wait(); err != nil {
		logLine(fmt.Sprintf("[ERROR] Compose execution exited with error: %v", err))
		return partialResult(), err
	}

	// Verify compose outcome: detect if subcontainers failed to pull or start
	hasFatalErrors := false
	var sampleErr string
	for _, l := range errLines {
		lower := strings.ToLower(l)
		// Explicit fatal errors that must fail the deployment
		if strings.Contains(lower, "bind: address already in use") ||
			strings.Contains(lower, "port already in use") ||
			strings.Contains(lower, "unable to start container") ||
			strings.Contains(lower, "failed to start") ||
			strings.Contains(lower, "requested access to the resource is denied") ||
			strings.Contains(lower, "cannot be used as a dependency") ||
			strings.Contains(lower, "no such container") {
			hasFatalErrors = true
			if sampleErr == "" {
				sampleErr = l
			}
			continue
		}
		// Ignore harmless idempotent warnings like container/pod name collisions during reconciliation
		if strings.Contains(lower, "pod already exists") ||
			strings.Contains(lower, "name is in use") ||
			strings.Contains(lower, "is in use: pod already exists") {
			continue
		}
		if strings.HasPrefix(l, "Error:") {
			hasFatalErrors = true
			if sampleErr == "" {
				sampleErr = l
			}
		}
	}

	if hasFatalErrors {
		errMsg := fmt.Sprintf("Compose rollout partially or completely failed: %s", sampleErr)
		logLine(fmt.Sprintf("[ERROR] %s", errMsg))
		return partialResult(), errors.New(errMsg)
	}

	// Post-rollout verification: ensure all stack member containers entered running state
	if d.podmanClient != nil {
		if containers, err := d.podmanClient.GetContainers(ctx); err == nil {
			var unstarted []string
			for _, c := range containers {
				isMember := false
				if c.Labels != nil && (c.Labels["com.docker.compose.project"] == projectName ||
					c.Labels["io.podman.compose.project"] == projectName ||
					c.Labels["io.gopod.service"] == s.ID) {
					isMember = true
				} else if len(c.Names) > 0 && (strings.HasPrefix(strings.TrimPrefix(c.Names[0], "/"), projectName+"_") || strings.HasPrefix(strings.TrimPrefix(c.Names[0], "/"), projectName+"-")) {
					isMember = true
				}
				if isMember {
					status := strings.ToLower(c.Status)
					state := strings.ToLower(c.State)
					if !strings.HasPrefix(status, "up") && status != "running" && status != "healthy" && state != "running" {
						cName := c.ID
						if len(cName) > 12 {
							cName = cName[:12]
						}
						if len(c.Names) > 0 {
							cName = c.Names[0]
						}
						// One-shot init/migration jobs exit cleanly with code 0
						// (e.g. depends_on: condition: service_completed_successfully).
						if strings.Contains(status, "exited") || state == "exited" {
							if st, ierr := d.podmanClient.InspectContainerState(ctx, c.ID); ierr == nil {
								if st.Status == "exited" && st.ExitCode == 0 {
									logLine(fmt.Sprintf("[OK] One-shot container '%s' completed cleanly (exit 0).", cName))
									continue
								}
								if st.ExitCode != 0 {
									unstarted = append(unstarted, fmt.Sprintf("%s (exited with code %d)", cName, st.ExitCode))
									continue
								}
							}
						}
						unstarted = append(unstarted, fmt.Sprintf("%s (%s)", cName, c.Status))
					}
				}
			}
			if len(unstarted) > 0 {
				errMsg := fmt.Sprintf("Containers failed to enter running state: %s", strings.Join(unstarted, ", "))
				logLine(fmt.Sprintf("[ERROR] %s", errMsg))
				return partialResult(), errors.New(errMsg)
			}
		}
	}

	logLine("[OK] Compose stack deployed successfully and containers are active.")

	// Post-rollout: Ensure all member containers are connected to gopod-net
	if d.podmanClient != nil {
		if existing, err := d.podmanClient.GetContainers(ctx); err == nil {
			for _, c := range existing {
				isMember := false
				if c.Labels != nil && (c.Labels["com.docker.compose.project"] == projectName ||
					c.Labels["io.podman.compose.project"] == projectName ||
					c.Labels["io.gopod.service"] == s.ID) {
					isMember = true
				} else if len(c.Names) > 0 && (strings.HasPrefix(strings.TrimPrefix(c.Names[0], "/"), projectName+"_") || strings.HasPrefix(strings.TrimPrefix(c.Names[0], "/"), projectName+"-")) {
					isMember = true
				}
				if isMember {
					connectArgs := []string{"network", "connect"}
					alias := ""
					if c.Labels != nil {
						if val := c.Labels["com.docker.compose.service"]; val != "" {
							alias = val
						} else if val := c.Labels["io.podman.compose.service"]; val != "" {
							alias = val
						}
					}
					if alias != "" {
						connectArgs = append(connectArgs, "--alias", alias)
					}
					connectArgs = append(connectArgs, "gopod-net", c.ID)
					cmd := exec.CommandContext(ctx, "podman", connectArgs...)
					d.setupCmdEnv(cmd)
					_ = cmd.Run()
				}
			}
		}
	}

	ver := "compose"
	msg := "Compose stack rollout"
	if commitHash != "" {
		ver = commitHash
	}
	if commitMsg != "" {
		msg = commitMsg
	}

	return &DeployResult{
		ContainerName:     projectName,
		CommitHash:        commitHash,
		CommitMessage:     msg,
		Version:           ver,
		SyncedComposeYaml: syncedYAML,
	}, nil
}

// injectGopodNetworkToCompose safely injects the default gopod-net network into Compose YAML.
// It uses YAML AST parsing to prevent duplicate "networks:" root keys, preserves custom user networks,
// and respects explicit default or gopod-net declarations.
func injectGopodNetworkToCompose(rawYaml string) string {
	raw := strings.TrimSpace(rawYaml)
	if raw == "" {
		return rawYaml
	}

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		// Non-parseable or raw template string; return untouched
		return rawYaml
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return rawYaml
	}

	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return rawYaml
	}

	// Helper to create the default: { name: gopod-net, external: true } node pair
	createDefaultEntry := func() (*yaml.Node, *yaml.Node) {
		k := &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: "default",
		}
		v := &yaml.Node{
			Kind: yaml.MappingNode,
			Tag:  "!!map",
			Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "gopod-net"},
				{Kind: yaml.ScalarNode, Tag: "!!str", Value: "external"},
				{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"},
			},
		}
		return k, v
	}

	var networksValNode *yaml.Node
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "networks" {
			networksValNode = root.Content[i+1]
			break
		}
	}

	if networksValNode != nil {
		// Top-level "networks" key already exists
		if networksValNode.Kind == yaml.MappingNode {
			hasDefault := false
			hasGopodNet := false

			for j := 0; j < len(networksValNode.Content); j += 2 {
				keyName := networksValNode.Content[j].Value
				valChild := networksValNode.Content[j+1]

				if keyName == "default" {
					hasDefault = true
				}
				if keyName == "gopod-net" {
					hasGopodNet = true
				}
				// Also check if any custom network specifies `name: gopod-net`
				if valChild.Kind == yaml.MappingNode {
					for k := 0; k < len(valChild.Content); k += 2 {
						if valChild.Content[k].Value == "name" && valChild.Content[k+1].Value == "gopod-net" {
							hasGopodNet = true
						}
					}
				}
			}

			// If neither default nor gopod-net is configured, merge default into the existing networks block
			if !hasDefault && !hasGopodNet {
				k, v := createDefaultEntry()
				networksValNode.Content = append(networksValNode.Content, k, v)
			}
		} else {
			// networks key is null or empty scalar (e.g. `networks: `)
			k, v := createDefaultEntry()
			networksValNode.Kind = yaml.MappingNode
			networksValNode.Tag = "!!map"
			networksValNode.Content = []*yaml.Node{k, v}
		}
	} else {
		// No "networks" key at root; add top-level networks block
		netKey := &yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: "networks",
		}
		k, v := createDefaultEntry()
		netVal := &yaml.Node{
			Kind:    yaml.MappingNode,
			Tag:     "!!map",
			Content: []*yaml.Node{k, v},
		}
		root.Content = append(root.Content, netKey, netVal)
	}

	var buf strings.Builder
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return rawYaml
	}
	_ = enc.Close()

	return buf.String()
}
