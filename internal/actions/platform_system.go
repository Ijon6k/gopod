package actions

import (
	"context"
	"encoding/json"

	"github.com/ijon6k/gopod/internal/auth"
)

func buildPlatformSystemActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "system_health",
			Category:    "system",
			Description: "Check GOPOD control-plane health, Podman socket status, and running version.",
			InputSchema: objSchema(nil),
			Permission:  auth.PermissionViewMonitoring,
			RiskLevel:   RiskRead,
			Run: func(_ context.Context, _ Caller, _ json.RawMessage) (any, error) {
				socketOK := false
				socketPath := ""
				if deps.Runtime != nil {
					socketOK = deps.Runtime.PingSocket()
					socketPath = deps.Runtime.SocketPath()
				}
				status := "healthy"
				if !socketOK {
					status = "degraded"
				}
				return map[string]any{
					"status":           status,
					"version":          deps.Version,
					"podmanSocket":     socketPath,
					"podman_socket_ok": socketOK,
				}, nil
			},
		},
	}
}
