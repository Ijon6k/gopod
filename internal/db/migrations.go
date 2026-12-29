package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

func (d *DB) migrate() error {
	if _, err := d.ExecContext(context.Background(), `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
	`); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	entries, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("list embedded migrations: %w", err)
	}
	sort.Strings(entries)

	for _, entry := range entries {
		var exists int
		if err := d.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, entry).Scan(&exists); err != nil {
			return fmt.Errorf("check migration %s: %w", entry, err)
		}
		if exists > 0 {
			continue
		}

		sqlBytes, err := migrationFS.ReadFile(entry)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", entry, err)
		}

		tx, err := d.BeginTx(context.Background(), nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", entry, err)
		}
		if _, err := tx.ExecContext(context.Background(), string(sqlBytes)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", entry, err)
		}
		if _, err := tx.ExecContext(context.Background(), `INSERT INTO schema_migrations (version) VALUES (?)`, entry); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", entry, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", entry, err)
		}
	}

	if err := d.migrateData(); err != nil {
		return err
	}
	return nil
}

// Data migrations are keyed by PRAGMA user_version; each entry runs once.
var dataMigrations = []string{
	// auto_deploy existed as an inert column, so every stored false value is
	// the zero value rather than an operator choice. Start everyone enabled.
	"UPDATE services SET auto_deploy = 1",
	// Ensure system placeholder project exists for platform disaster recovery snapshots & schedules.
	"INSERT OR IGNORE INTO projects (id, name, description) VALUES ('system', 'GoPod System', 'Internal system placeholder for platform disaster recovery snapshots')",
	// Backfill existing member accounts with safe developer defaults on upgrade so
	// they retain expected access; newly created member accounts start least-privilege false.
	`UPDATE users SET permissions_json = '{"canCreateServices":true,"canDeployServices":true,"canManageDomains":true,"canManageBackups":true,"canViewMonitoring":true,"canViewActivity":true}' WHERE LOWER(role) = 'member' AND (permissions_json IS NULL OR permissions_json = '' OR permissions_json = '{}')`,
	// Ensure existing session rows start with non-null last_seen_at.
	"UPDATE sessions SET last_seen_at = created_at WHERE last_seen_at IS NULL",
}

func (d *DB) migrateData() error {
	var version int
	if err := d.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read PRAGMA user_version: %w", err)
	}
	for i := version; i < len(dataMigrations); i++ {
		if _, err := d.ExecContext(context.Background(), dataMigrations[i]); err != nil {
			return fmt.Errorf("data migration %d %q: %w", i, dataMigrations[i], err)
		}
		if _, err := d.ExecContext(context.Background(), fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			return fmt.Errorf("advance PRAGMA user_version to %d: %w", i+1, err)
		}
	}
	return nil
}
