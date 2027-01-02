package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
)

func buildPlatformRuntimeActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "runtime_inventory",
			Category:    "runtime",
			Description: "List Podman runtime inventory: containers, images, volumes, networks, pods, or quadlets.",
			InputSchema: objSchema(map[string]any{
				"kind": enumProp("Resource kind", "containers", "images", "volumes", "networks", "pods", "quadlets"),
			}, "kind"),
			Permission: auth.PermissionAccessRuntime,
			RiskLevel:  RiskRead,
			Run: func(ctx context.Context, _ Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Kind string `json:"kind"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Kind)) {
				case "containers":
					items, err := deps.Runtime.GetContainers(ctx)
					return map[string]any{"kind": "containers", "items": items}, err
				case "images":
					items, err := deps.Runtime.GetImages(ctx)
					return map[string]any{"kind": "images", "items": items}, err
				case "volumes":
					items, err := deps.Runtime.GetVolumes(ctx)
					return map[string]any{"kind": "volumes", "items": items}, err
				case "networks":
					items, err := deps.Runtime.GetNetworksInventory(ctx)
					return map[string]any{"kind": "networks", "items": items}, err
				case "pods":
					items, err := deps.Runtime.GetPods(ctx)
					return map[string]any{"kind": "pods", "items": items}, err
				case "quadlets":
					items, err := deps.Runtime.ListQuadlets(ctx)
					return map[string]any{"kind": "quadlets", "items": items}, err
				default:
					return nil, fmt.Errorf("%w: unsupported kind %q", ErrBadInput, in.Kind)
				}
			},
		},
		{
			Name:        "runtime_action",
			Category:    "runtime",
			Description: "Run a lifecycle action on a Podman container, pod, image, volume, or network (networks also support create, connect, and disconnect).",
			InputSchema: objSchema(map[string]any{
				"kind":      enumProp("Target resource kind", "container", "pod", "image", "volume", "network"),
				"id":        strProp("Container ID/name, pod ID/name, image ID, volume name, or network name"),
				"action":    enumProp("Action to run", "start", "stop", "restart", "remove", "create", "connect", "disconnect"),
				"container": strProp("Container ID or name (for network connect/disconnect)"),
				"internal":  boolProp("Create an internal isolated network (for network create)"),
				"subnet":    strProp("Optional CIDR subnet (for network create)"),
				"force":     boolProp("Force removal when applicable"),
			}, "kind", "id", "action"),
			Permission: auth.PermissionControlRuntime,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot run cluster-wide runtime mutations", ErrForbidden)
				}
				var in struct {
					Kind      string `json:"kind"`
					ID        string `json:"id"`
					Action    string `json:"action"`
					Container string `json:"container"`
					Internal  bool   `json:"internal"`
					Subnet    string `json:"subnet"`
					Force     bool   `json:"force"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				id := strings.TrimSpace(in.ID)
				if id == "" {
					return nil, fmt.Errorf("%w: id is required", ErrBadInput)
				}
				var err error
				switch strings.ToLower(strings.TrimSpace(in.Kind)) {
				case "container":
					switch strings.ToLower(in.Action) {
					case "start":
						err = deps.Runtime.StartContainer(ctx, id)
					case "stop":
						err = deps.Runtime.StopContainer(ctx, id)
					case "restart":
						err = deps.Runtime.RestartContainer(ctx, id)
					case "remove":
						err = deps.Runtime.DeleteContainer(ctx, id, in.Force)
					default:
						return nil, fmt.Errorf("%w: invalid container action %q", ErrBadInput, in.Action)
					}
				case "pod":
					switch strings.ToLower(in.Action) {
					case "start":
						err = deps.Runtime.StartPod(ctx, id)
					case "stop":
						err = deps.Runtime.StopPod(ctx, id)
					case "restart":
						err = deps.Runtime.RestartPod(ctx, id)
					case "remove":
						err = deps.Runtime.DeletePod(ctx, id, in.Force)
					default:
						return nil, fmt.Errorf("%w: invalid pod action %q", ErrBadInput, in.Action)
					}
				case "image":
					if strings.ToLower(in.Action) != "remove" {
						return nil, fmt.Errorf("%w: image only supports remove", ErrBadInput)
					}
					err = deps.Runtime.RemoveImage(ctx, id, in.Force)
				case "volume":
					if strings.ToLower(in.Action) != "remove" {
						return nil, fmt.Errorf("%w: volume only supports remove", ErrBadInput)
					}
					err = deps.Runtime.DeleteVolume(ctx, id, in.Force)
				case "network":
					switch strings.ToLower(in.Action) {
					case "create":
						err = deps.Runtime.CreateNetwork(ctx, id, in.Internal, in.Subnet)
					case "remove":
						err = deps.Runtime.RemoveNetwork(ctx, id)
					case "connect":
						if strings.TrimSpace(in.Container) == "" {
							return nil, fmt.Errorf("%w: container is required for network connect", ErrBadInput)
						}
						err = deps.Runtime.ConnectNetwork(ctx, id, in.Container)
					case "disconnect":
						if strings.TrimSpace(in.Container) == "" {
							return nil, fmt.Errorf("%w: container is required for network disconnect", ErrBadInput)
						}
						err = deps.Runtime.DisconnectNetwork(ctx, id, in.Container)
					default:
						return nil, fmt.Errorf("%w: invalid network action %q", ErrBadInput, in.Action)
					}
				default:
					return nil, fmt.Errorf("%w: unsupported kind %q", ErrBadInput, in.Kind)
				}
				if err != nil {
					return nil, err
				}
				return map[string]any{"success": true, "kind": in.Kind, "id": id, "action": in.Action}, nil
			},
		},
	}
}
