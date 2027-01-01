package deployer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/quadlet"
)

// deployQuadlet writes Quadlet systemd units and generates declarative services.
func (d *Deployer) deployQuadlet(ctx context.Context, s Service, depID, trigger string, logLine func(string)) (*DeployResult, error) {
	quadletDir := filepath.Join(d.dataDir, "quadlets")
	_ = os.MkdirAll(quadletDir, 0755)

	cleanName := QuadletUnitName(s)
	commitHash, commitMsg := d.quadletGitMetadata(ctx, s)
	content := d.prepareQuadletContent(ctx, s, cleanName)

	// Split bundle into individual unit files (.pod and .container)
	files := SplitQuadletUnits(content, cleanName)

	// 1. Validate Image strictly across container units + defense-in-depth privilege check
	for fname, uContent := range files {
		if strings.HasSuffix(fname, ".container") {
			parsed := ParseQuadlet(uContent)
			if s.RestrictPrivileged && (parsed.Privileged || (s.Advanced != nil && s.Advanced.Security.Privileged)) {
				errMsg := fmt.Sprintf("unit '%s' requests privileged execution, which is blocked by service security policy", fname)
				logLine(fmt.Sprintf("[ERROR] %s", errMsg))
				return nil, fmt.Errorf("%s", errMsg)
			}
			img := parsed.Image
			if img == "" {
				img = s.Image
			}
			if err := ValidateContainerImage(img); err != nil {
				// Fallback to compose extraction
				if s.ComposeYaml != "" {
					if extImg := ExtractFirstImageFromCompose(s.ComposeYaml); extImg != "" {
						img = extImg
					}
				}
			}
			if err := ValidateContainerImage(img); err != nil {
				logLine(fmt.Sprintf("[ERROR] Invalid container image in '%s': %v", fname, err))
				return nil, fmt.Errorf("invalid container image identifier: must not be a compose file or path")
			}
			logLine(fmt.Sprintf("[INFO] Unit '%s': image '%s' validated.", fname, img))
		}
	}

	// 2. Pre-flight Dry-Run validation
	logLine("[INFO] Running pre-flight Quadlet validation...")
	valid, dryOut, dryMode, err := ValidateQuadletFilesWithMode(files)
	if !valid || err != nil {
		logLine(fmt.Sprintf("[ERROR] Pre-flight Quadlet validation (%s) rejected: %v\n%s", dryMode, err, dryOut))
		return nil, fmt.Errorf("pre-flight Quadlet validation failed: %w", err)
	}
	if dryMode == "binary" {
		logLine("[OK] Quadlet syntax verified by podman systemd generator (quadlet -dryrun).")
	} else {
		logLine("[OK] Quadlet syntax verified via AST validator (host quadlet binary unavailable).")
	}
	if trimmed := strings.TrimSpace(dryOut); trimmed != "" {
		if len(trimmed) > 2000 {
			trimmed = trimmed[:2000] + "…[truncated]"
		}
		logLine(fmt.Sprintf("[INFO] Quadlet dry-run detail: %s", trimmed))
	}

	// 3. Pre-flight Ghost Container & Unit cleanup (prevent conflict exit code 125 and systemd auto-restart races)
	d.cleanPreflightConflicts(ctx, s, logLine)

	// 4. Determine the systemd user quadlet search path and purge space-polluted unit files
	systemdQuadletDir := quadlet.Dir()
	if systemdQuadletDir != "" {
		_ = os.MkdirAll(systemdQuadletDir, 0755)
		if s.Name != cleanName {
			_ = os.Remove(filepath.Join(systemdQuadletDir, s.Name+".container"))
			_ = os.Remove(filepath.Join(systemdQuadletDir, s.Name+".pod"))
		}
		if entries, err := os.ReadDir(systemdQuadletDir); err == nil {
			for _, entry := range entries {
				eName := entry.Name()
				if strings.Contains(eName, " ") && (strings.HasSuffix(eName, ".container") || strings.HasSuffix(eName, ".pod")) {
					cleanSlug := SanitizeQuadletSlug(strings.TrimSuffix(strings.TrimSuffix(eName, ".container"), ".pod"))
					if cleanSlug == cleanName {
						_ = os.Remove(filepath.Join(systemdQuadletDir, eName))
					}
				}
			}
		}
	}

	// 5. Write unit files to disk in deterministic order
	var primaryServiceName string
	var podMemberServices []string

	fileNames := make([]string, 0, len(files))
	for fname := range files {
		fileNames = append(fileNames, fname)
	}
	sort.Strings(fileNames)

	for _, fname := range fileNames {
		uContent := files[fname]
		// Local data backup. Unit files embed real env values, so they stay
		// owner-only; chmod also fixes files written by older builds.
		backupPath := filepath.Join(quadletDir, fname)
		if err := writeFileAtomic(backupPath, []byte(uContent), 0600); err != nil {
			logLine(fmt.Sprintf("[WARN] Failed to stage unit backup '%s': %v", fname, err))
		} else {
			logLine(fmt.Sprintf("[INFO] Quadlet artifact staged: %s", backupPath))
		}

		if systemdQuadletDir != "" {
			_ = os.MkdirAll(systemdQuadletDir, 0755)
			userFile := filepath.Join(systemdQuadletDir, fname)
			if err := writeFileAtomic(userFile, []byte(uContent), 0600); err != nil {
				logLine(fmt.Sprintf("[ERROR] Failed to write unit '%s': %v", fname, err))
				return nil, err
			}
			logLine(fmt.Sprintf("[INFO] Written unit to %s", userFile))
		}

		if strings.HasSuffix(fname, ".pod") {
			basePod := strings.TrimSuffix(fname, ".pod")
			primaryServiceName = fmt.Sprintf("%s-pod.service", basePod)
		} else if strings.HasSuffix(fname, ".container") {
			baseMember := strings.TrimSuffix(fname, ".container")
			podMemberServices = append(podMemberServices, fmt.Sprintf("%s.service", baseMember))
		}
	}

	// 5b. Sync <unit>.env (0600) so EnvironmentFile= references stay aligned with the Environment tab
	if err := d.syncQuadletEnvFile(s, cleanName, quadletDir, systemdQuadletDir, files, logLine); err != nil {
		return nil, err
	}

	if primaryServiceName == "" && len(podMemberServices) > 0 {
		primaryServiceName = podMemberServices[0]
		podMemberServices = podMemberServices[1:]
	} else if primaryServiceName == "" {
		primaryServiceName = fmt.Sprintf("%s.service", cleanName)
	}
	emitEngineEventSafe(ctx, "info", "service", s.ID, s.ProjectID, "engine", "quadlet.units_written",
		fmt.Sprintf("Quadlet units written for service '%s': %d file(s), primary %s", s.Name, len(files), primaryServiceName),
		map[string]any{"service": s.Name, "files": len(files), "primary": primaryServiceName, "dir": systemdQuadletDir})

	// 6. Pull all unique container images across units first with streaming progress
	var mainImages []string
	seenImgs := map[string]bool{}
	for _, fname := range fileNames {
		p := ParseQuadlet(files[fname])
		if p.Image != "" && !seenImgs[p.Image] {
			seenImgs[p.Image] = true
			mainImages = append(mainImages, p.Image)
		}
	}
	if len(mainImages) == 0 {
		fallbackImg := strings.TrimSpace(s.Image)
		if fallbackImg == "" {
			fallbackImg = "docker.io/library/nginx:alpine"
		}
		mainImages = append(mainImages, fallbackImg)
	}
	mainImage := mainImages[0]

	reg := d.resolveRegistry(ctx, s)
	if reg != nil {
		logLine(fmt.Sprintf("[INFO] Authenticating with registry '%s' (%s)...", reg.Name, reg.Username))
	}
	for _, img := range mainImages {
		hasImage := false
		if d.podmanClient != nil {
			chkCmd := exec.CommandContext(ctx, "podman", "image", "exists", img)
			d.setupCmdEnv(chkCmd)
			if err := chkCmd.Run(); err == nil {
				hasImage = true
			}
		}

		shouldPull := !hasImage || trigger == "pull" || trigger == "force-pull" || trigger == "update"
		if shouldPull {
			logLine(fmt.Sprintf("[STEP] Pulling container image '%s'...", img))
			if err := d.pullImage(ctx, img, reg, logLine); err != nil {
				logLine(fmt.Sprintf("[ERROR] Failed to pull image '%s': %v", img, err))
				return nil, fmt.Errorf("pull image %q failed: %w", img, err)
			}
		} else {
			logLine(fmt.Sprintf("[INFO] Container image '%s' is cached locally. Reusing existing image.", img))
		}
	}

	// 7. Reload systemd daemon and activate service (native binary or
	// D-Bus user bus when the engine runs containerized with the host bus).
	systemdSuccess := false
	if d.hasUserManager() {
		logLine("[STEP] Executing: systemctl --user daemon-reload...")
		if out, err := d.systemctlUser(ctx, "daemon-reload"); err != nil {
			logLine(fmt.Sprintf("[WARN] daemon-reload notice: %v (%s)", err, strings.TrimSpace(out)))
		}

		// Reset failed counter so clean start is permitted
		_, _ = d.systemctlUser(ctx, "reset-failed", primaryServiceName)

		logLine(fmt.Sprintf("[STEP] Activating systemd service: %s...", primaryServiceName))
		if out, err := d.systemctlUser(ctx, "restart", primaryServiceName); err != nil {
			detail := d.formatSystemdStartFailure(ctx, primaryServiceName, err, out, logLine)
			logLine(fmt.Sprintf("[ERROR] %s", detail))
			return nil, fmt.Errorf("%s", detail)
		}

		// Also start member services if part of a Pod or multi-container stack bundle and fail if any member cannot start
		var memberErrs []string
		for _, memberSvc := range podMemberServices {
			_, _ = d.systemctlUser(ctx, "reset-failed", memberSvc)
			if out, err := d.systemctlUser(ctx, "restart", memberSvc); err != nil {
				detail := d.formatSystemdStartFailure(ctx, memberSvc, err, out, logLine)
				logLine(fmt.Sprintf("[ERROR] Member service '%s': %s", memberSvc, detail))
				memberErrs = append(memberErrs, fmt.Sprintf("%s: %s", memberSvc, detail))
			} else {
				logLine(fmt.Sprintf("[OK] Member service '%s' restarted under systemd.", memberSvc))
			}
		}
		if len(memberErrs) > 0 {
			return nil, fmt.Errorf("pod member unit restart failed: %s", strings.Join(memberErrs, "; "))
		}

		systemdSuccess = true
		logLine(fmt.Sprintf("[OK] Service '%s' activated successfully under systemd user supervisor.", primaryServiceName))
		logLine(fmt.Sprintf("[INFO] Supervisor path taken: systemd user manager (primary=%s members=%v).", primaryServiceName, podMemberServices))
		emitEngineEventSafe(ctx, "info", "service", s.ID, s.ProjectID, "engine", "quadlet.systemd_activate",
			fmt.Sprintf("Quadlet units activated via systemd: primary %s members %v", primaryServiceName, podMemberServices), map[string]any{"primary": primaryServiceName, "members": podMemberServices, "dir": systemdQuadletDir})
	}

	deployedContName := cleanName
	if primaryServiceName != "" {
		deployedContName = strings.TrimSuffix(primaryServiceName, ".service")
		deployedContName = strings.TrimSuffix(deployedContName, "-pod")
	}

	if !systemdSuccess {
		// No systemd user manager reachable at all (neither binary nor
		// D-Bus user bus): host-side activation is impossible from here.
		// Keep traffic alive by serving the units as direct containers,
		// and say so explicitly instead of claiming supervision.
		logLine("[INFO] No systemd user manager reachable from the engine.")
		logLine("[INFO] Supervisor path taken: fallback-direct (no systemd user manager; serving units as plain podman containers).")
		logLine(fmt.Sprintf("[INFO] Quadlet unit written to: %s", systemdQuadletDir))
		emitEngineEventSafe(ctx, "warn", "service", s.ID, s.ProjectID, "engine", "quadlet.fallback_direct",
			fmt.Sprintf("No systemd user manager; quadlet units served directly (%s)", systemdQuadletDir), map[string]any{"dir": systemdQuadletDir})
		if err := d.runQuadletUnitsDirectly(ctx, s, files, logLine); err != nil {
			logLine(fmt.Sprintf("[ERROR] Direct fallback failed: %v", err))
			emitEngineEventSafe(ctx, "error", "service", s.ID, s.ProjectID, "engine", "quadlet.fallback_failed",
				fmt.Sprintf("Direct fallback failed: %v", err), nil)
			return nil, err
		}
		emitEngineEventSafe(ctx, "info", "service", s.ID, s.ProjectID, "engine", "quadlet.fallback_ok",
			fmt.Sprintf("Quadlet units served by direct containers (systemd unsupervised, image %s)", mainImage), map[string]any{"image": mainImage})
		fallbackMsg := fmt.Sprintf("Quadlet unit compiled; served by direct container, systemd unsupervised (%s)", mainImage)
		version := "quadlet"
		if commitHash != "" {
			version = commitHash
		}
		if commitMsg != "" {
			fallbackMsg = commitMsg
		}
		return &DeployResult{
			ContainerName: deployedContName,
			CommitHash:    commitHash,
			CommitMessage: fallbackMsg,
			Image:         mainImage,
			Version:       version,
		}, nil
	}

	successMsg := fmt.Sprintf("Quadlet unit compiled and activated (%s)", mainImage)
	version := "quadlet"
	if commitHash != "" {
		version = commitHash
	}
	if commitMsg != "" {
		successMsg = commitMsg
	}
	return &DeployResult{
		ContainerName: deployedContName,
		CommitHash:    commitHash,
		CommitMessage: successMsg,
		Image:         mainImage,
		Version:       version,
	}, nil
}

// quadletPublishPorts extracts canonical "[IP:]host:container[/udp]"
// PublishPort bindings from a unit body, preserving non-default bind IPs.
func quadletPublishPorts(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		kv := strings.SplitN(trimmed, "=", 2)
		if len(kv) != 2 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(kv[0]), "PublishPort") {
			continue
		}
		raw := strings.Trim(strings.TrimSpace(kv[1]), "\"'")
		if entry := canonicalPortBinding(raw); entry != "" {
			if !seen[entry] {
				seen[entry] = true
				out = append(out, entry)
			}
		}
	}
	return out
}

// runQuadletUnitsDirectly serves Quadlet units as plain podman containers.
// Used only when no systemd user manager is reachable (containerized engine):
// .pod units become real pods (ports on infra), .container members join them,
// standalone units run with their own published ports.
func (d *Deployer) runQuadletUnitsDirectly(ctx context.Context, s Service, files map[string]string, logLine func(string)) error {
	if d.podmanClient == nil {
		return fmt.Errorf("podman client unavailable")
	}
	_ = d.podmanClient.EnsureNetwork(ctx, "gopod-net")

	// Deterministic order: pods first, then members, then standalone.
	names := make([]string, 0, len(files))
	for fname := range files {
		names = append(names, fname)
	}
	sort.Strings(names)

	newPods := map[string]bool{}
	ensurePod := func(podName string, ports []string) error {
		if newPods[podName] {
			return nil
		}
		if _, err := d.podmanClient.InspectPod(ctx, podName); err != nil {
			logLine(fmt.Sprintf("[STEP] Creating fallback pod '%s' with ports %v...", podName, ports))
			if _, err := d.podmanClient.CreatePod(ctx, podman.CreatePodOptions{
				Name:    podName,
				Ports:   ports,
				Network: "gopod-net",
				Labels: map[string]string{
					"io.gopod.service": s.ID,
					"io.gopod.project": s.ProjectID,
				},
			}); err != nil && !strings.Contains(err.Error(), "already exists") {
				return err
			}
		} else {
			_ = d.podmanClient.StartPod(ctx, podName)
		}
		newPods[podName] = true
		return nil
	}

	// Pass 1: materialize .pod units (infra owns PublishPort).
	for _, fname := range names {
		if !strings.HasSuffix(fname, ".pod") {
			continue
		}
		content := files[fname]
		podName := strings.TrimSuffix(extractDirective(content, "PodName"), ".pod")
		if podName == "" {
			podName = strings.TrimSuffix(filepath.Base(fname), ".pod")
		}
		if err := ensurePod(podName, quadletPublishPorts(content)); err != nil {
			return fmt.Errorf("fallback pod '%s': %w", podName, err)
		}
	}

	// Pass 2: run .container units.
	pulled := map[string]bool{}
	ensureImage := func(image string) {
		if image == "" || pulled[image] {
			return
		}
		pulled[image] = true
		chkCmd := exec.CommandContext(ctx, "podman", "image", "exists", image)
		d.setupCmdEnv(chkCmd)
		if err := chkCmd.Run(); err != nil {
			logLine(fmt.Sprintf("[STEP] Pulling container image '%s'...", image))
			_ = d.pullImage(ctx, image, d.resolveRegistry(ctx, s), logLine)
		}
	}

	for _, fname := range names {
		if !strings.HasSuffix(fname, ".container") {
			continue
		}
		content := files[fname]
		parsed := ParseQuadlet(content)
		if parsed.Image == "" {
			return fmt.Errorf("unit '%s' has no Image directive", fname)
		}
		cName := parsed.ContainerName
		if cName == "" {
			cName = strings.TrimSuffix(filepath.Base(fname), ".container")
		}
		ensureImage(parsed.Image)

		targetPod := ""
		var ports []string
		network := parsed.Network
		if network == "" {
			network = "gopod-net"
		}
		if strings.TrimSpace(parsed.Pod) != "" {
			targetPod = strings.TrimSuffix(strings.TrimSpace(parsed.Pod), ".pod")
			if _, err := d.podmanClient.InspectPod(ctx, targetPod); err != nil {
				if err := ensurePod(targetPod, quadletPublishPorts(content)); err != nil {
					return err
				}
			}
			ports = nil
			network = ""
		} else {
			ports = quadletPublishPorts(content)
		}

		var cmdArgs []string
		if strings.TrimSpace(parsed.Command) != "" {
			cmdArgs = strings.Fields(parsed.Command)
		}
		envMap := map[string]string{}
		// 1. Merge Environment tab variables (single source of truth for EnvironmentFile=)
		for _, ev := range s.EnvVars {
			k := strings.TrimSpace(ev.Key)
			if k != "" && !strings.HasPrefix(k, "#") {
				envMap[k] = ev.Value
			}
		}
		// 2. Load any readable EnvironmentFile= entries referenced by the unit
		for _, ef := range parsed.EnvironmentFiles {
			for k, v := range readEnvFileMap(ef) {
				envMap[k] = v
			}
		}
		// 3. Inline Environment= directives take highest precedence
		for k, v := range parsed.Env {
			envMap[k] = v
		}
		restart := ""
		if r := strings.ToLower(strings.TrimSpace(parsed.RestartPolicy)); r == "always" || r == "no" || r == "unless-stopped" || strings.HasPrefix(r, "on-failure") {
			restart = r
		}
		var secOpts []string
		userNS := parsed.UserNS
		privileged := parsed.Privileged
		capAdd := parsed.CapAdd
		capDrop := parsed.CapDrop
		devices := parsed.Devices
		pidsLimit := 0
		memSwap := ""
		if parsed.NoNewPrivileges {
			secOpts = append(secOpts, "no-new-privileges")
		}
		if parsed.SecurityLabelDisable {
			secOpts = append(secOpts, "label=disable")
		}
		if s.Advanced != nil {
			if userNS == "" && s.Advanced.Runtime.UserNamespace != "" && s.Advanced.Runtime.UserNamespace != "default" && s.Advanced.Runtime.UserNamespace != "none" {
				userNS = s.Advanced.Runtime.UserNamespace
			}
			if !privileged {
				privileged = s.Advanced.Security.Privileged
			}
			if len(capAdd) == 0 {
				capAdd = s.Advanced.Security.CapAdd
			}
			if len(capDrop) == 0 {
				capDrop = s.Advanced.Security.CapDrop
			}
			if len(devices) == 0 {
				devices = s.Advanced.Runtime.Devices
			}
			pidsLimit = s.Advanced.Resources.PIDsLimit
			if swap, swapErr := podman.NormalizeMemorySwap(s.Advanced.Resources.SwapLimit); swapErr == nil {
				memSwap = swap
			}
			if s.Advanced.Security.NoNewPrivileges && !parsed.NoNewPrivileges {
				secOpts = append(secOpts, "no-new-privileges")
			}
			rawLabel := strings.TrimSpace(s.Advanced.Security.SELinuxLabel)
			if rawLabel != "" && rawLabel != "container_file_t" {
				if rawLabel == "disable" || rawLabel == "disabled" || rawLabel == "label=disable" {
					if !parsed.SecurityLabelDisable {
						secOpts = append(secOpts, "label=disable")
					}
				} else if strings.HasPrefix(rawLabel, "label=") {
					secOpts = append(secOpts, rawLabel)
				} else {
					secOpts = append(secOpts, fmt.Sprintf("label=type:%s", rawLabel))
				}
			}
			if prof := strings.TrimSpace(s.Advanced.Security.AppArmorProfile); prof != "" {
				if prof == "unconfined" || prof == "disable" || prof == "disabled" {
					secOpts = append(secOpts, "apparmor=unconfined")
				} else {
					secOpts = append(secOpts, fmt.Sprintf("apparmor=%s", prof))
				}
			}
		}

		logLine(fmt.Sprintf("[STEP] Starting fallback container '%s' (image: %s)...", cName, parsed.Image))
		fallbackOpts := podman.RunContainerOptions{
			Name:    cName,
			Image:   parsed.Image,
			Command: cmdArgs,
			Pod:     targetPod,
			Ports:   ports,
			Env:     envMap,
			Network: network,
			Labels: map[string]string{
				"io.gopod.service": s.ID,
				"io.gopod.project": s.ProjectID,
				"io.gopod.name":    s.Name,
			},
			CPULimit:      s.CPULimit,
			MemoryLimit:   s.MemoryLimit,
			PidsLimit:     pidsLimit,
			MemorySwap:    memSwap,
			UserNS:        userNS,
			Privileged:    privileged,
			CapAdd:        capAdd,
			CapDrop:       capDrop,
			Devices:       devices,
			SecurityOpt:   secOpts,
			RestartPolicy: restart,
			Volumes:       parsed.Volumes,
		}
		logLine(fmt.Sprintf("[INFO] Equivalent: %s", sanitizedPodmanRunArgs(fallbackOpts, SecretEnvKeySet(s))))
		if _, err := d.podmanClient.RunContainer(ctx, fallbackOpts); err != nil {
			logLine(fmt.Sprintf("[ERROR] Fallback container '%s' run failed: %v", cName, err))
			d.enrichRunFailure(ctx, cName, err, logLine)
			emitEngineEventSafe(ctx, "error", "service", s.ID, s.ProjectID, "engine", "quadlet.fallback_container_failed",
				fmt.Sprintf("Fallback container '%s' failed: %v", cName, err), map[string]any{"container": cName, "image": parsed.Image, "pod": targetPod})
			return fmt.Errorf("fallback container '%s': %w", cName, err)
		}
		logLine(fmt.Sprintf("[OK] Fallback container '%s' is up.", cName))
		logLine(fmt.Sprintf("[OK] Fallback start result: container='%s' image='%s' pod='%s' network='%s' ports=%v.", cName, parsed.Image, targetPod, network, ports))
	}
	return nil
}

// DescribeQuadletSupervision reports the primary systemd unit for a service,
// where its file was written, and whether the host user manager has it active.
func (d *Deployer) DescribeQuadletSupervision(s Service) (unitService, unitFile string, active bool) {
	cleanName := QuadletUnitName(s)
	var content string
	if s.Type == "pod" {
		// Status probe runs on every GET: describe the .pod unit directly
		// instead of asking the repo for the member list.
		content = buildPodQuadletUnit(s, PodNameForService(s), extractPodPorts(s))
	} else {
		content = d.prepareQuadletContent(context.Background(), s, cleanName)
	}
	files := SplitQuadletUnits(content, cleanName)
	if len(files) == 0 {
		return "", "", false
	}
	ordered := make([]string, 0, len(files))
	for fname := range files {
		ordered = append(ordered, fname)
	}
	sort.Strings(ordered)
	primaryFile := ""
	for _, fname := range ordered {
		if strings.HasSuffix(fname, ".pod") {
			primaryFile = fname
			break
		}
	}
	if primaryFile == "" {
		for _, fname := range ordered {
			if strings.HasSuffix(fname, ".container") {
				primaryFile = fname
				break
			}
		}
	}
	if primaryFile == "" {
		primaryFile = ordered[0]
	}
	stem := strings.TrimSuffix(primaryFile, filepath.Ext(primaryFile))
	if strings.HasSuffix(primaryFile, ".pod") {
		unitService = fmt.Sprintf("%s-pod.service", stem)
	} else {
		unitService = fmt.Sprintf("%s.service", stem)
	}

	systemdDir := quadlet.Dir()
	if systemdDir != "" {
		unitFile = filepath.Join(systemdDir, primaryFile)
		// Present host-style (~/...) instead of the engine-container home:
		// the systemd dir is bind-mounted to the host user systemd dir.
		if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
			if rel, err := filepath.Rel(homeDir, unitFile); err == nil && !strings.HasPrefix(rel, "..") {
				unitFile = filepath.Join("~", rel)
			}
		}
	}
	return unitService, unitFile, d.isUnitActive(context.Background(), unitService)
}

// preferredJournalUnitNames derives the concrete systemd unit names generated
// for this service's Quadlet bundle (e.g. "<id>-admin.service",
// "<id>-api.service", ...). These are the real units journalctl must target;
// bare Compose member names like "portal.service" do not exist as systemd user
// units for a Quadlet stack.
func preferredJournalUnitNames(s Service) []string {
	seen := make(map[string]bool)
	var names []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	if strings.TrimSpace(s.QuadletConfig) != "" {
		units := SplitQuadletUnits(s.QuadletConfig, QuadletUnitName(s))
		for fname := range units {
			switch {
			case strings.HasSuffix(fname, ".container"):
				add(strings.TrimSuffix(fname, ".container") + ".service")
			case strings.HasSuffix(fname, ".pod"):
				base := strings.TrimSuffix(fname, ".pod")
				if strings.HasPrefix(base, "pod_") {
					add(strings.TrimPrefix(base, "pod_") + "-pod.service")
				} else {
					add(base + "-pod.service")
				}
			}
		}
	}
	// Compose-imported Quadlet stacks often keep only ComposeYaml, not the
	// generated QuadletConfig. Derive real member units from the stack prefix.
	if len(names) == 0 && strings.TrimSpace(s.ComposeYaml) != "" {
		prefix := SanitizeQuadletSlug(s.ID)
		if prefix == "" {
			prefix = QuadletUnitName(s)
		}
		for _, member := range ExtractAllComposeWorkloadNames(s.ComposeYaml) {
			clean := SanitizeQuadletSlug(member)
			if clean == "" {
				continue
			}
			add(prefix + "-" + clean + ".service")
		}
	}
	sort.Strings(names)
	return names
}

// GetServiceJournal fetches systemd journalctl entries for the service unit.
func (d *Deployer) GetServiceJournal(ctx context.Context, s Service, lines int) (string, error) {
	if lines <= 0 {
		lines = 100
	}
	unitName := QuadletUnitName(s)

	if _, err := exec.LookPath("journalctl"); err != nil {
		type ownedEntry struct {
			name string
			id   string
		}
		var owned []ownedEntry
		if d.podmanClient != nil {
			if containers, listErr := d.podmanClient.GetContainers(ctx); listErr == nil {
				for _, c := range containers {
					if !containerOwnedBy(c, s) {
						continue
					}
					cName := c.ID
					if len(c.Names) > 0 {
						cName = strings.TrimPrefix(c.Names[0], "/")
					}
					owned = append(owned, ownedEntry{name: cName, id: c.ID})
				}
				sort.Slice(owned, func(i, j int) bool { return owned[i].name < owned[j].name })
				if len(owned) > 10 {
					owned = owned[:10]
				}
			}
		}

		preferred := preferredJournalUnitNames(s)
		if len(preferred) == 0 && len(owned) > 0 {
			for _, entry := range owned {
				preferred = append(preferred, entry.name+".service")
			}
		}
		cands := preferred
		if len(cands) == 0 {
			cands = getQuadletCandidateUnitNames(s, unitName)
		}
		primaryUnit := fmt.Sprintf("%s.service", unitName)
		if len(cands) > 0 {
			primaryUnit = cands[0]
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "[systemd] Host journalctl is not available inside the containerized GOPOD engine.\n")
		fmt.Fprintf(&sb, "[systemd] Run on the host to inspect the full systemd user journal:\n")
		fmt.Fprintf(&sb, "  journalctl --user -u %s -n %d --no-pager\n", primaryUnit, lines)
		if len(preferred) > 1 {
			fmt.Fprintf(&sb, "[systemd] Member units: %s\n", strings.Join(preferred, ", "))
		}

		if len(owned) > 0 {
			// Split the requested tail budget across members so the
			// fallback respects `tail` instead of dumping ~20+ lines
			// from every container in the stack.
			perContainerLines := lines
			if len(owned) > 1 {
				perContainerLines = lines / len(owned)
				if perContainerLines < 1 {
					perContainerLines = 1
				}
			}
			var sections []string
			for _, entry := range owned {
				logs, logErr := d.podmanClient.GetContainerLogsWithOptions(ctx, entry.id, perContainerLines, true)
				if logErr != nil || strings.TrimSpace(logs) == "" {
					continue
				}
				trimmed := strings.TrimSpace(logs)
				if len(owned) > 1 {
					sections = append(sections, fmt.Sprintf("--- %s ---\n%s", entry.name, trimmed))
				} else {
					sections = append(sections, trimmed)
				}
			}
			if len(sections) > 0 {
				fmt.Fprintf(&sb, "\n[systemd] Showing recent Podman container logs as fallback (%d trailing line(s) per member across %d member(s)):\n", perContainerLines, len(owned))
				sb.WriteString(strings.Join(sections, "\n\n"))
			}
		}
		return sb.String(), nil
	}

	preferred := preferredJournalUnitNames(s)
	cands := append(append([]string{}, preferred...), getQuadletCandidateUnitNames(s, unitName)...)
	for _, cand := range cands {
		cmd := exec.CommandContext(ctx, "journalctl", "--user", "-u", cand, "-n", strconv.Itoa(lines), "--no-pager")
		d.setupCmdEnv(cmd)
		out, err := cmd.CombinedOutput()
		if err == nil && len(strings.TrimSpace(string(out))) > 0 {
			return string(out), nil
		}
	}

	// Fallback to primary unit name
	cmd := exec.CommandContext(ctx, "journalctl", "--user", "-u", fmt.Sprintf("%s.service", unitName), "-n", strconv.Itoa(lines), "--no-pager")
	d.setupCmdEnv(cmd)
	out, _ := cmd.CombinedOutput()
	return string(out), nil
}

// syncQuadletEnvFile writes or removes <cleanName>.env (0600) in both the
// local backup directory and systemd user quadlet directory. When s.EnvVars is
// empty but a unit file still references <cleanName>.env, an empty 0600 file
// is written so systemd/Podman does not fail on a missing EnvironmentFile=.
func (d *Deployer) syncQuadletEnvFile(s Service, cleanName, quadletDir, systemdQuadletDir string, files map[string]string, logLine func(string)) error {
	// 1. Sync per-member <memberSlug>.env files for multi-container Compose stacks so
	// each container receives ONLY its own Compose `environment:` block interpolated
	// against the service's Environment tab (preventing cross-container key collisions
	// like APP_NAME or PORT while keeping .container files free of inline Environment=).
	if strings.TrimSpace(s.ComposeYaml) != "" {
		allSvcs := activeComposeServices(s.ComposeYaml)
		if len(allSvcs) > 1 {
			svcPrefix := SanitizeQuadletSlug(s.ID)
			if svcPrefix == "" {
				svcPrefix = cleanName
			}
			envMap := buildServiceEnvMap(s)
			for _, svc := range allSvcs {
				if len(svc.Environment) == 0 {
					continue
				}
				memberSlug := quadletComposeMemberSlug(svcPrefix, svc)
				memberEnvName := fmt.Sprintf("%s.env", memberSlug)
				memberVars := resolveComposeMemberEnvVars(svc.Environment, envMap)
				mContent, mCount, mErr := formatComposeEnvFile(memberVars)
				if mErr != nil {
					if logLine != nil {
						logLine(fmt.Sprintf("[ERROR] Invalid environment variables for member '%s': %v", memberSlug, mErr))
					}
					return fmt.Errorf("invalid environment variables for member %q: %w", memberSlug, mErr)
				}
				if err := writeFileAtomic(filepath.Join(quadletDir, memberEnvName), []byte(mContent), 0600); err != nil && logLine != nil {
					logLine(fmt.Sprintf("[WARN] Failed to stage member env backup '%s': %v", memberEnvName, err))
				}
				if systemdQuadletDir != "" {
					_ = os.MkdirAll(systemdQuadletDir, 0755)
					mUserPath := filepath.Join(systemdQuadletDir, memberEnvName)
					if err := writeFileAtomic(mUserPath, []byte(mContent), 0600); err != nil {
						if logLine != nil {
							logLine(fmt.Sprintf("[ERROR] Failed to write member EnvironmentFile '%s': %v", mUserPath, err))
						}
						return fmt.Errorf("write member EnvironmentFile %q: %w", memberEnvName, err)
					}
					if logLine != nil {
						logLine(fmt.Sprintf("[INFO] Written member EnvironmentFile %s (%d variables, mode 0600)", mUserPath, mCount))
					}
				}
			}
		}
	}

	envFileName := fmt.Sprintf("%s.env", cleanName)
	backupEnvPath := filepath.Join(quadletDir, envFileName)
	var userEnvPath string
	if systemdQuadletDir != "" {
		userEnvPath = filepath.Join(systemdQuadletDir, envFileName)
	}

	envFileReferenced := false
	for _, uContent := range files {
		for _, ef := range ParseQuadlet(uContent).EnvironmentFiles {
			if filepath.Base(strings.TrimSpace(ef)) == envFileName {
				envFileReferenced = true
				break
			}
		}
		if envFileReferenced {
			break
		}
	}

	if len(s.EnvVars) == 0 {
		if !envFileReferenced {
			_ = os.Remove(backupEnvPath)
			if userEnvPath != "" {
				_ = os.Remove(userEnvPath)
			}
			return nil
		}
		_ = writeFileAtomic(backupEnvPath, []byte(""), 0600)
		if userEnvPath != "" {
			_ = os.MkdirAll(systemdQuadletDir, 0755)
			if err := writeFileAtomic(userEnvPath, []byte(""), 0600); err != nil {
				return fmt.Errorf("write empty Quadlet EnvironmentFile: %w", err)
			}
		}
		return nil
	}

	envContent, countVars, err := formatComposeEnvFile(s.EnvVars)
	if err != nil {
		if logLine != nil {
			logLine(fmt.Sprintf("[ERROR] Invalid environment variables for Quadlet EnvironmentFile: %v", err))
		}
		return fmt.Errorf("invalid environment variables: %w", err)
	}
	if err := writeFileAtomic(backupEnvPath, []byte(envContent), 0600); err != nil && logLine != nil {
		logLine(fmt.Sprintf("[WARN] Failed to stage env backup '%s': %v", envFileName, err))
	}
	if userEnvPath != "" {
		_ = os.MkdirAll(systemdQuadletDir, 0755)
		if err := writeFileAtomic(userEnvPath, []byte(envContent), 0600); err != nil {
			if logLine != nil {
				logLine(fmt.Sprintf("[ERROR] Failed to write Quadlet EnvironmentFile '%s': %v", userEnvPath, err))
			}
			return fmt.Errorf("write Quadlet EnvironmentFile: %w", err)
		}
		if logLine != nil {
			logLine(fmt.Sprintf("[INFO] Written Quadlet EnvironmentFile %s (%d variables, mode 0600)", userEnvPath, countVars))
		}
	}
	return nil
}

// resolveComposeMemberEnvVars interpolates a Compose service's `environment:` entries
// against the service-level envMap (from the Environment tab) and returns clean EnvVars.
func resolveComposeMemberEnvVars(rawEntries []string, envMap map[string]string) []EnvVar {
	out := make([]EnvVar, 0, len(rawEntries))
	seen := make(map[string]int, len(rawEntries))
	for _, raw := range rawEntries {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		var key, val string
		if idx := strings.IndexByte(trimmed, '='); idx >= 0 {
			key = strings.TrimSpace(trimmed[:idx])
			rawVal := trimmed[idx+1:]
			if expanded, err := InterpolateComposeString(rawVal, envMap); err == nil {
				val = expanded
			} else {
				val = rawVal
			}
		} else {
			key = trimmed
			val = envMap[key]
		}
		if key == "" {
			continue
		}
		if existingIdx, ok := seen[key]; ok {
			out[existingIdx].Value = val
		} else {
			seen[key] = len(out)
			out = append(out, EnvVar{Key: key, Value: val})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out
}

// readEnvFileMap parses a KEY=VALUE env file if readable on disk (used by fallback-direct runner).
func readEnvFileMap(path string) map[string]string {
	out := map[string]string{}
	clean := strings.TrimSpace(path)
	if clean == "" {
		return out
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		kv := strings.SplitN(trimmed, "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		v := strings.Trim(strings.TrimSpace(kv[1]), "\"'")
		if k != "" {
			out[k] = v
		}
	}
	return out
}

// formatSystemdStartFailure enriches a failed systemctl/D-Bus start with unit
// state properties (LoadError, Result, ExecMainStatus) and recent journalctl lines.
func (d *Deployer) formatSystemdStartFailure(ctx context.Context, unitName string, startErr error, out string, logLine func(string)) string {
	var parts []string
	if trimmedOut := strings.TrimSpace(out); trimmedOut != "" {
		parts = append(parts, trimmedOut)
	} else if startErr != nil {
		parts = append(parts, startErr.Error())
	}

	if states := d.querySystemdUnits(ctx, unitName); len(states) > 0 {
		if st, ok := states[unitName]; ok {
			var diag []string
			if st.ActiveState != "" {
				if st.SubState != "" {
					diag = append(diag, fmt.Sprintf("state=%s (%s)", st.ActiveState, st.SubState))
				} else {
					diag = append(diag, fmt.Sprintf("state=%s", st.ActiveState))
				}
			}
			if st.Result != "" && st.Result != "success" {
				diag = append(diag, fmt.Sprintf("result=%s", st.Result))
			}
			if st.ExecMainStatus != 0 {
				diag = append(diag, fmt.Sprintf("ExecMainStatus=%d", st.ExecMainStatus))
			}
			if st.LoadError != "" {
				diag = append(diag, fmt.Sprintf("LoadError=%s", st.LoadError))
			}
			if len(diag) > 0 {
				parts = append(parts, strings.Join(diag, ", "))
			}
		}
	}

	if _, lookErr := exec.LookPath("journalctl"); lookErr == nil {
		jCmd := exec.CommandContext(ctx, "journalctl", "--user", "-u", unitName, "-n", "25", "--no-pager")
		d.setupCmdEnv(jCmd)
		if jOut, jErr := jCmd.CombinedOutput(); jErr == nil {
			jText := strings.TrimSpace(string(jOut))
			if jText != "" && logLine != nil {
				logLine(fmt.Sprintf("[JOURNAL] Last lines for %s:\n%s", unitName, jText))
			}
		}
	}

	if len(parts) == 0 {
		return fmt.Sprintf("systemctl start failed for %s", unitName)
	}
	return fmt.Sprintf("systemctl start failed for %s: %s", unitName, strings.Join(parts, " | "))
}

// QuadletSupervisionDetail is the structured status payload for the Quadlet
// Systemd Supervision Status Bar.
type QuadletSupervisionDetail struct {
	HasUserManager bool   `json:"hasUserManager"`
	UnitService    string `json:"unitService"`
	UnitFile       string `json:"unitFile"`
	LoadState      string `json:"loadState"`
	ActiveState    string `json:"activeState"`
	SubState       string `json:"subState"`
	Result         string `json:"result"`
	ExecMainStatus int    `json:"execMainStatus"`
	ExecMainCode   int    `json:"execMainCode"`
	LoadError      string `json:"loadError,omitempty"`
	NRestarts      int    `json:"nRestarts"`
	Active         bool   `json:"active"`
}

// GetQuadletSupervisionDetail returns live systemd supervision properties for a
// Quadlet service's primary unit.
func (d *Deployer) GetQuadletSupervisionDetail(ctx context.Context, s Service) QuadletSupervisionDetail {
	unitSvc, unitFile, active := d.DescribeQuadletSupervision(s)
	detail := QuadletSupervisionDetail{
		HasUserManager: d.hasUserManager(),
		UnitService:    unitSvc,
		UnitFile:       unitFile,
		Active:         active,
	}
	if !detail.HasUserManager || unitSvc == "" {
		return detail
	}
	if states := d.querySystemdUnits(ctx, unitSvc); len(states) > 0 {
		if st, ok := states[unitSvc]; ok {
			detail.LoadState = st.LoadState
			detail.ActiveState = st.ActiveState
			detail.SubState = st.SubState
			detail.Result = st.Result
			detail.ExecMainStatus = st.ExecMainStatus
			detail.ExecMainCode = st.ExecMainCode
			detail.LoadError = st.LoadError
			detail.NRestarts = st.NRestarts
			detail.Active = st.ActiveState == "active"
		}
	}
	return detail
}

// quadletServiceUnitNames returns the primary systemd service unit and any
// member container service units for a Quadlet service (including multi-unit
// Pod bundles).
func (d *Deployer) quadletServiceUnitNames(ctx context.Context, s Service) (string, []string) {
	cleanName := QuadletUnitName(s)
	var content string
	if s.Type == "pod" {
		content = buildPodQuadletBundle(s, PodNameForService(s), extractPodPorts(s), d.podMemberServices(ctx, s))
	} else {
		content = d.prepareQuadletContent(ctx, s, cleanName)
	}
	files := SplitQuadletUnits(content, cleanName)
	if len(files) == 0 {
		return "", nil
	}
	ordered := make([]string, 0, len(files))
	for fname := range files {
		ordered = append(ordered, fname)
	}
	sort.Strings(ordered)

	var primary string
	var members []string
	for _, fname := range ordered {
		stem := strings.TrimSuffix(fname, filepath.Ext(fname))
		if strings.HasSuffix(fname, ".pod") && primary == "" {
			primary = fmt.Sprintf("%s-pod.service", stem)
		} else if strings.HasSuffix(fname, ".container") {
			members = append(members, fmt.Sprintf("%s.service", stem))
		}
	}
	if primary == "" && len(members) > 0 {
		primary = members[0]
		members = members[1:]
	}
	return primary, members
}

// ControlQuadletUnit runs a native systemd user manager action ("start",
// "stop", "restart", or "daemon-reload") against the service's Quadlet units.
func (d *Deployer) ControlQuadletUnit(ctx context.Context, s Service, action string) (QuadletSupervisionDetail, error) {
	if !d.hasUserManager() {
		return d.GetQuadletSupervisionDetail(ctx, s), fmt.Errorf("systemd user manager is not reachable from the engine")
	}
	act := strings.ToLower(strings.TrimSpace(action))
	switch act {
	case "daemon-reload":
		if out, err := d.systemctlUser(ctx, "daemon-reload"); err != nil {
			return d.GetQuadletSupervisionDetail(ctx, s), fmt.Errorf("daemon-reload failed: %w (%s)", err, strings.TrimSpace(out))
		}
		return d.GetQuadletSupervisionDetail(ctx, s), nil
	case "start", "stop", "restart":
		primarySvc, memberSvcs := d.quadletServiceUnitNames(ctx, s)
		if primarySvc == "" {
			return d.GetQuadletSupervisionDetail(ctx, s), fmt.Errorf("no Quadlet unit resolved for service")
		}
		var targets []string
		if act == "stop" {
			// Stop member containers before stopping the parent pod unit
			targets = append(targets, memberSvcs...)
			targets = append(targets, primarySvc)
		} else {
			targets = append(targets, primarySvc)
			targets = append(targets, memberSvcs...)
		}
		for _, unitSvc := range targets {
			if act == "start" || act == "restart" {
				_, _ = d.systemctlUser(ctx, "reset-failed", unitSvc)
			}
			if out, err := d.systemctlUser(ctx, act, unitSvc); err != nil {
				return d.GetQuadletSupervisionDetail(ctx, s), fmt.Errorf("%s", d.formatSystemdStartFailure(ctx, unitSvc, err, out, nil))
			}
		}
		return d.GetQuadletSupervisionDetail(ctx, s), nil
	default:
		return d.GetQuadletSupervisionDetail(ctx, s), fmt.Errorf("unsupported systemd action %q", action)
	}
}
