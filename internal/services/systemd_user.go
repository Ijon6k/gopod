package services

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

func (d *Deployer) systemctlUser(ctx context.Context, args ...string) (string, error) {
	return systemd.RunUser(ctx, d.setupCmdEnv, args...)
}

func (d *Deployer) isUnitActive(ctx context.Context, unit string) bool {
	return systemd.IsUnitActive(ctx, d.setupCmdEnv, unit)
}
