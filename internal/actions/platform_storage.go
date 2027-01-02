package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/storage"
)

func buildPlatformStorageActions(deps Deps) []Action {
	return []Action{
		{
			Name:        "backups_manage",
			Category:    "storage",
			Description: "Manage volume backups and snapshots: list, create, delete, or restore.",
			InputSchema: objSchema(map[string]any{
				"action":        enumProp("Backup action", "list", "create", "delete", "restore"),
				"projectId":     strProp("Project ID (for list/create)"),
				"serviceId":     strProp("Optional service ID (for create)"),
				"volumeName":    strProp("Volume name (for create)"),
				"snapshotId":    strProp("Snapshot ID (for delete/restore)"),
				"destinationId": strProp("Optional remote S3 destination ID (for create)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action        string `json:"action"`
					ProjectID     string `json:"projectId"`
					ServiceID     string `json:"serviceId"`
					VolumeName    string `json:"volumeName"`
					SnapshotID    string `json:"snapshotId"`
					DestinationID string `json:"destinationId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					pid := strings.TrimSpace(in.ProjectID)
					if pid != "" {
						if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
							return nil, err
						}
					}
					list, err := deps.Storage.ListSnapshots(ctx, pid)
					if err != nil {
						return nil, err
					}
					restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
					if !restricted {
						return map[string]any{"snapshots": list}, nil
					}
					out := make([]storage.VolumeSnapshot, 0, len(list))
					for _, s := range list {
						if allowed[s.ProjectID] {
							out = append(out, s)
						}
					}
					return map[string]any{"snapshots": out}, nil
				case "create":
					if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
						return nil, err
					}
					return deps.Storage.CreateSnapshot(ctx, storage.VolumeSnapshot{
						ProjectID:     strings.TrimSpace(in.ProjectID),
						ServiceID:     strings.TrimSpace(in.ServiceID),
						VolumeName:    strings.TrimSpace(in.VolumeName),
						DestinationID: strings.TrimSpace(in.DestinationID),
					})
				case "delete":
					snap, err := deps.Storage.GetSnapshot(ctx, strings.TrimSpace(in.SnapshotID))
					if err != nil || snap == nil {
						return nil, errors.New("snapshot not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.DeleteSnapshot(ctx, snap.ID); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "snapshotId": snap.ID}, nil
				case "restore":
					snap, err := deps.Storage.GetSnapshot(ctx, strings.TrimSpace(in.SnapshotID))
					if err != nil || snap == nil {
						return nil, errors.New("snapshot not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.RestoreSnapshot(ctx, snap.ID); err != nil {
						return nil, err
					}
					return map[string]any{"restored": true, "snapshotId": snap.ID}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, delete, or restore", ErrBadInput)
				}
			},
		},
		{
			Name:        "backup_verify",
			Category:    "storage",
			Description: "Verify a snapshot's remote S3 mirror: checks object existence, remote size vs recorded metadata, and returns ETag.",
			InputSchema: objSchema(map[string]any{
				"snapshotId": strProp("Snapshot ID to verify"),
			}, "snapshotId"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskRead,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					SnapshotID string `json:"snapshotId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				id := strings.TrimSpace(in.SnapshotID)
				if id == "" {
					return nil, fmt.Errorf("%w: snapshotId is required", ErrBadInput)
				}
				if deps.Storage == nil {
					return nil, errors.New("storage service unavailable")
				}
				snap, err := deps.Storage.GetSnapshot(ctx, id)
				if err != nil {
					return nil, err
				}
				if snap == nil {
					return nil, errors.New("snapshot not found")
				}
				if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
					return nil, err
				}
				return deps.Storage.VerifySnapshotRemote(ctx, id)
			},
		},
		{
			Name:        "backup_destinations",
			Category:    "storage",
			Description: "Manage remote S3-compatible backup destinations (AWS S3, Cloudflare R2, RustFS, MinIO): list, create, test, or delete.",
			InputSchema: objSchema(map[string]any{
				"action":         enumProp("Destination action", "list", "create", "test", "delete"),
				"destinationId":  strProp("Destination ID (for test/delete)"),
				"name":           strProp("Display name (for create)"),
				"endpoint":       strProp("S3 endpoint URL, e.g. https://s3.example.com (for create)"),
				"region":         strProp("S3 region, default us-east-1 (for create)"),
				"bucket":         strProp("Target bucket name (for create)"),
				"prefix":         strProp("Optional object key prefix (for create)"),
				"accessKey":      strProp("S3 access key ID (for create)"),
				"secretKey":      strProp("S3 secret access key (for create)"),
				"forcePathStyle": boolProp("Use path-style URLs for self-hosted S3/RustFS/MinIO (for create)"),
			}, "action"),
			Permission: auth.PermissionManageBackups,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action         string `json:"action"`
					DestinationID  string `json:"destinationId"`
					Name           string `json:"name"`
					Endpoint       string `json:"endpoint"`
					Region         string `json:"region"`
					Bucket         string `json:"bucket"`
					Prefix         string `json:"prefix"`
					AccessKey      string `json:"accessKey"`
					SecretKey      string `json:"secretKey"`
					ForcePathStyle bool   `json:"forcePathStyle"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				if caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: project-scoped tokens cannot manage global backup destinations", ErrForbidden)
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					dests, err := deps.Storage.ListDestinations(ctx)
					if err != nil {
						return nil, err
					}
					return map[string]any{"destinations": dests}, nil
				case "create":
					created, err := deps.Storage.CreateDestination(ctx, storage.BackupDestination{
						Name:      in.Name,
						Endpoint:  in.Endpoint,
						Region:    in.Region,
						Bucket:    in.Bucket,
						Prefix:    in.Prefix,
						AccessKey: in.AccessKey,
						SecretKey: in.SecretKey,
						PathStyle: in.ForcePathStyle,
					})
					if err != nil {
						return nil, err
					}
					return created, nil
				case "test":
					id := strings.TrimSpace(in.DestinationID)
					if id == "" {
						return nil, fmt.Errorf("%w: destinationId is required", ErrBadInput)
					}
					if err := deps.Storage.TestDestination(ctx, id, ""); err != nil {
						return map[string]any{"ok": false, "destinationId": id, "error": err.Error()}, nil //nolint:nilerr // structured probe failure result
					}
					return map[string]any{"ok": true, "destinationId": id}, nil
				case "delete":
					id := strings.TrimSpace(in.DestinationID)
					if id == "" {
						return nil, fmt.Errorf("%w: destinationId is required", ErrBadInput)
					}
					if err := deps.Storage.DeleteDestination(ctx, id); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "destinationId": id}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, test, or delete", ErrBadInput)
				}
			},
		},
		{
			Name:        "backup_schedules",
			Category:    "storage",
			Description: "Manage automated cron backup schedules for volumes, databases (db:postgres, etc.), or system:gopod: list, create, toggle, or delete.",
			InputSchema: objSchema(map[string]any{
				"action":         enumProp("Schedule action", "list", "create", "toggle", "delete"),
				"scheduleId":     strProp("Schedule ID (for toggle/delete)"),
				"projectId":      strProp("Project ID (for list/create)"),
				"serviceId":      strProp("Optional service ID (required for db:<engine> schedules)"),
				"volumeName":     strProp("Target volume name, system:gopod, or db:<engine> (for create)"),
				"cron":           strProp("5-field cron expression, e.g. '0 2 * * *' (for create)"),
				"label":          strProp("Human-readable label (for create)"),
				"retentionCount": intProp("Number of snapshots to retain (default 7)"),
				"destinationId":  strProp("Optional S3 destination ID for automatic remote mirroring"),
				"enabled":        boolProp("Whether the schedule starts enabled (default true)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action         string `json:"action"`
					ScheduleID     string `json:"scheduleId"`
					ProjectID      string `json:"projectId"`
					ServiceID      string `json:"serviceId"`
					VolumeName     string `json:"volumeName"`
					Cron           string `json:"cron"`
					Label          string `json:"label"`
					RetentionCount int    `json:"retentionCount"`
					DestinationID  string `json:"destinationId"`
					Enabled        *bool  `json:"enabled"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "list":
					pid := strings.TrimSpace(in.ProjectID)
					if pid != "" {
						if err := ensureProjectAccess(ctx, caller, deps.Access, pid); err != nil {
							return nil, err
						}
					}
					list, err := deps.Storage.ListSchedules(ctx, pid)
					if err != nil {
						return nil, err
					}
					restricted, allowed := caller.AllowedProjectSet(ctx, deps.Access)
					if !restricted {
						return map[string]any{"schedules": list}, nil
					}
					out := make([]storage.VolumeSchedule, 0, len(list))
					for _, sc := range list {
						if allowed[sc.ProjectID] {
							out = append(out, sc)
						}
					}
					return map[string]any{"schedules": out}, nil
				case "create":
					if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
						return nil, err
					}
					enabled := true
					if in.Enabled != nil {
						enabled = *in.Enabled
					}
					return deps.Storage.CreateSchedule(ctx, storage.VolumeSchedule{
						ProjectID:      strings.TrimSpace(in.ProjectID),
						ServiceID:      strings.TrimSpace(in.ServiceID),
						VolumeName:     strings.TrimSpace(in.VolumeName),
						Cron:           strings.TrimSpace(in.Cron),
						Label:          strings.TrimSpace(in.Label),
						RetentionCount: in.RetentionCount,
						DestinationID:  strings.TrimSpace(in.DestinationID),
						Enabled:        enabled,
					})
				case "toggle":
					sched, err := deps.Storage.GetSchedule(ctx, strings.TrimSpace(in.ScheduleID))
					if err != nil || sched == nil {
						return nil, errors.New("schedule not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, sched.ProjectID); err != nil {
						return nil, err
					}
					return deps.Storage.ToggleSchedule(ctx, sched.ID)
				case "delete":
					sched, err := deps.Storage.GetSchedule(ctx, strings.TrimSpace(in.ScheduleID))
					if err != nil || sched == nil {
						return nil, errors.New("schedule not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, sched.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.DeleteSchedule(ctx, sched.ID); err != nil {
						return nil, err
					}
					return map[string]any{"deleted": true, "scheduleId": sched.ID}, nil
				default:
					return nil, fmt.Errorf("%w: action must be list, create, toggle, or delete", ErrBadInput)
				}
			},
		},
		{
			Name:        "db_backup_restore",
			Category:    "storage",
			Description: "Run a logical database dump (pg_dump/mysqldump/mongodump/redis) with optional S3 mirroring, or restore a saved DB dump snapshot.",
			InputSchema: objSchema(map[string]any{
				"action":        enumProp("Database backup action", "dump", "restore"),
				"projectId":     strProp("Project ID (for dump)"),
				"serviceId":     strProp("Service ID (for dump, or target service for restore)"),
				"containerName": strProp("Optional container name override (useful for multi-container Compose/Quadlet stacks)"),
				"engine":        enumProp("Database engine (for dump)", "postgres", "mysql", "mariadb", "mongodb", "redis"),
				"database":      strProp("Database name"),
				"username":      strProp("Database username"),
				"password":      strProp("Database password (optional if present in service env)"),
				"destinationId": strProp("Optional S3 destination ID to mirror the dump remotely"),
				"snapshotId":    strProp("Saved snapshot ID (for restore)"),
			}, "action"),
			Permission:    auth.PermissionManageBackups,
			RiskLevel:     RiskWrite,
			ProjectScoped: true,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Action        string `json:"action"`
					ProjectID     string `json:"projectId"`
					ServiceID     string `json:"serviceId"`
					ContainerName string `json:"containerName"`
					Engine        string `json:"engine"`
					Database      string `json:"database"`
					Username      string `json:"username"`
					Password      string `json:"password"`
					DestinationID string `json:"destinationId"`
					SnapshotID    string `json:"snapshotId"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "dump":
					if err := ensureProjectAccess(ctx, caller, deps.Access, in.ProjectID); err != nil {
						return nil, err
					}
					return deps.Storage.CreateDatabaseDump(ctx, storage.DatabaseDumpRequest{
						ProjectID:     strings.TrimSpace(in.ProjectID),
						ServiceID:     strings.TrimSpace(in.ServiceID),
						ContainerName: strings.TrimSpace(in.ContainerName),
						Engine:        strings.TrimSpace(in.Engine),
						Database:      strings.TrimSpace(in.Database),
						Username:      strings.TrimSpace(in.Username),
						Password:      in.Password,
						DestinationID: strings.TrimSpace(in.DestinationID),
					})
				case "restore":
					snap, err := deps.Storage.GetSnapshot(ctx, strings.TrimSpace(in.SnapshotID))
					if err != nil || snap == nil {
						return nil, errors.New("snapshot not found")
					}
					if err := ensureProjectAccess(ctx, caller, deps.Access, snap.ProjectID); err != nil {
						return nil, err
					}
					if err := deps.Storage.RestoreSnapshotWithOptions(ctx, snap.ID, storage.DatabaseRestoreRequest{
						ServiceID:     strings.TrimSpace(in.ServiceID),
						ContainerName: strings.TrimSpace(in.ContainerName),
						Database:      strings.TrimSpace(in.Database),
						Username:      strings.TrimSpace(in.Username),
						Password:      in.Password,
					}); err != nil {
						return nil, err
					}
					return map[string]any{"restored": true, "snapshotId": snap.ID}, nil
				default:
					return nil, fmt.Errorf("%w: action must be dump or restore", ErrBadInput)
				}
			},
		},
		{
			Name:        "storage_gc",
			Category:    "storage",
			Description: "Preview reclaimable storage artifacts or run garbage collection safely.",
			InputSchema: objSchema(map[string]any{
				"mode":           enumProp("GC mode", "preview", "run"),
				"includeVolumes": boolProp("Include orphaned volumes when running GC"),
			}, "mode"),
			Permission: auth.PermissionControlRuntime,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				var in struct {
					Mode           string `json:"mode"`
					IncludeVolumes bool   `json:"includeVolumes"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Mode)) {
				case "preview":
					return deps.Services.GCPreview(ctx)
				case "run":
					if caller.IsProjectScopedToken() {
						return nil, fmt.Errorf("%w: project-scoped tokens cannot run cluster-wide garbage collection", ErrForbidden)
					}
					return deps.Services.RunGC(ctx, services.GCScopeAll, in.IncludeVolumes, nil)
				default:
					return nil, fmt.Errorf("%w: mode must be preview or run", ErrBadInput)
				}
			},
		},
		{
			Name:        "system_backup_recovery_key",
			Category:    "storage",
			Description: "Manage optional X25519 asymmetric recovery key encryption for GoPod system backups (admin only): status, generate, disable, or test_decrypt.",
			InputSchema: objSchema(map[string]any{
				"action":     enumProp("Operation", "status", "generate", "disable", "test_decrypt"),
				"snapshotId": strProp("System backup snapshot ID (for test_decrypt)"),
				"secret":     strProp("Private recovery key or GOPOD_BACKUP_PASSPHRASE (for test_decrypt)"),
			}, "action"),
			Permission: auth.PermissionManageBackups,
			RiskLevel:  RiskWrite,
			Run: func(ctx context.Context, caller Caller, raw json.RawMessage) (any, error) {
				if caller.User == nil || !caller.User.IsAdmin() || caller.IsProjectScopedToken() {
					return nil, fmt.Errorf("%w: administrator privileges required", ErrForbidden)
				}
				if deps.Storage == nil {
					return nil, errors.New("storage service unavailable")
				}
				var in struct {
					Action     string `json:"action"`
					SnapshotID string `json:"snapshotId"`
					Secret     string `json:"secret"`
				}
				if err := decodeArgs(raw, &in); err != nil {
					return nil, err
				}
				switch strings.ToLower(strings.TrimSpace(in.Action)) {
				case "status":
					return deps.Storage.GetRecoveryKeyStatus(ctx), nil
				case "generate":
					return deps.Storage.GenerateRecoveryKey(ctx)
				case "disable":
					if err := deps.Storage.DisableRecoveryKey(ctx); err != nil {
						return nil, err
					}
					return map[string]any{"disabled": true}, nil
				case "test_decrypt":
					if strings.TrimSpace(in.SnapshotID) == "" || strings.TrimSpace(in.Secret) == "" {
						return nil, fmt.Errorf("%w: snapshotId and secret are required for test_decrypt", ErrBadInput)
					}
					return deps.Storage.TestDecryptBackupKey(ctx, strings.TrimSpace(in.SnapshotID), in.Secret)
				default:
					return nil, fmt.Errorf("%w: action must be status, generate, disable, or test_decrypt", ErrBadInput)
				}
			},
		},
	}
}
