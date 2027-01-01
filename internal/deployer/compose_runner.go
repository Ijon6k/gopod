package deployer

import "os/exec"

// composeRunner is the single source of truth for which Compose provider runs
// deploy and lifecycle actions. Compose v2 (docker-compose) handles plain
// stacks best on Podman; podman-compose is required for --in-pod stacks.
type composeRunner struct {
	Name          string
	PodmanCompose bool
}

func selectComposeRunner(usePod bool) composeRunner {
	if !usePod {
		if _, err := exec.LookPath("docker-compose"); err == nil {
			return composeRunner{Name: "docker-compose"}
		}
	}
	if _, err := exec.LookPath("podman-compose"); err == nil {
		return composeRunner{Name: "podman-compose", PodmanCompose: true}
	}
	return composeRunner{Name: "podman"}
}

func (r composeRunner) args(projectName, composeFile string, usePod bool, command ...string) []string {
	if r.Name == "podman" {
		args := []string{"compose", "-p", projectName, "-f", composeFile}
		return append(args, command...)
	}
	if r.PodmanCompose {
		podVal := "false"
		if usePod {
			podVal = "true"
		}
		args := []string{"--in-pod", podVal, "-p", projectName, "-f", composeFile}
		return append(args, command...)
	}
	args := []string{"-p", projectName, "-f", composeFile}
	return append(args, command...)
}
