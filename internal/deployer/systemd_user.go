package deployer

import (
	"context"

	"github.com/ijon6k/gopod/internal/systemd"
)

// Compatibility aliases and Deployer delegates for the extracted internal/systemd package.
func querySystemdUnitsViaBus(ctx context.Context, unitNames ...string) map[string]SystemdUnitState {
	return systemd.QueryUnitsViaBus(ctx, unitNames...)
}

func (d *Deployer) hasUserManager() bool {
	return systemd.HasUserManager()
}

// HasUserManager reports whether a systemd user manager is reachable.
func (d *Deployer) HasUserManager() bool {
	return d.hasUserManager()
}

func (d *Deployer) systemctlUser(ctx context.Context, args ...string) (string, error) {
	return systemd.RunUser(ctx, d.setupCmdEnv, args...)
}

// SystemctlUser executes a systemctl --user command with the deployer's environment.
func (d *Deployer) SystemctlUser(ctx context.Context, args ...string) (string, error) {
	return d.systemctlUser(ctx, args...)
}

func (d *Deployer) isUnitActive(ctx context.Context, unit string) bool {
	return systemd.IsUnitActive(ctx, d.setupCmdEnv, unit)
}

// IsUnitActive reports whether the given systemd user unit is active.
func (d *Deployer) IsUnitActive(ctx context.Context, unit string) bool {
	return d.isUnitActive(ctx, unit)
}
