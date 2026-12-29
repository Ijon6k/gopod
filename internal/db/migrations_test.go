package db

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestMigrateBackfillsAutoDeployOnce(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "migration.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer database.Close()

	if _, err := database.Exec(`INSERT INTO projects (id, name) VALUES ('p1', 'project')`); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO services (id, project_id, name, type, auto_deploy) VALUES ('s1', 'p1', 'svc', 'application', 0)`); err != nil {
		t.Fatalf("insert service: %v", err)
	}

	// Simulate a database created before the one-time backfill ran.
	if _, err := database.Exec("PRAGMA user_version = 0"); err != nil {
		t.Fatalf("reset user_version: %v", err)
	}
	if err := database.migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var autoDeploy int
	if err := database.QueryRow(`SELECT auto_deploy FROM services WHERE id = 's1'`).Scan(&autoDeploy); err != nil {
		t.Fatalf("read auto_deploy: %v", err)
	}
	if autoDeploy != 1 {
		t.Fatalf("expected the first migration to enable auto-deploy, got %d", autoDeploy)
	}

	// A later explicit opt-out must survive subsequent startups.
	if _, err := database.Exec(`UPDATE services SET auto_deploy = 0 WHERE id = 's1'`); err != nil {
		t.Fatalf("disable auto-deploy: %v", err)
	}
	if err := database.migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if err := database.QueryRow(`SELECT auto_deploy FROM services WHERE id = 's1'`).Scan(&autoDeploy); err != nil {
		t.Fatalf("read auto_deploy: %v", err)
	}
	if autoDeploy != 0 {
		t.Fatalf("data migration ran twice and re-enabled auto-deploy")
	}
}

func TestMigrateSystemProjectAndVolumeSnapshots(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "system_snap.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer database.Close()

	// Verify system project exists
	var sysName string
	err = database.QueryRow(`SELECT name FROM projects WHERE id = 'system'`).Scan(&sysName)
	if err != nil {
		t.Fatalf("system project missing after migrate: %v", err)
	}

	// Verify inserting a system snapshot succeeds with foreign keys enabled
	_, err = database.Exec(`
		INSERT INTO volume_snapshots (id, project_id, service_id, volume_name, filename, size, size_bytes, status, compression)
		VALUES ('snap-sys-1', 'system', 'gopod', 'system:gopod', 'backup.tar.gz', '1.2 MB', 123456, 'completed', 'gzip')
	`)
	if err != nil {
		t.Fatalf("inserting system snapshot failed: %v", err)
	}

	// Verify inserting a system schedule succeeds with foreign keys enabled
	_, err = database.Exec(`
		INSERT INTO volume_schedules (id, project_id, service_id, volume_name, cron, label, retention_count, enabled)
		VALUES ('sched-sys-1', 'system', 'gopod', 'system:gopod', '0 3 * * *', 'System Backup', 7, 1)
	`)
	if err != nil {
		t.Fatalf("inserting system schedule failed: %v", err)
	}
}

func TestConcurrentWritesNoBusyError(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer database.Close()

	const workers = 20
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("proj-%d", idx)
			_, err := database.Exec(`INSERT INTO projects (id, name) VALUES (?, ?)`, id, id)
			if err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent insert failed: %v", err)
	}

	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM projects WHERE id LIKE 'proj-%'`).Scan(&count); err != nil {
		t.Fatalf("count projects: %v", err)
	}
	if count != workers {
		t.Fatalf("expected %d rows, got %d", workers, count)
	}
}

func TestSchemaMigrationsIdempotentAndTracked(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "tracked.db")
	first, err := Open(dbPath)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	var count int
	if err := first.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 'migrations/0001_init.sql'`).Scan(&count); err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 0001_init.sql recorded once, got %d", count)
	}
	_ = first.Close()

	second, err := Open(dbPath)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer second.Close()
	if err := second.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 'migrations/0001_init.sql'`).Scan(&count); err != nil {
		t.Fatalf("query schema_migrations after reopen: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected idempotent migration count 1 after reopen, got %d", count)
	}
}
