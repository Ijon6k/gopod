package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/workload"
)

func buildWorkloadsEnvironmentActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "env_list",
			Category:    "environment",
			Description: "List environment variable keys for a service. Secret values are masked (write-only by default). Use format=file to retrieve the full .env text with comments and ordering preserved.",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Service ID"),
				"format":    enumProp("Output format", "keyvalue", "file"),
			}, "serviceId"),
			Permission:    auth.PermissionViewMonitoring,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string `json:"serviceId"`
					Format    string `json:"format"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				if strings.EqualFold(strings.TrimSpace(in.Format), "file") {
					rawFile := svc.EnvRaw
					if rawFile == "" {
						var b strings.Builder
						for _, ev := range svc.EnvVars {
							b.WriteString(ev.Key + "=" + ev.Value + "\n")
						}
						rawFile = b.String()
					}
					secretKeys := map[string]bool{}
					for _, ev := range svc.EnvVars {
						if ev.Secret {
							secretKeys[ev.Key] = true
						}
					}
					return map[string]any{"serviceId": svc.ID, "format": "file", "content": maskEnvFile(rawFile, secretKeys)}, nil
				}
				redacted := services.RedactEnvVars(svc.EnvVars)
				return map[string]any{"serviceId": svc.ID, "envVars": redacted}, nil
			},
		},
		{
			Name:        "env_set",
			Category:    "environment",
			Description: "Upsert or remove environment variables on a service.",
			InputSchema: objSchema(map[string]any{
				"serviceId":  strProp("Service ID"),
				"rawContent": strProp("Full .env file text preserving comments/order (runtime extracts KEY=VALUE only)"),
				"dryRun":     boolProp("Preview added/changed/removed keys without saving"),
				"upsert": map[string]any{
					"type":        "array",
					"description": "Environment variables to add or update",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"key":    strProp("Variable name"),
							"value":  strProp("Variable value"),
							"secret": boolProp("Mark variable as secret (masked on read)"),
						},
						"required": []string{"key", "value"},
					},
				},
				"remove": map[string]any{
					"type":        "array",
					"description": "Variable keys to remove",
					"items":       map[string]any{"type": "string"},
				},
			}, "serviceId"),
			Permission:    auth.PermissionDeployServices,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID  string            `json:"serviceId"`
					RawContent *string           `json:"rawContent"`
					DryRun     bool              `json:"dryRun"`
					Upsert     []workload.EnvVar `json:"upsert"`
					Remove     []string          `json:"remove"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				oldVars := append([]workload.EnvVar(nil), svc.EnvVars...)
				var merged []workload.EnvVar
				newRaw := svc.EnvRaw
				if in.RawContent != nil {
					restored := restoreMaskedSecretsInRawEnv(*in.RawContent, oldVars)
					parsed, perr := parseEnvFile(restored)
					if perr != nil {
						return nil, perr
					}
					merged = mergeEnvVarsWithSecretFlags(parsed, oldVars)
					newRaw = restored
				} else {
					removeSet := make(map[string]bool, len(in.Remove))
					for _, k := range in.Remove {
						removeSet[strings.TrimSpace(k)] = true
					}
					idx := make(map[string]int, len(oldVars))
					merged = make([]workload.EnvVar, 0, len(oldVars)+len(in.Upsert))
					for _, ev := range oldVars {
						if removeSet[ev.Key] {
							continue
						}
						idx[ev.Key] = len(merged)
						merged = append(merged, ev)
					}
					canReveal := caller.HasPermission(auth.PermissionRevealSecrets)
					for _, ev := range in.Upsert {
						k := strings.TrimSpace(ev.Key)
						if k == "" {
							continue
						}
						if strings.ContainsAny(k, "\r\n\x00=") || strings.ContainsAny(ev.Value, "\r\n\x00") {
							return nil, fmt.Errorf("%w: env key or value for %q must not contain newlines or NUL bytes", ErrBadInput, k)
						}
						ev.Key = k
						if pos, ok := idx[k]; ok {
							if merged[pos].Secret && !canReveal {
								ev.Secret = true
							}
							if merged[pos].Secret && ev.Value == workload.EnvSecretMask {
								ev.Value = merged[pos].Value
							}
							merged[pos] = ev
						} else {
							idx[k] = len(merged)
							merged = append(merged, ev)
						}
					}
					if newRaw != "" {
						updatedRaw, rerr := applyItemsToRawEnv(newRaw, in.Upsert, in.Remove)
						if rerr != nil {
							return nil, rerr
						}
						newRaw = updatedRaw
					}
				}
				diff := diffEnvVars(oldVars, merged)
				if in.DryRun {
					return map[string]any{"serviceId": svc.ID, "dryRun": true, "diff": diff}, nil
				}
				svc.EnvVars = merged
				svc.EnvRaw = newRaw
				if err := deps.Services.UpdateService(ctx, *svc); err != nil {
					return nil, err
				}
				return map[string]any{"serviceId": svc.ID, "envVars": services.RedactEnvVars(svc.EnvVars), "diff": diff}, nil
			},
		},
		{
			Name:        "env_reveal",
			Category:    "environment",
			Description: "Reveal decrypted values for requested secret environment variable keys (requires explicit canRevealSecrets permission).",
			InputSchema: objSchema(map[string]any{
				"serviceId": strProp("Service ID"),
				"keys": map[string]any{
					"type":        "array",
					"description": "Keys to reveal (empty reveals all secret keys)",
					"items":       map[string]any{"type": "string"},
				},
			}, "serviceId"),
			Permission:    auth.PermissionRevealSecrets,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					ServiceID string   `json:"serviceId"`
					Keys      []string `json:"keys"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				svc, err := deps.Services.GetService(ctx, strings.TrimSpace(in.ServiceID))
				if err != nil || svc == nil {
					return nil, errors.New("service not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, svc.ProjectID); err != nil {
					return nil, err
				}
				keys := in.Keys
				if len(keys) == 0 {
					for _, ev := range svc.EnvVars {
						keys = append(keys, ev.Key)
					}
				}
				vals, err := deps.Services.RevealEnvValues(ctx, svc.ID, keys)
				if err != nil {
					return nil, err
				}
				return map[string]any{"serviceId": svc.ID, "values": vals}, nil
			},
		},
	}
}
