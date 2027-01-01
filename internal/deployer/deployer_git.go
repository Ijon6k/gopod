package deployer

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ijon6k/gopod/internal/credentials"
)

// ErrDockerfileNotFound marks a build rejected before podman runs.
var ErrDockerfileNotFound = errors.New("dockerfile not found")

// ErrGitCredentialMissing marks a configured HTTPS credential that cannot be loaded.
var ErrGitCredentialMissing = errors.New("git credential not found")

type gitCloneOutput struct {
	CommitHash string
	CommitMsg  string
	StreamLine func(string)
}

func resolveGitRepoAndBranch(s Service) (string, string, error) {
	repoUrl := strings.TrimSpace(s.Source)
	if repoUrl == "" || ValidateGitURL(repoUrl) != nil {
		if gr := strings.TrimSpace(s.GitRepo); gr != "" {
			repoUrl = gr
		}
	}
	if repoUrl == "" && s.GithubOwner != "" && s.GithubRepo != "" {
		repoUrl = fmt.Sprintf("https://github.com/%s/%s.git", strings.TrimSpace(s.GithubOwner), strings.TrimSpace(s.GithubRepo))
	}
	if err := ValidateGitURL(repoUrl); err != nil {
		return "", "", fmt.Errorf("refusing git deploy: %w", err)
	}
	branch := strings.TrimSpace(s.Branch)
	if branch == "" {
		branch = strings.TrimSpace(s.GitBranch)
	}
	if branch == "" {
		branch = "main"
	}
	if err := ValidateGitBranch(branch); err != nil {
		return "", "", err
	}
	return repoUrl, branch, nil
}

// readGitCommitMetadata reads HEAD hash/message from an existing checkout.
func readGitCommitMetadata(ctx context.Context, dir string) (commitHash, commitMsg string) {
	if strings.TrimSpace(dir) == "" {
		return "", ""
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return "", ""
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--short", "HEAD").Output(); err == nil {
		commitHash = strings.TrimSpace(string(out))
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", dir, "log", "-1", "--pretty=%s").Output(); err == nil {
		commitMsg = strings.TrimSpace(string(out))
	}
	return commitHash, commitMsg
}

// quadletGitMetadata resolves commit metadata from the synced Git workspace
// when a Quadlet service is backed by a Git repository or a promoted Compose stack.
func (d *Deployer) quadletGitMetadata(ctx context.Context, s Service) (commitHash, commitMsg string) {
	if strings.TrimSpace(s.GitRepo) == "" && strings.TrimSpace(s.GithubAppID) == "" &&
		s.SourceType != "git" && s.SourceType != "github" && s.Source != "git" &&
		!isGitSource(s) && !isGitCompose(s) {
		return "", ""
	}
	projectName := s.ID
	if projectName == "" {
		projectName = GenerateContainerName(s.ProjectID, s.Name)
	}
	workspace := filepath.Join(d.dataDir, "compose", s.ProjectID, projectName, "code")
	if hash, msg := readGitCommitMetadata(ctx, workspace); hash != "" || msg != "" {
		return hash, msg
	}
	// Fall back to a worked checkout if one exists at the legacy project path.
	legacy := filepath.Join(d.dataDir, "compose", s.ProjectID, s.Name, "code")
	return readGitCommitMetadata(ctx, legacy)
}

// cloneRepoToDir performs a shallow, authenticated clone (GitHub App installation
// token, HTTPS credential via GIT_ASKPASS, or SSH key) into targetDir while keeping
// credentials isolated in secretsDir and redacting secrets from logs.
func (d *Deployer) cloneRepoToDir(ctx context.Context, s Service, targetDir, secretsDir string, logLine func(string)) (gitCloneOutput, error) {
	repoUrl, branch, err := resolveGitRepoAndBranch(s)
	if err != nil {
		return gitCloneOutput{StreamLine: logLine}, err
	}

	_ = os.RemoveAll(targetDir)
	if err := os.MkdirAll(filepath.Dir(targetDir), 0755); err != nil {
		return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("failed to create build parent dir: %w", err)
	}
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("failed to create build temp dir: %w", err)
	}

	cloneURL := repoUrl
	cloneEnv := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var redactions [][2]string

	// GitHub App installation token (when repository is connected via GitHub App)
	if s.GithubAppID != "" && isHTTPSRepoURL(repoUrl) {
		if d.githubAppTokenProvider == nil {
			return gitCloneOutput{StreamLine: logLine}, errors.New("github app token provider is not configured")
		}
		tok, err := d.githubAppTokenProvider.GetCloneToken(ctx, s.GithubAppID)
		if err != nil || strings.TrimSpace(tok) == "" {
			return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("mint github app token: %w", err)
		}
		askpassPath := filepath.Join(secretsDir, ".git-askpass-ghapp")
		if err := os.WriteFile(askpassPath, []byte("#!/bin/sh\nprintf '%s\\n' \"$GOPOD_GIT_ASKPASS_TOKEN\"\n"), 0700); err != nil {
			return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("write git askpass helper: %w", err)
		}
		cloneURL, err = withGitUsername(repoUrl, "x-access-token")
		if err != nil {
			return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("prepare authenticated GitHub App clone URL: %w", err)
		}
		cloneEnv = append(cloneEnv,
			"GIT_ASKPASS="+askpassPath,
			"GOPOD_GIT_ASKPASS_TOKEN="+tok,
		)
		redactions = append(redactions, [2]string{tok, "***redacted***"})
		logLine("[INFO] Using GitHub App installation token for repository clone")
	} else if s.GitCredentialID != "" {
		// HTTPS access token: the username travels in the URL, the secret is
		// supplied by GIT_ASKPASS so it never appears in the process arguments.
		if !isHTTPSRepoURL(repoUrl) {
			logLine("[WARN] Git access token applies to HTTPS repositories only; continuing with the configured SSH key")
		} else {
			if d.gitTokenProvider == nil {
				return gitCloneOutput{StreamLine: logLine}, errors.New("git credential provider is not configured")
			}
			cred, err := d.gitTokenProvider.GetGitToken(ctx, s.GitCredentialID)
			if err != nil || cred == nil {
				if err == nil {
					err = ErrGitCredentialMissing
				}
				return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("load git credential %s: %w", s.GitCredentialID, err)
			}
			askpassPath := filepath.Join(secretsDir, ".git-askpass")
			if err := os.WriteFile(askpassPath, []byte("#!/bin/sh\nprintf '%s\\n' \"$GOPOD_GIT_ASKPASS_TOKEN\"\n"), 0700); err != nil {
				return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("write git askpass helper: %w", err)
			}
			cloneURL, err = withGitUsername(repoUrl, gitCredentialUsername(cred))
			if err != nil {
				return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("prepare authenticated clone URL: %w", err)
			}
			cloneEnv = append(cloneEnv,
				"GIT_ASKPASS="+askpassPath,
				"GOPOD_GIT_ASKPASS_TOKEN="+cred.Token,
			)
			redactions = append(redactions, [2]string{cred.Token, "***redacted***"})
			logLine(fmt.Sprintf("[INFO] Using Git access token '%s' (%s) for HTTPS clone", cred.Name, cred.Provider))
		}
	}

	// Prepare SSH deploy key if configured. A configured-but-unusable key must
	// fail before cloning: silently dropping it turns a credential problem into
	// an opaque "repository not found" error.
	var sshKeyFile string
	if s.SSHKeyID != "" {
		if d.sshKeyProvider == nil {
			return gitCloneOutput{StreamLine: logLine}, errors.New("ssh key provider is not configured")
		}
		privKey, err := d.sshKeyProvider.GetPrivateKey(ctx, s.SSHKeyID)
		if err != nil {
			return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("load ssh key %s: %w", s.SSHKeyID, err)
		}
		if strings.TrimSpace(privKey) == "" {
			return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("ssh key %s is empty", s.SSHKeyID)
		}
		keyPath := filepath.Join(secretsDir, "deploy_id_ed25519")
		if err := os.WriteFile(keyPath, []byte(strings.TrimSpace(privKey)+"\n"), 0600); err != nil {
			return gitCloneOutput{StreamLine: logLine}, fmt.Errorf("write ssh key: %w", err)
		}
		sshKeyFile = keyPath
	}

	safeRepoURL := redactCloneURL(repoUrl)
	logLine(fmt.Sprintf("[STEP] Cloning %s (branch: %s)...", safeRepoURL, branch))
	cloneCmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", "-b", branch, "--", cloneURL, targetDir)
	if sshKeyFile != "" {
		cloneEnv = append(cloneEnv, fmt.Sprintf("GIT_SSH_COMMAND=ssh -i %s -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new", sshKeyFile))
	}
	cloneCmd.Env = cloneEnv

	if safeRepoURL != repoUrl {
		redactions = append(redactions, [2]string{repoUrl, safeRepoURL})
	}
	streamLine := redactedLogger(logLine, redactions)

	stdout, _ := cloneCmd.StdoutPipe()
	stderr, _ := cloneCmd.StderrPipe()
	if err := cloneCmd.Start(); err != nil {
		logLine(fmt.Sprintf("[ERROR] Git clone start failed: %v", err))
		return gitCloneOutput{StreamLine: streamLine}, err
	}
	d.streamPipes(stdout, stderr, streamLine)
	if err := cloneCmd.Wait(); err != nil {
		logLine(fmt.Sprintf("[ERROR] Git clone failed: %v", err))
		return gitCloneOutput{StreamLine: streamLine}, err
	}

	commitHash := ""
	commitMsg := ""
	if out, err := exec.CommandContext(ctx, "git", "-C", targetDir, "rev-parse", "--short", "HEAD").Output(); err == nil {
		commitHash = strings.TrimSpace(string(out))
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", targetDir, "log", "-1", "--pretty=%s").Output(); err == nil {
		commitMsg = strings.TrimSpace(string(out))
	}
	logLine(fmt.Sprintf("[INFO] Git HEAD: %s (%s)", commitHash, commitMsg))
	return gitCloneOutput{
		CommitHash: commitHash,
		CommitMsg:  commitMsg,
		StreamLine: streamLine,
	}, nil
}

// deployGit clones repository, builds image with Podman, and starts container.
func (d *Deployer) deployGit(ctx context.Context, s Service, depID string, trigger string, logLine func(string)) (*DeployResult, error) {
	containerName := s.ID
	if containerName == "" {
		containerName = GenerateContainerName(s.ProjectID, s.Name)
	}

	// Belt-and-braces sink guard: identifiers created before the create-time
	// validation (or hand-inserted rows) must never escape the build tmpdir
	// with the pre-clone RemoveAll below.
	if err := ValidateIdentifier("service id", s.ID); err != nil {
		return nil, fmt.Errorf("refusing git deploy: %w", err)
	}
	tmpDir := filepath.Join(os.TempDir(), "gopod-builds", fmt.Sprintf("%s-%s", s.ID, depID))
	_ = os.MkdirAll(filepath.Dir(tmpDir), 0755)
	defer os.RemoveAll(tmpDir)

	// Clone credentials live outside the build context. A Dockerfile that does
	// `COPY . .` must never be able to bake an SSH private key or askpass helper
	// into the produced image.
	secretsDir, err := os.MkdirTemp(filepath.Dir(tmpDir), ".git-secrets-")
	if err != nil {
		return nil, fmt.Errorf("failed to create git secret dir: %w", err)
	}
	defer os.RemoveAll(secretsDir)

	cloneOut, err := d.cloneRepoToDir(ctx, s, tmpDir, secretsDir, logLine)
	if err != nil {
		return nil, err
	}
	commitHash := cloneOut.CommitHash
	commitMsg := cloneOut.CommitMsg
	streamLine := cloneOut.StreamLine
	result := gitResult(commitHash, commitMsg)

	projSlug := strings.ToLower(SanitizeQuadletSlug(s.ProjectID))
	if projSlug == "" {
		projSlug = "proj"
	}
	nameSlug := strings.ToLower(SanitizeQuadletSlug(s.Name))
	if nameSlug == "" {
		nameSlug = "svc"
	}
	imageTag := fmt.Sprintf("gopod-%s-%s:latest", projSlug, nameSlug)

	if err := d.buildImageForService(ctx, s, tmpDir, secretsDir, imageTag, trigger, streamLine); err != nil {
		logLine(fmt.Sprintf("[ERROR] %v (HEAD %s)", err, commitHash))
		return result, err
	}
	logLine(fmt.Sprintf("[OK] Built image %s successfully", imageTag))

	// Pick the redeploy ordering (start-first when safe, stop-then-create
	// otherwise) before reconciling preflight state.
	plan := d.planContainerRedeploy(ctx, s, containerName, logLine)
	if plan.mode == redeployStartFirst {
		d.cleanPreflightForStartFirst(ctx, s, plan.predecessorID, logLine)
	} else {
		d.cleanPreflightConflicts(ctx, s, logLine)
	}

	if err := d.runContainer(ctx, s, plan.runName, imageTag, logLine); err != nil {
		return result, err
	}

	if plan.mode == redeployStartFirst {
		if err := d.awaitReplacementReady(ctx, plan.runName, logLine); err != nil {
			d.rollbackFailedReplacement(ctx, plan, logLine)
			return result, err
		}
		containerName = d.retirePredecessor(ctx, plan.predecessorID, containerName, plan.runName, logLine)
	}

	return &DeployResult{
		ContainerName: containerName,
		CommitHash:    commitHash,
		CommitMessage: commitMsg,
		Image:         imageTag,
		Version:       commitHash,
	}, nil
}

func gitResult(commitHash, commitMsg string) *DeployResult {
	if commitHash == "" && commitMsg == "" {
		return nil
	}
	return &DeployResult{CommitHash: commitHash, CommitMessage: commitMsg, Version: commitHash}
}

func isHTTPSRepoURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Scheme, "https")
}

func withGitUsername(raw, username string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", errors.New("access tokens require an https repository URL")
	}
	if strings.TrimSpace(username) == "" {
		username = "oauth2"
	}
	u.User = url.User(strings.TrimSpace(username))
	return u.String(), nil
}

func gitCredentialUsername(cred *credentials.GitToken) string {
	if username := strings.TrimSpace(cred.Username); username != "" {
		return username
	}
	if strings.EqualFold(cred.Provider, "github") {
		return "x-access-token"
	}
	return "oauth2"
}

func resolveDockerfile(workspace, configured string) (string, error) {
	name := strings.TrimSpace(configured)
	if name == "" {
		name = "Dockerfile"
	}
	clean := filepath.Clean(strings.TrimPrefix(name, "./"))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q escapes the repository", ErrDockerfileNotFound, configured)
	}
	full := filepath.Join(workspace, clean)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("%w: %q", ErrDockerfileNotFound, configured)
	}
	resolvedWorkspace, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return "", fmt.Errorf("%w: %q", ErrDockerfileNotFound, configured)
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", fmt.Errorf("%w: %q", ErrDockerfileNotFound, configured)
	}
	rel, err := filepath.Rel(resolvedWorkspace, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q escapes the repository", ErrDockerfileNotFound, configured)
	}
	return full, nil
}

func normalizeBuildArgs(args []string) ([]string, []string) {
	out := make([]string, 0, len(args))
	var rejected []string
	for _, raw := range args {
		arg := strings.TrimSpace(raw)
		if arg == "" {
			continue
		}
		if strings.ContainsAny(arg, "\x00\n\r") {
			rejected = append(rejected, arg)
			continue
		}
		key, _, ok := strings.Cut(arg, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsAny(key, " \t") {
			rejected = append(rejected, arg)
			continue
		}
		out = append(out, arg)
	}
	return out, rejected
}

func redactedLogger(logLine func(string), pairs [][2]string) func(string) {
	if len(pairs) == 0 {
		return logLine
	}
	return func(line string) {
		for _, pair := range pairs {
			if pair[0] == "" {
				continue
			}
			line = strings.ReplaceAll(line, pair[0], pair[1])
		}
		logLine(line)
	}
}
