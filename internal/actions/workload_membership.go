package actions

import (
	"strings"

	"github.com/ijon6k/gopod/internal/podman"
)

// containerBelongsToService matches containers owned by a service across native
// Podman labels and Compose (docker/podman compose) project labels. Compose
// containers are labeled with the GOPOD service ID as the Compose project.
func containerBelongsToService(serviceID string, c podman.ContainerItem) bool {
	serviceID = strings.TrimSpace(serviceID)
	if serviceID == "" {
		return false
	}
	labels := c.Labels
	if labels["io.gopod.service"] == serviceID ||
		labels["com.docker.compose.project"] == serviceID ||
		labels["io.podman.compose.project"] == serviceID {
		return true
	}
	for _, n := range c.Names {
		clean := strings.TrimPrefix(n, "/")
		if clean == serviceID || strings.HasPrefix(clean, serviceID+"-") || strings.HasPrefix(clean, serviceID+"_") {
			return true
		}
	}
	return false
}
