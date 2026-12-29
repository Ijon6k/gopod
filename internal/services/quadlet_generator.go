package services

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
			processedChunks = append(processedChunks, d.prepareSingleQuadletContent(s, cleanName, trimmed))
		}
		return strings.Join(processedChunks, "\n---\n")
	}

	return d.prepareSingleQuadletContent(s, cleanName, rawContent)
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
		allSvcs := ExtractAllComposeServices(s.ComposeYaml)
		if len(allSvcs) > 1 {
			var chunks []string
			podName := PodNameForService(s)
			svcPrefix := SanitizeQuadletSlug(s.ID)
			var podPublishes strings.Builder
			for _, svc := range allSvcs {
				for _, p := range svc.Ports {
					podPublishes.WriteString(fmt.Sprintf("PublishPort=%s\n", p))
				}
			}

			// 1. Pod unit
			var podLabels strings.Builder
			if s.ID != "" {
				podLabels.WriteString(fmt.Sprintf("Label=io.gopod.service=%s\n", s.ID))
				if s.ProjectID != "" {
					podLabels.WriteString(fmt.Sprintf("Label=io.gopod.project=%s\n", s.ProjectID))
				}
			}
			// NOTE: [Pod] has no InfraImage=/Share= keys in the Quadlet generator; an
			// unknown key aborts conversion of the whole unit. podman's builtin infra
			// image is used implicitly, and namespace sharing is requested explicitly
			// via PodmanArgs so the pod keeps sharing net/uts/ipc.
			podUnit := fmt.Sprintf("# File: %s.pod\n[Unit]\nDescription=GoPod %s Pod\nAfter=network-online.target\nStartLimitIntervalSec=60s\nStartLimitBurst=5\n\n[Pod]\nPodName=%s\nNetwork=gopod-net\nPodmanArgs=--share=net,uts,ipc\n%s%s[Install]\nWantedBy=default.target\n",
				podName, cleanName, podName, podLabels.String(), podPublishes.String())
			chunks = append(chunks, podUnit)

			sanitizeComposeLine := func(v string) string {
				v = strings.ReplaceAll(v, "\r", "")
				v = strings.ReplaceAll(v, "\n", "")
				v = strings.ReplaceAll(v, "\x00", "")
				return strings.TrimSpace(v)
			}

			// 2. Member containers (namespaced by service ID so two projects
			// promoting compose stacks with common names like web/db never collide)
			for _, svc := range allSvcs {
				cImg := svc.Image
				if cImg == "" {
					cImg = "docker.io/library/nginx:alpine"
				}
				var cExtras strings.Builder
				if svc.Exec != "" {
					if execVal := sanitizeComposeLine(svc.Exec); execVal != "" {
						cExtras.WriteString(fmt.Sprintf("Exec=%s\n", execVal))
					}
				}
				for _, env := range svc.Environment {
					if envVal := sanitizeComposeLine(env); envVal != "" {
						cExtras.WriteString(fmt.Sprintf("Environment=%s\n", envVal))
					}
				}
				for _, vol := range svc.Volumes {
					if !strings.Contains(vol, ":") {
						cExtras.WriteString(fmt.Sprintf("Volume=%s:%s:Z\n", SanitizeQuadletSlug(vol), vol))
					} else {
						if !strings.HasSuffix(vol, ":Z") && !strings.HasSuffix(vol, ":z") {
							cExtras.WriteString(fmt.Sprintf("Volume=%s:Z\n", vol))
						} else {
							cExtras.WriteString(fmt.Sprintf("Volume=%s\n", vol))
						}
					}
				}
				rPolicy := svc.Restart
				if rPolicy == "" {
					rPolicy = "always"
				}
				memberSlug := SanitizeQuadletSlug(svc.ContainerName)
				if svcPrefix != "" && memberSlug != "" && !strings.HasPrefix(memberSlug, svcPrefix+"-") {
					memberSlug = svcPrefix + "-" + memberSlug
				}
				if memberSlug == "" {
					memberSlug = svc.ContainerName
				}

				mUnit := fmt.Sprintf("# File: %s.container\n[Unit]\nDescription=GoPod Pod Member %s\nAfter=network-online.target\nStartLimitIntervalSec=60s\nStartLimitBurst=5\n\n[Container]\nContainerName=%s\nImage=%s\nPod=%s.pod\nLabel=io.gopod.service=%s\nLabel=io.gopod.project=%s\n%s[Service]\nRestart=%s\nTimeoutStartSec=300\n\n[Install]\nWantedBy=default.target\n",
					memberSlug, svc.ContainerName, memberSlug, cImg, podName, s.ID, s.ProjectID, cExtras.String(), rPolicy)
				chunks = append(chunks, mUnit)
			}
			return strings.Join(chunks, "\n---\n")
		}
	}

	var extracted ExtractedCompose
	if s.ComposeYaml != "" {
		extracted = ExtractComposeWorkload(s.ComposeYaml)
		if extracted.ContainerName != "" {
			targetContainerName = extracted.ContainerName
		}
	}

	// Resolve image safely
	image := s.Image
	if extracted.Image != "" {
		image = extracted.Image
	} else if err := ValidateContainerImage(image); err != nil {
		if s.ComposeYaml != "" {
			extImg := ExtractFirstImageFromCompose(s.ComposeYaml)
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
			publishDirectives.WriteString(fmt.Sprintf("PublishPort=%s\n", p))
		}
	} else if s.Type != "compose" && s.ComposeYaml == "" {
		// Only non-compose services fall back to service.hostIp/hostPort/port
		if s.HostPort > 0 && s.Port > 0 {
			publishDirectives.WriteString(fmt.Sprintf("PublishPort=%s\n", servicePortBinding(s.HostIP, s.HostPort, s.Port)))
		} else if s.HostPort > 0 {
			publishDirectives.WriteString(fmt.Sprintf("PublishPort=%s\n", servicePortBinding(s.HostIP, s.HostPort, 80)))
		}
	}

	var extraDirectives strings.Builder
	sanitizeLine := func(v string) string {
		v = strings.ReplaceAll(v, "\r", "")
		v = strings.ReplaceAll(v, "\n", "")
		v = strings.ReplaceAll(v, "\x00", "")
		return strings.TrimSpace(v)
	}
	escapeQuoted := func(v string) string {
		v = sanitizeLine(v)
		v = strings.ReplaceAll(v, `\`, `\\`)
		v = strings.ReplaceAll(v, `"`, `\"`)
		return v
	}
	if extracted.Exec != "" {
		if execVal := sanitizeLine(extracted.Exec); execVal != "" {
			extraDirectives.WriteString(fmt.Sprintf("Exec=%s\n", execVal))
		}
	}
	for _, env := range extracted.Environment {
		if envVal := sanitizeLine(env); envVal != "" {
			extraDirectives.WriteString(fmt.Sprintf("Environment=%s\n", envVal))
		}
	}
	for _, env := range s.EnvVars {
		key := sanitizeLine(env.Key)
		if key != "" && !strings.HasPrefix(key, "#") && !strings.Contains(key, "=") {
			extraDirectives.WriteString(fmt.Sprintf("Environment=\"%s=%s\"\n", key, escapeQuoted(env.Value)))
		}
	}
	for _, vol := range extracted.Volumes {
		if !strings.Contains(vol, ":") {
			extraDirectives.WriteString(fmt.Sprintf("Volume=%s:%s:Z\n", SanitizeQuadletSlug(vol), vol))
		} else {
			if !strings.HasSuffix(vol, ":Z") && !strings.HasSuffix(vol, ":z") {
				extraDirectives.WriteString(fmt.Sprintf("Volume=%s:Z\n", vol))
			} else {
				extraDirectives.WriteString(fmt.Sprintf("Volume=%s\n", vol))
			}
		}
	}

	if s.Advanced != nil {
		if userNS := sanitizeLine(s.Advanced.Runtime.UserNamespace); userNS != "" && userNS != "default" && userNS != "none" {
			extraDirectives.WriteString(fmt.Sprintf("UserNS=%s\n", userNS))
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
					extraDirectives.WriteString(fmt.Sprintf("Volume=%s:%s:%s\n", volSource, targetPath, opts))
				} else {
					extraDirectives.WriteString(fmt.Sprintf("Volume=%s:%s:Z\n", volSource, targetPath))
				}
			}
		}
		for _, cap := range s.Advanced.Security.CapAdd {
			if c := sanitizeLine(cap); c != "" {
				extraDirectives.WriteString(fmt.Sprintf("AddCapability=%s\n", c))
			}
		}
		for _, cap := range s.Advanced.Security.CapDrop {
			if c := sanitizeLine(cap); c != "" {
				extraDirectives.WriteString(fmt.Sprintf("DropCapability=%s\n", c))
			}
		}
		for _, dev := range s.Advanced.Runtime.Devices {
			if d := sanitizeLine(dev); d != "" {
				extraDirectives.WriteString(fmt.Sprintf("AddDevice=%s\n", d))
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
			extraDirectives.WriteString(fmt.Sprintf("SecurityLabelType=%s\n", selinux))
		}
		if appArmor := sanitizeLine(s.Advanced.Security.AppArmorProfile); appArmor != "" {
			extraDirectives.WriteString(fmt.Sprintf("AppArmorProfile=%s\n", appArmor))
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
		b.WriteString(fmt.Sprintf("PidsLimit=%d\n", s.Advanced.Resources.PIDsLimit))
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

func (d *Deployer) prepareSingleQuadletContent(s Service, cleanName string, rawContent string) string {
	targetContainerName := SanitizeQuadletSlug(s.ID)
	if targetContainerName == "" {
		targetContainerName = cleanName
	}

	lines := strings.Split(rawContent, "\n")
	var newLines []string
	inContainer := false
	hasUnit := strings.Contains(rawContent, "[Unit]")
	hasStartLimitInterval := strings.Contains(rawContent, "StartLimitIntervalSec=")
	hasStartLimitBurst := strings.Contains(rawContent, "StartLimitBurst=")
	hasContainerName := strings.Contains(rawContent, "ContainerName=")
	hasNetwork := strings.Contains(rawContent, "Network=")
	hasServiceLabel := strings.Contains(rawContent, "io.gopod.service")
	hasServiceSection := strings.Contains(rawContent, "[Service]")
	hasPodDirective := strings.Contains(rawContent, "Pod=")
	var containerRestart string

	if !hasUnit {
		newLines = append(newLines, "[Unit]", fmt.Sprintf("Description=GoPod %s Service", cleanName), "After=network-online.target", "StartLimitIntervalSec=60s", "StartLimitBurst=5", "")
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inContainer = strings.EqualFold(trimmed, "[Container]")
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
			if !strings.Contains(rawContent, "Exec=") && s.ComposeYaml != "" {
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
		}
	}

	if containerRestart != "" && !hasServiceSection {
		newLines = append(newLines, "", "[Service]", fmt.Sprintf("Restart=%s", MapDockerRestartToSystemd(containerRestart)))
	}

	return strings.Join(newLines, "\n")
}
