package deployer

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ijon6k/gopod/internal/podman"
)

// prepareQuadletContent prepares declarative unit text ensuring anti-loop limits, ingress, and tracking directives.
func (d *Deployer) prepareQuadletContent(ctx context.Context, s Service, cleanName string) string {
	rawContent := strings.TrimSpace(s.QuadletConfig)
	if rawContent == "" {
		return d.generateDefaultQuadletContent(ctx, s, cleanName)
	}

	if strings.Contains(rawContent, "\n---") {
		chunks := strings.Split(rawContent, "\n---")
		var processedChunks []string
		for _, chunk := range chunks {
			trimmed := strings.TrimSpace(strings.TrimPrefix(chunk, "---"))
			if trimmed == "" {
				continue
			}
			processedChunks = append(processedChunks, d.prepareSingleQuadletContent(s, cleanName, trimmed, true))
		}
		return strings.Join(processedChunks, "\n---\n")
	}

	return d.prepareSingleQuadletContent(s, cleanName, rawContent, false)
}

// quadletComposeMemberSlug computes the deterministic, service-ID-namespaced
// Quadlet unit stem for a Compose member service.
func quadletComposeMemberSlug(svcPrefix string, svc ExtractedCompose) string {
	memberSlug := SanitizeQuadletSlug(svc.ContainerName)
	if svcPrefix != "" && memberSlug != "" && !strings.HasPrefix(memberSlug, svcPrefix+"-") {
		memberSlug = svcPrefix + "-" + memberSlug
	}
	if memberSlug == "" {
		memberSlug = svc.ContainerName
	}
	return memberSlug
}

// activeComposeServices returns Compose services that run by default (excluding
// optional profile-gated services such as `profiles: ["tunnel"]`).
func activeComposeServices(composeYaml string) []ExtractedCompose {
	all := ExtractAllComposeServices(composeYaml)
	out := make([]ExtractedCompose, 0, len(all))
	for _, svc := range all {
		if len(svc.Profiles) > 0 {
			continue
		}
		out = append(out, svc)
	}
	return out
}

func (d *Deployer) generateDefaultQuadletContent(ctx context.Context, s Service, cleanName string) string {
	// Pod services render the full bundle: the .pod plus one .container per
	// attached child, so a promoted pod keeps every member's own unit.
	if s.Type == "pod" {
		return buildPodQuadletBundle(s, PodNameForService(s), extractPodPorts(s), d.podMemberServices(ctx, s))
	}

	targetContainerName := SanitizeQuadletSlug(s.ID)
	if targetContainerName == "" {
		targetContainerName = cleanName
	}

	if s.ComposeYaml != "" {
		envMap := buildServiceEnvMap(s)
		workspaceHostDir := resolveComposeWorkspaceHostDir(d.dataDir, s)
		interp := func(v string) string {
			if out, err := InterpolateComposeString(v, envMap); err == nil {
				return out
			}
			return v
		}

		allSvcs := activeComposeServices(s.ComposeYaml)
		if len(allSvcs) > 1 {
			var chunks []string
			usePod := s.InPod || s.RuntimeTarget == "pod"
			svcPrefix := SanitizeQuadletSlug(s.ID)
			if svcPrefix == "" {
				svcPrefix = cleanName
			}

			sanitizeComposeLine := func(v string) string {
				v = strings.ReplaceAll(v, "\r", "")
				v = strings.ReplaceAll(v, "\n", "")
				v = strings.ReplaceAll(v, "\x00", "")
				return strings.TrimSpace(v)
			}

			slugByServiceName := make(map[string]string, len(allSvcs))
			for _, svc := range allSvcs {
				if svc.ServiceName != "" {
					slugByServiceName[svc.ServiceName] = quadletComposeMemberSlug(svcPrefix, svc)
				}
			}

			podName := PodNameForService(s)
			if usePod {
				var podPublishes strings.Builder
				for _, svc := range allSvcs {
					for _, p := range svc.Ports {
						if pVal := strings.TrimSpace(interp(p)); pVal != "" {
							fmt.Fprintf(&podPublishes, "PublishPort=%s\n", pVal)
						}
					}
				}

				// 1. Pod unit (only when explicitly requested via InPod / RuntimeTarget=="pod")
				// NOTE: [Pod] in Podman 5.x Quadlet has no Label=/InfraImage=/Share= keys;
				// an unknown key aborts conversion of the whole unit. Ownership labels and
				// namespace sharing must be passed via PodmanArgs.
				podArgs := []string{"--share=net,uts,ipc"}
				if s.ID != "" {
					podArgs = append(podArgs, "--label=io.gopod.service="+s.ID)
					if s.ProjectID != "" {
						podArgs = append(podArgs, "--label=io.gopod.project="+s.ProjectID)
					}
				}
				podUnit := fmt.Sprintf("# File: %s.pod\n[Unit]\nDescription=GoPod %s Pod\nAfter=network-online.target\nStartLimitIntervalSec=60s\nStartLimitBurst=5\n\n[Pod]\nPodName=%s\nNetwork=gopod-net\nPodmanArgs=%s\n%s\n[Install]\nWantedBy=default.target\n",
					podName, cleanName, podName, strings.Join(podArgs, " "), podPublishes.String())
				chunks = append(chunks, podUnit)
			} else {
				// 1. Isolated per-stack bridge network unit (default for multi-container Compose)
				// Preserves Compose service DNS names (db, api, redis) without colliding across stacks.
				netUnit := fmt.Sprintf("# File: %s.network\n[Unit]\nDescription=GoPod %s Network\n\n[Network]\nNetworkName=%s-net\n",
					svcPrefix, cleanName, svcPrefix)
				chunks = append(chunks, netUnit)
			}

			// 2. Member containers (namespaced by service ID so two projects
			// promoting compose stacks with common names like web/db never collide).
			// Each member with a Compose `environment:` block receives its own dedicated
			// `<memberSlug>.env` (0600) file so services never collide on shared keys
			// (e.g. APP_NAME or PORT) and inline Environment= directives are never emitted.
			for _, svc := range allSvcs {
				memberSlug := quadletComposeMemberSlug(svcPrefix, svc)
				cImg := strings.TrimSpace(interp(svc.Image))
				if cImg == "" {
					cImg = "docker.io/library/nginx:alpine"
				}
				var unitDeps strings.Builder
				if !usePod {
					for _, depName := range svc.DependsOn {
						if depSlug, ok := slugByServiceName[depName]; ok && depSlug != "" {
							fmt.Fprintf(&unitDeps, "After=%s.service\nWants=%s.service\n", depSlug, depSlug)
						}
					}
				}
				var cExtras strings.Builder
				if usePod {
					fmt.Fprintf(&cExtras, "Pod=%s.pod\n", podName)
				} else {
					fmt.Fprintf(&cExtras, "Network=%s.network\n", svcPrefix)
					// Also attach to the shared GOPOD ingress network so reverse-proxy
					// domains can dial this member directly by its unique ContainerName
					// (<svcPrefix>-<service>) without exposing extra host ports.
					cExtras.WriteString("Network=gopod-net\n")
					if alias := SanitizeQuadletSlug(svc.ServiceName); alias != "" {
						fmt.Fprintf(&cExtras, "NetworkAlias=%s\n", alias)
					}
					for _, p := range svc.Ports {
						if pVal := strings.TrimSpace(interp(p)); pVal != "" {
							fmt.Fprintf(&cExtras, "PublishPort=%s\n", pVal)
						}
					}
				}
				if len(svc.Environment) > 0 {
					if memberEnvPath := quadletEnvFilePath(memberSlug); memberEnvPath != "" {
						fmt.Fprintf(&cExtras, "EnvironmentFile=%s\n", memberEnvPath)
					}
				}
				if svc.Exec != "" {
					if execVal := sanitizeComposeLine(interp(svc.Exec)); execVal != "" {
						fmt.Fprintf(&cExtras, "Exec=%s\n", execVal)
					}
				}
				for _, vol := range svc.Volumes {
					if normVol := normalizeQuadletVolume(interp(vol), workspaceHostDir); normVol != "" {
						fmt.Fprintf(&cExtras, "Volume=%s\n", normVol)
					}
				}
				rPolicy := svc.Restart
				if rPolicy == "" {
					rPolicy = "always"
				}

				mUnit := fmt.Sprintf("# File: %s.container\n[Unit]\nDescription=GoPod Stack Member %s\nAfter=network-online.target\n%sStartLimitIntervalSec=60s\nStartLimitBurst=5\n\n[Container]\nContainerName=%s\nImage=%s\nLabel=io.gopod.service=%s\nLabel=io.gopod.project=%s\n%s[Service]\nRestart=%s\nTimeoutStartSec=300\n\n[Install]\nWantedBy=default.target\n",
					memberSlug, svc.ContainerName, unitDeps.String(), memberSlug, cImg, s.ID, s.ProjectID, cExtras.String(), rPolicy)
				chunks = append(chunks, mUnit)
			}
			return strings.Join(chunks, "\n---\n")
		}
	}

	envMap := buildServiceEnvMap(s)
	workspaceHostDir := resolveComposeWorkspaceHostDir(d.dataDir, s)
	interp := func(v string) string {
		if out, err := InterpolateComposeString(v, envMap); err == nil {
			return out
		}
		return v
	}

	var extracted ExtractedCompose
	if s.ComposeYaml != "" {
		extracted = ExtractComposeWorkload(s.ComposeYaml)
		if extracted.ContainerName != "" {
			targetContainerName = extracted.ContainerName
		}
	}

	// Resolve image safely
	image := strings.TrimSpace(interp(s.Image))
	if extracted.Image != "" {
		image = strings.TrimSpace(interp(extracted.Image))
	} else if err := ValidateContainerImage(image); err != nil {
		if s.ComposeYaml != "" {
			extImg := strings.TrimSpace(interp(ExtractFirstImageFromCompose(s.ComposeYaml)))
			if extImg != "" && ValidateContainerImage(extImg) == nil {
				image = extImg
			}
		}
		if image == "" || ValidateContainerImage(image) != nil {
			image = "docker.io/library/nginx:alpine"
		}
	}

	var publishDirectives strings.Builder
	if len(extracted.Ports) > 0 {
		for _, p := range extracted.Ports {
			if pVal := strings.TrimSpace(interp(p)); pVal != "" {
				fmt.Fprintf(&publishDirectives, "PublishPort=%s\n", pVal)
			}
		}
	} else if s.Type != "compose" && s.ComposeYaml == "" {
		// Only non-compose services fall back to service.hostIp/hostPort/port
		if s.HostPort > 0 && s.Port > 0 {
			fmt.Fprintf(&publishDirectives, "PublishPort=%s\n", servicePortBinding(s.HostIP, s.HostPort, s.Port))
		} else if s.HostPort > 0 {
			fmt.Fprintf(&publishDirectives, "PublishPort=%s\n", servicePortBinding(s.HostIP, s.HostPort, 80))
		}
	}

	var extraDirectives strings.Builder
	sanitizeLine := func(v string) string {
		v = strings.ReplaceAll(v, "\r", "")
		v = strings.ReplaceAll(v, "\n", "")
		v = strings.ReplaceAll(v, "\x00", "")
		return strings.TrimSpace(v)
	}
	if len(s.EnvVars) > 0 || s.ComposeYaml != "" {
		if envFilePath := quadletEnvFilePath(cleanName); envFilePath != "" {
			fmt.Fprintf(&extraDirectives, "EnvironmentFile=%s\n", envFilePath)
		}
	}
	if extracted.Exec != "" {
		if execVal := sanitizeLine(interp(extracted.Exec)); execVal != "" {
			fmt.Fprintf(&extraDirectives, "Exec=%s\n", execVal)
		}
	}
	for _, vol := range extracted.Volumes {
		if normVol := normalizeQuadletVolume(interp(vol), workspaceHostDir); normVol != "" {
			fmt.Fprintf(&extraDirectives, "Volume=%s\n", normVol)
		}
	}

	if s.Advanced != nil {
		if userNS := sanitizeLine(s.Advanced.Runtime.UserNamespace); userNS != "" && userNS != "default" && userNS != "none" {
			fmt.Fprintf(&extraDirectives, "UserNS=%s\n", userNS)
		}
		for _, v := range s.Advanced.Storage.Volumes {
			if v.Source != "" && v.Target != "" {
				var volSource string
				if strings.HasPrefix(strings.TrimSpace(v.Source), "/") {
					volSource = sanitizeLine(filepath.Clean(strings.TrimSpace(v.Source)))
				} else {
					volSource = SanitizeQuadletSlug(v.Source)
				}
				targetPath := sanitizeLine(v.Target)
				opts := sanitizeLine(v.Options)
				if opts != "" {
					fmt.Fprintf(&extraDirectives, "Volume=%s:%s:%s\n", volSource, targetPath, opts)
				} else {
					fmt.Fprintf(&extraDirectives, "Volume=%s:%s:Z\n", volSource, targetPath)
				}
			}
		}
		for _, cap := range s.Advanced.Security.CapAdd {
			if c := sanitizeLine(cap); c != "" {
				fmt.Fprintf(&extraDirectives, "AddCapability=%s\n", c)
			}
		}
		for _, cap := range s.Advanced.Security.CapDrop {
			if c := sanitizeLine(cap); c != "" {
				fmt.Fprintf(&extraDirectives, "DropCapability=%s\n", c)
			}
		}
		for _, dev := range s.Advanced.Runtime.Devices {
			if d := sanitizeLine(dev); d != "" {
				fmt.Fprintf(&extraDirectives, "AddDevice=%s\n", d)
			}
		}
		if s.Advanced.Security.NoNewPrivileges {
			extraDirectives.WriteString("NoNewPrivileges=true\n")
		}
		if s.Advanced.Security.Privileged {
			extraDirectives.WriteString("PodmanArgs=--privileged\n")
		}
		if s.Advanced.Security.SELinuxLabel == "disable" {
			extraDirectives.WriteString("SecurityLabelDisable=true\n")
		} else if selinux := sanitizeLine(s.Advanced.Security.SELinuxLabel); selinux != "" && selinux != "container_file_t" {
			fmt.Fprintf(&extraDirectives, "SecurityLabelType=%s\n", selinux)
		}
		if appArmor := sanitizeLine(s.Advanced.Security.AppArmorProfile); appArmor != "" {
			fmt.Fprintf(&extraDirectives, "AppArmorProfile=%s\n", appArmor)
		}
	}
	extraDirectives.WriteString(quadletResourceDirectives(s))

	restartPolicy := MapDockerRestartToSystemd(s.RestartPolicy)
	if extracted.Restart != "" {
		restartPolicy = MapDockerRestartToSystemd(extracted.Restart)
	}
	if restartPolicy == "" {
		restartPolicy = "always"
	}

	return fmt.Sprintf("[Unit]\nDescription=%s Quadlet Service\nAfter=network-online.target\nStartLimitIntervalSec=60s\nStartLimitBurst=5\n\n[Container]\nContainerName=%s\nImage=%s\nNetwork=gopod-net\nLabel=io.gopod.service=%s\nLabel=io.gopod.project=%s\n%s%s\n[Service]\nRestart=%s\nTimeoutStartSec=300\n\n[Install]\nWantedBy=default.target\n",
		cleanName, targetContainerName, image, s.ID, s.ProjectID, publishDirectives.String(), extraDirectives.String(), restartPolicy)
}

// quadletResourceDirectives renders the resource-limit directives shared by
// every generated container unit (default single units and pod members so the
// quadlet engine reaches runtime-path parity):
//
//   - PidsLimit is a documented [Container] key of podman-systemd.unit.
//   - CPU and memory/swap have NO dedicated podman-systemd.unit key, so they
//     ride the real PodmanArgs key with the exact flags `podman run` accepts
//     (--cpus / --memory / --memory-swap), sourced from the same fields the
//     runtime path enforces (Service.CPULimit/MemoryLimit + Advanced swap).
func quadletResourceDirectives(s Service) string {
	var b strings.Builder
	if s.Advanced != nil && s.Advanced.Resources.PIDsLimit > 0 {
		fmt.Fprintf(&b, "PidsLimit=%d\n", s.Advanced.Resources.PIDsLimit)
	}
	var args []string
	if s.CPULimit > 0 {
		args = append(args, fmt.Sprintf("--cpus=%.2f", s.CPULimit))
	}
	if s.MemoryLimit > 0 {
		args = append(args, fmt.Sprintf("--memory=%dm", s.MemoryLimit))
	}
	if s.Advanced != nil {
		if swap, err := podman.NormalizeMemorySwap(s.Advanced.Resources.SwapLimit); err == nil && swap != "" {
			args = append(args, "--memory-swap="+swap)
		}
	}
	if len(args) > 0 {
		b.WriteString("PodmanArgs=" + strings.Join(args, " ") + "\n")
	}
	return b.String()
}

func (d *Deployer) prepareSingleQuadletContent(s Service, cleanName string, rawContent string, isMultiUnit bool) string {
	targetContainerName := SanitizeQuadletSlug(s.ID)
	if targetContainerName == "" {
		targetContainerName = cleanName
	}

	lines := strings.Split(rawContent, "\n")
	envMap := buildServiceEnvMap(s)
	interpLine := func(v string) string {
		if strings.Contains(v, "${") {
			if out, err := InterpolateComposeString(v, envMap); err == nil {
				return out
			}
		}
		return v
	}
	var newLines []string
	inContainer := false
	inPod := false
	hasUnit := strings.Contains(rawContent, "[Unit]")
	hasStartLimitInterval := strings.Contains(rawContent, "StartLimitIntervalSec=")
	hasStartLimitBurst := strings.Contains(rawContent, "StartLimitBurst=")
	hasContainerName := strings.Contains(rawContent, "ContainerName=")
	hasNetwork := strings.Contains(rawContent, "Network=")
	hasServiceLabel := strings.Contains(rawContent, "io.gopod.service")
	hasServiceSection := strings.Contains(rawContent, "[Service]")
	hasPodDirective := strings.Contains(rawContent, "Pod=")
	hasEnvFile := strings.Contains(rawContent, "EnvironmentFile=")
	var containerRestart string

	if !hasUnit {
		newLines = append(newLines, "[Unit]", fmt.Sprintf("Description=GoPod %s Service", cleanName), "After=network-online.target", "StartLimitIntervalSec=60s", "StartLimitBurst=5", "")
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inContainer = strings.EqualFold(trimmed, "[Container]")
			inPod = strings.EqualFold(trimmed, "[Pod]")
		}

		// Auto-heal legacy [Pod] units: Podman 5.x Quadlet rejects Label= inside [Pod].
		if inPod && strings.HasPrefix(trimmed, "Label=") {
			lbl := strings.TrimSpace(strings.TrimPrefix(trimmed, "Label="))
			if lbl != "" {
				newLines = append(newLines, fmt.Sprintf("PodmanArgs=--label=%s", lbl))
			}
			continue
		}

		// Interpolate Compose-style ${VAR:-default} expressions in common directives.
		if (inContainer || inPod) &&
			(strings.HasPrefix(trimmed, "PublishPort=") || strings.HasPrefix(trimmed, "Volume=") || strings.HasPrefix(trimmed, "Environment=")) &&
			strings.Contains(trimmed, "${") {
			line = interpLine(line)
			trimmed = strings.TrimSpace(line)
		}

		// Sanitize ContainerName if already present to guarantee valid systemd/Podman identifier
		if inContainer && strings.HasPrefix(trimmed, "ContainerName=") {
			currName := strings.TrimSpace(strings.TrimPrefix(trimmed, "ContainerName="))
			cleanCurrName := SanitizeQuadletSlug(currName)
			if cleanCurrName != "" {
				newLines = append(newLines, fmt.Sprintf("ContainerName=%s", cleanCurrName))
			} else {
				newLines = append(newLines, fmt.Sprintf("ContainerName=%s", targetContainerName))
			}
			continue
		}

		// Validate and heal Image reference if it contains spaces or corrupt values
		if inContainer && strings.HasPrefix(trimmed, "Image=") {
			rawImg := strings.TrimSpace(strings.TrimPrefix(trimmed, "Image="))
			if err := ValidateContainerImage(rawImg); err != nil {
				// Fallback: recover image from Compose YAML if available
				if s.ComposeYaml != "" {
					extImg := ExtractComposeWorkload(s.ComposeYaml).Image
					if extImg != "" && ValidateContainerImage(extImg) == nil {
						rawImg = extImg
					}
				}
				// If still has whitespace, replace spaces with dashes or fallback to valid OCI image
				if strings.ContainsAny(rawImg, " \t\r\n") {
					rawImg = strings.ReplaceAll(rawImg, " ", "-")
				}
				if err := ValidateContainerImage(rawImg); err != nil {
					rawImg = "docker.io/library/nginx:alpine"
				}
			}
			newLines = append(newLines, fmt.Sprintf("Image=%s", rawImg))
			continue
		}

		// Podman Quadlet: Restart= is invalid in [Container], belongs in [Service]
		if inContainer && strings.HasPrefix(trimmed, "Restart=") {
			containerRestart = strings.TrimPrefix(trimmed, "Restart=")
			continue
		}

		// Pod members must not publish ports or declare their own network:
		// PublishPort/Network belong on the .pod unit only.
		if inContainer && hasPodDirective {
			if strings.HasPrefix(trimmed, "PublishPort=") || strings.HasPrefix(trimmed, "Port=") || strings.HasPrefix(trimmed, "Network=") {
				continue
			}
		}

		// Sanitize invalid systemd Restart= directives (e.g. unless-stopped -> always)
		if rVal, ok := strings.CutPrefix(trimmed, "Restart="); ok {
			newLines = append(newLines, fmt.Sprintf("Restart=%s", MapDockerRestartToSystemd(rVal)))
			continue
		}

		newLines = append(newLines, line)

		if strings.TrimSpace(line) == "[Unit]" {
			if !hasStartLimitInterval {
				newLines = append(newLines, "StartLimitIntervalSec=60s")
			}
			if !hasStartLimitBurst {
				newLines = append(newLines, "StartLimitBurst=5")
			}
		}

		if strings.TrimSpace(line) == "[Container]" {
			if !hasContainerName {
				newLines = append(newLines, fmt.Sprintf("ContainerName=%s", targetContainerName))
			}
			// Never inject a single-service Compose command into multi-container pod members.
			if !hasPodDirective && !strings.Contains(rawContent, "Exec=") && s.ComposeYaml != "" {
				extracted := ExtractComposeWorkload(s.ComposeYaml)
				if extracted.Exec != "" {
					newLines = append(newLines, fmt.Sprintf("Exec=%s", extracted.Exec))
				}
			}
			// In Podman Quadlet, child member of Pod must NOT declare Network=
			if !hasNetwork && !hasPodDirective {
				newLines = append(newLines, "Network=gopod-net")
			}
			if !hasServiceLabel && s.ID != "" {
				newLines = append(newLines, fmt.Sprintf("Label=io.gopod.service=%s", s.ID))
				if s.ProjectID != "" {
					newLines = append(newLines, fmt.Sprintf("Label=io.gopod.project=%s", s.ProjectID))
				}
			}
			if !isMultiUnit && !hasEnvFile && len(s.EnvVars) > 0 {
				if envFilePath := quadletEnvFilePath(cleanName); envFilePath != "" {
					newLines = append(newLines, fmt.Sprintf("EnvironmentFile=%s", envFilePath))
				}
			}
		}
	}

	if containerRestart != "" && !hasServiceSection {
		newLines = append(newLines, "", "[Service]", fmt.Sprintf("Restart=%s", MapDockerRestartToSystemd(containerRestart)))
	}

	return strings.Join(newLines, "\n")
}
