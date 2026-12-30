package runtime

import (
	"context"
	"sort"
	"strings"

	"github.com/ijon6k/gopod/internal/podman"
)

// NetworkInventory extends a Podman network listing with the containers and
// network aliases currently attached to it. This makes ingress/bridge routing
// problems diagnosable directly from runtime_inventory(networks).
type NetworkInventory struct {
	podman.NetworkItem
	Containers []string            `json:"containers"`
	Aliases    map[string][]string `json:"aliases,omitempty"`
}

// GetNetworksInventory returns every Podman network with its attached
// containers and aliases. Inspect failures for individual containers are
// tolerated so one unhealthy container cannot hide the whole inventory.
func (s *Service) GetNetworksInventory(ctx context.Context) ([]NetworkInventory, error) {
	nets, err := s.client.GetNetworks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]NetworkInventory, len(nets))
	byName := make(map[string]*NetworkInventory, len(nets))
	for i, n := range nets {
		out[i] = NetworkInventory{NetworkItem: n, Containers: []string{}}
		byName[n.Name] = &out[i]
	}
	containers, err := s.client.GetContainers(ctx)
	if err != nil {
		// Network list alone is still useful.
		return out, nil //nolint:nilerr // best-effort container enrichment
	}
	for _, ctr := range containers {
		cname := ctr.ID
		for _, n := range ctr.Names {
			if clean := strings.TrimPrefix(n, "/"); clean != "" {
				cname = clean
				break
			}
		}
		insp, inspErr := s.client.InspectContainerFull(ctx, ctr.ID)
		if inspErr != nil || insp == nil {
			continue
		}
		for netName, netInfo := range insp.NetworkSettings.Networks {
			item := byName[netName]
			if item == nil {
				continue
			}
			item.Containers = append(item.Containers, cname)
			if len(netInfo.Aliases) > 0 {
				if item.Aliases == nil {
					item.Aliases = make(map[string][]string)
				}
				item.Aliases[cname] = netInfo.Aliases
			}
		}
	}
	for i := range out {
		sort.Strings(out[i].Containers)
	}
	return out, nil
}
