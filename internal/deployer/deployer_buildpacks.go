package deployer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	buildkitContainerName = "gopod-buildkit"
	buildkitImage         = "docker.io/moby/buildkit:rootless"
	railpackFrontendImage = "ghcr.io/railwayapp/railpack-frontend:latest"
)

// resolveBuildContextDir resolves an optional monorepo root subdirectory safely
// inside tmpDir, refusing path traversal ("..") or symlinks escaping tmpDir.
func resolveBuildContextDir(tmpDir, buildPath string) (string, error) {
	baseAbs, err := filepath.Abs(tmpDir)
	if err != nil {
		return "", fmt.Errorf("resolve build directory: %w", err)
	}
	clean := strings.TrimSpace(buildPath)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." {
		return baseAbs, nil
	}
	if strings.Contains(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid build root path %q: must stay inside repository root", buildPath)
	}
	target := filepath.Clean(filepath.Join(baseAbs, clean))
	rel, err := filepath.Rel(baseAbs, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid build root path %q: escapes repository root", buildPath)
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("build root directory %q does not exist in repository", buildPath)
	}
	resolvedBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", fmt.Errorf("resolve build directory: %w", err)
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("build root directory %q could not be resolved", buildPath)
	}
	resolvedRel, err := filepath.Rel(resolvedBase, resolvedTarget)
	if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid build root path %q: symlink escapes repository root", buildPath)
	}
	return resolvedTarget, nil
}

// buildImageForService builds an OCI image into Podman's local store according
// to s.BuildType ("dockerfile", "railpack", "nixpacks", or "static").
func (d *Deployer) buildImageForService(
	ctx context.Context,
	s Service,
	tmpDir, secretsDir, imageTag, trigger string,
	streamLine func(string),
) error {
	buildType := strings.ToLower(strings.TrimSpace(s.BuildType))
	if buildType == "" {
		buildType = "dockerfile"
	}

	buildCtx, err := resolveBuildContextDir(tmpDir, s.BuildPath)
	if err != nil {
		return err
	}
	if buildCtx != tmpDir {
		streamLine(fmt.Sprintf("[INFO] Using monorepo build root: %s", s.BuildPath))
	}

	noCache := trigger == "rebuild" || trigger == "no_cache" || trigger == "no-cache"

	switch buildType {
	case "dockerfile":
		return d.buildImageWithDockerfile(ctx, s, buildCtx, imageTag, noCache, streamLine)
	case "railpack":
		return d.buildImageWithRailpack(ctx, s, buildCtx, secretsDir, imageTag, noCache, streamLine)
	case "nixpacks":
		return d.buildImageWithNixpacks(ctx, s, buildCtx, secretsDir, imageTag, noCache, streamLine)
	case "static":
		return d.buildImageStatic(ctx, s, buildCtx, secretsDir, imageTag, noCache, streamLine)
	default:
		return fmt.Errorf("unsupported build type %q", buildType)
	}
}

func (d *Deployer) buildImageWithDockerfile(
	ctx context.Context,
	s Service,
	buildCtx, imageTag string,
	noCache bool,
	streamLine func(string),
) error {
	dockerfile, err := resolveDockerfile(buildCtx, s.DockerfilePath)
	if err != nil {
		return err
	}
	streamLine(fmt.Sprintf("[STEP] Building container image: %s using %s...", imageTag, dockerfile))

	buildArgs, rejected := normalizeBuildArgs(s.BuildArgs)
	if len(rejected) > 0 {
		streamLine(fmt.Sprintf("[WARN] Ignored %d malformed build argument(s); expected KEY=VALUE", len(rejected)))
	}
	args := []string{"build", "-t", imageTag, "-f", dockerfile}
	if noCache {
		args = append(args, "--no-cache", "--pull")
		streamLine("[STEP] Clean build requested: adding --no-cache and --pull flags.")
	}
	for _, arg := range buildArgs {
		args = append(args, "--build-arg", arg)
	}
	args = append(args, buildCtx)
	return d.runPodmanBuild(ctx, args, streamLine)
}

func (d *Deployer) runPodmanBuild(ctx context.Context, args []string, streamLine func(string)) error {
	cmd := exec.CommandContext(ctx, "podman", args...)
	d.setupCmdEnv(cmd)
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("podman build start error: %w", err)
	}
	d.streamPipes(stdout, stderr, streamLine)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("podman build failed: %w", err)
	}
	return nil
}

// buildImageWithNixpacks analyzes the repository with Nixpacks (`nixpacks build --out`),
// generates a Dockerfile without requiring a Docker daemon, and compiles it natively
// using rootless Podman.
func (d *Deployer) buildImageWithNixpacks(
	ctx context.Context,
	s Service,
	buildCtx, secretsDir, imageTag string,
	noCache bool,
	streamLine func(string),
) error {
	if _, err := exec.LookPath("nixpacks"); err != nil {
		return errors.New("nixpacks CLI is not installed on this host/container; switch to Dockerfile/Railpack or install nixpacks")
	}

	outDir := filepath.Join(secretsDir, "nixpacks-out")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return fmt.Errorf("create nixpacks output dir: %w", err)
	}

	args := []string{"build", buildCtx, "--out", outDir, "--name", imageTag}
	if cmd := strings.TrimSpace(s.InstallCmd); cmd != "" {
		args = append(args, "--install-cmd", cmd)
	}
	if cmd := strings.TrimSpace(s.BuildCmd); cmd != "" {
		args = append(args, "--build-cmd", cmd)
	}
	if cmd := strings.TrimSpace(s.StartCmd); cmd != "" {
		args = append(args, "--start-cmd", cmd)
	}
	buildArgs, _ := normalizeBuildArgs(s.BuildArgs)
	for _, arg := range buildArgs {
		args = append(args, "--env", arg)
	}

	streamLine("[STEP] Generating Nixpacks build plan & Dockerfile...")
	nxCmd := exec.CommandContext(ctx, "nixpacks", args...)
	nxStdout, _ := nxCmd.StdoutPipe()
	nxStderr, _ := nxCmd.StderrPipe()
	if err := nxCmd.Start(); err != nil {
		return fmt.Errorf("nixpacks plan start error: %w", err)
	}
	d.streamPipes(nxStdout, nxStderr, streamLine)
	if err := nxCmd.Wait(); err != nil {
		return fmt.Errorf("nixpacks plan failed: %w", err)
	}

	generatedDockerfile := filepath.Join(outDir, ".nixpacks", "Dockerfile")
	if _, err := os.Stat(generatedDockerfile); err != nil {
		return fmt.Errorf("nixpacks did not generate .nixpacks/Dockerfile: %w", err)
	}

	// Copy generated .nixpacks metadata beside context or pass -f into buildCtx
	// Note: Nixpacks Dockerfile copies relative paths from buildCtx and .nixpacks/.
	// Copy .nixpacks into a transient build dir inside secretsDir isn't needed if
	// we build from outDir when nixpacks mirrors context, or copy .nixpacks into buildCtx.
	ctxNixDir := filepath.Join(buildCtx, ".nixpacks")
	_ = os.RemoveAll(ctxNixDir)
	if err := copyDirContents(filepath.Join(outDir, ".nixpacks"), ctxNixDir); err != nil {
		return fmt.Errorf("stage .nixpacks directory: %w", err)
	}
	defer os.RemoveAll(ctxNixDir)

	streamLine(fmt.Sprintf("[STEP] Building Nixpacks container image: %s with Podman...", imageTag))
	podArgs := []string{"build", "-t", imageTag, "-f", filepath.Join(ctxNixDir, "Dockerfile")}
	if noCache {
		podArgs = append(podArgs, "--no-cache", "--pull")
	}
	for _, arg := range buildArgs {
		podArgs = append(podArgs, "--build-arg", arg)
	}
	podArgs = append(podArgs, buildCtx)
	return d.runPodmanBuild(ctx, podArgs, streamLine)
}

// buildImageWithRailpack prepares a Railpack plan (`railpack prepare`), executes
// the BuildKit frontend via `buildctl`, and loads the resulting OCI archive into Podman.
func (d *Deployer) buildImageWithRailpack(
	ctx context.Context,
	s Service,
	buildCtx, secretsDir, imageTag string,
	noCache bool,
	streamLine func(string),
) error {
	if _, err := exec.LookPath("railpack"); err != nil {
		return errors.New("railpack CLI is not installed on this host/container")
	}
	if _, err := exec.LookPath("buildctl"); err != nil {
		return errors.New("buildctl CLI is not installed on this host/container")
	}

	planDir := filepath.Join(secretsDir, "railpack-plan")
	if err := os.MkdirAll(planDir, 0755); err != nil {
		return fmt.Errorf("create railpack plan dir: %w", err)
	}
	planFile := filepath.Join(planDir, "railpack-plan.json")
	infoFile := filepath.Join(planDir, "railpack-info.json")

	prepArgs := []string{"prepare", buildCtx, "--plan-out", planFile, "--info-out", infoFile}
	if cmd := strings.TrimSpace(s.BuildCmd); cmd != "" {
		prepArgs = append(prepArgs, "--build-cmd", cmd)
	}
	if cmd := strings.TrimSpace(s.StartCmd); cmd != "" {
		prepArgs = append(prepArgs, "--start-cmd", cmd)
	}
	if dir := strings.TrimSpace(s.PublishDir); dir != "" && dir != "dist" {
		prepArgs = append(prepArgs, "--env", "RAILPACK_SPA_OUTPUT_DIR="+dir)
	}
	if cmd := strings.TrimSpace(s.InstallCmd); cmd != "" {
		prepArgs = append(prepArgs, "--env", "RAILPACK_INSTALL_CMD="+cmd)
	}
	buildArgs, _ := normalizeBuildArgs(s.BuildArgs)
	for _, arg := range buildArgs {
		prepArgs = append(prepArgs, "--env", arg)
	}

	streamLine("[STEP] Preparing Railpack build plan...")
	prepCmd := exec.CommandContext(ctx, "railpack", prepArgs...)
	pOut, _ := prepCmd.StdoutPipe()
	pErr, _ := prepCmd.StderrPipe()
	if err := prepCmd.Start(); err != nil {
		return fmt.Errorf("railpack prepare start error: %w", err)
	}
	d.streamPipes(pOut, pErr, streamLine)
	if err := prepCmd.Wait(); err != nil {
		return fmt.Errorf("railpack prepare failed: %w", err)
	}

	if rawInfo, err := os.ReadFile(infoFile); err == nil {
		var info struct {
			DetectedProviders []string `json:"detectedProviders"`
		}
		if json.Unmarshal(rawInfo, &info) == nil && len(info.DetectedProviders) > 0 {
			streamLine(fmt.Sprintf("[INFO] Railpack detected: %s", strings.Join(info.DetectedProviders, ", ")))
		}
	}

	bkHost, err := d.ensureBuildKitHost(ctx, streamLine)
	if err != nil {
		return fmt.Errorf("start BuildKit builder for Railpack: %w", err)
	}

	ociTar := filepath.Join(secretsDir, "railpack-image.tar")
	buildctlArgs := []string{
		"--addr", bkHost,
		"build",
		"--progress", "plain",
		"--frontend", "gateway.v0",
		"--opt", "source=" + railpackFrontendImage,
		"--local", "context=" + buildCtx,
		"--local", "dockerfile=" + planDir,
		"--output", fmt.Sprintf("type=docker,name=%s,dest=%s", imageTag, ociTar),
	}
	if noCache {
		buildctlArgs = append(buildctlArgs, "--no-cache")
	}

	streamLine(fmt.Sprintf("[STEP] Compiling Railpack image '%s' via rootless BuildKit...", imageTag))
	bkCmd := exec.CommandContext(ctx, "buildctl", buildctlArgs...)
	bOut, _ := bkCmd.StdoutPipe()
	bErr, _ := bkCmd.StderrPipe()
	if err := bkCmd.Start(); err != nil {
		return fmt.Errorf("buildctl start error: %w", err)
	}
	d.streamPipes(bOut, bErr, streamLine)
	if err := bkCmd.Wait(); err != nil {
		return fmt.Errorf("railpack BuildKit build failed: %w", err)
	}

	streamLine(fmt.Sprintf("[STEP] Loading compiled Railpack image '%s' into Podman...", imageTag))
	loadCmd := exec.CommandContext(ctx, "podman", "load", "-i", ociTar)
	d.setupCmdEnv(loadCmd)
	lOut, _ := loadCmd.StdoutPipe()
	lErr, _ := loadCmd.StderrPipe()
	if err := loadCmd.Start(); err != nil {
		return fmt.Errorf("podman load start error: %w", err)
	}
	d.streamPipes(lOut, lErr, streamLine)
	if err := loadCmd.Wait(); err != nil {
		return fmt.Errorf("podman load failed: %w", err)
	}
	return nil
}

// ensureBuildKitHost returns BUILDKIT_HOST if set, or ensures a rootless
// `gopod-buildkit` container is running and reachable over a shared Unix socket.
func (d *Deployer) ensureBuildKitHost(ctx context.Context, streamLine func(string)) (string, error) {
	if envHost := strings.TrimSpace(os.Getenv("BUILDKIT_HOST")); envHost != "" {
		return envHost, nil
	}

	d.buildkitMu.Lock()
	defer d.buildkitMu.Unlock()

	dataDir := d.dataDir
	if dataDir == "" {
		dataDir = "./data"
	}
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		absData = dataDir
	}
	sockDir := filepath.Join(absData, "buildkit")
	if err := os.MkdirAll(sockDir, 0700); err != nil {
		return "", fmt.Errorf("create buildkit socket dir: %w", err)
	}
	_ = os.Chmod(sockDir, 0700)
	sockPath := filepath.Join(sockDir, "buildkitd.sock")
	addr := "unix://" + sockPath

	if conn, err := net.DialTimeout("unix", sockPath, 500*time.Millisecond); err == nil { //nolint:noctx // short local probe with its own timeout
		_ = conn.Close()
		return addr, nil
	}

	hostSockDir := sockDir
	if hostDataDir := os.Getenv("HOST_DATA_DIR"); hostDataDir != "" && strings.HasPrefix(sockDir, "/app/data") {
		hostSockDir = filepath.Join(hostDataDir, strings.TrimPrefix(sockDir, "/app/data"))
	}

	streamLine("[STEP] Provisioning rootless BuildKit builder (gopod-buildkit)...")
	_ = func() error {
		rmCmd := exec.CommandContext(ctx, "podman", "rm", "-f", buildkitContainerName)
		d.setupCmdEnv(rmCmd)
		return rmCmd.Run()
	}()
	_ = os.Remove(sockPath)

	runCmd := exec.CommandContext(ctx, "podman", "run", "-d",
		"--name", buildkitContainerName,
		"--memory", "512m",
		"--cpus", "1.5",
		"--restart", "unless-stopped",
		"--security-opt", "seccomp=unconfined",
		"--security-opt", "apparmor=unconfined",
		"--security-opt", "label=disable",
		"-v", hostSockDir+":/run/buildkit",
		buildkitImage,
		"--addr", "unix:///run/buildkit/buildkitd.sock",
		"--oci-worker-no-process-sandbox",
	)
	d.setupCmdEnv(runCmd)
	if out, err := runCmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("start gopod-buildkit container: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if conn, err := net.DialTimeout("unix", sockPath, 300*time.Millisecond); err == nil { //nolint:noctx // short local probe with its own timeout
			_ = conn.Close()
			return addr, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return "", errors.New("timed out waiting for gopod-buildkit socket to become ready")
}

// buildImageStatic builds a minimal nginx:alpine image serving static assets
// (with optional SPA fallback) directly from the repository or publish directory.
func (d *Deployer) buildImageStatic(
	ctx context.Context,
	s Service,
	buildCtx, secretsDir, imageTag string,
	noCache bool,
	streamLine func(string),
) error {
	pubDir, err := resolvePublishDir(buildCtx, s.PublishDir)
	if err != nil {
		return err
	}

	containerfile := filepath.Join(secretsDir, "Static.Containerfile")
	nginxConf := filepath.Join(secretsDir, "static-nginx.conf")
	tryFiles := "$uri $uri/ =404"
	if s.SPAOutput {
		tryFiles = "$uri $uri/ /index.html"
	}
	confContent := fmt.Sprintf(`server {
    listen 80;
    server_name _;
    root /usr/share/nginx/html;
    index index.html index.htm;
    location / {
        try_files %s;
    }
}
`, tryFiles)
	if err := os.WriteFile(nginxConf, []byte(confContent), 0644); err != nil {
		return fmt.Errorf("write static nginx config: %w", err)
	}

	// Stage assets cleanly into a build stage dir so nginx.conf and pubDir sit together.
	stageDir := filepath.Join(secretsDir, "static-stage")
	_ = os.RemoveAll(stageDir)
	if err := os.MkdirAll(filepath.Join(stageDir, "html"), 0755); err != nil {
		return err
	}
	if err := copyDirContents(pubDir, filepath.Join(stageDir, "html")); err != nil {
		return fmt.Errorf("stage static files: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stageDir, "default.conf"), []byte(confContent), 0644); err != nil {
		return err
	}

	dfContent := `FROM docker.io/library/nginx:alpine
COPY default.conf /etc/nginx/conf.d/default.conf
COPY html /usr/share/nginx/html
EXPOSE 80
`
	if err := os.WriteFile(containerfile, []byte(dfContent), 0644); err != nil {
		return fmt.Errorf("write static Containerfile: %w", err)
	}

	streamLine(fmt.Sprintf("[STEP] Packaging static site image '%s' (publishDir=%s, spa=%t)...", imageTag, pubDir, s.SPAOutput))
	args := []string{"build", "-t", imageTag, "-f", containerfile}
	if noCache {
		args = append(args, "--no-cache", "--pull")
	}
	args = append(args, stageDir)
	return d.runPodmanBuild(ctx, args, streamLine)
}

func resolvePublishDir(buildCtx, raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." {
		return buildCtx, nil
	}
	if strings.Contains(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("invalid publish directory %q: must stay inside build context", raw)
	}
	target := filepath.Clean(filepath.Join(buildCtx, clean))
	rel, err := filepath.Rel(buildCtx, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid publish directory %q: escapes build context", raw)
	}
	resolvedCtx, err := filepath.EvalSymlinks(buildCtx)
	if err != nil {
		return "", fmt.Errorf("resolve build context: %w", err)
	}
	if info, err := os.Stat(target); err == nil && info.IsDir() {
		resolvedTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			return "", fmt.Errorf("invalid publish directory %q: could not resolve path", raw)
		}
		resolvedRel, err := filepath.Rel(resolvedCtx, resolvedTarget)
		if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("invalid publish directory %q: symlink escapes build context", raw)
		}
		return resolvedTarget, nil
	}
	// If default "dist" doesn't exist in a plain HTML repo, fall back cleanly to buildCtx
	// when index.html is present at root.
	if clean == "dist" {
		indexPath := filepath.Join(buildCtx, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			resolvedIndex, rErr := filepath.EvalSymlinks(indexPath)
			if rErr == nil {
				idxRel, relErr := filepath.Rel(resolvedCtx, resolvedIndex)
				if relErr == nil && idxRel != ".." && !strings.HasPrefix(idxRel, ".."+string(filepath.Separator)) {
					return resolvedCtx, nil
				}
			}
		}
	}
	return "", fmt.Errorf("publish directory %q not found in repository", raw)
}

func copyDirContents(src, dst string) error {
	resolvedSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		return fmt.Errorf("resolve static publish source: %w", err)
	}
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			relSym, _ := filepath.Rel(src, path)
			return fmt.Errorf("symlink %q is not permitted in static publish directory", relSym)
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if entry.Name() == ".git" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		resolvedPath, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		resolvedRel, err := filepath.Rel(resolvedSrc, resolvedPath)
		if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("path %q escapes static publish source directory", rel)
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0644)
	})
}
