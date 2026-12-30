package db

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // registers the sqlite driver
)

// DB wraps sql.DB with application-specific helpers.
type DB struct {
	*sql.DB
	path string
}

// Open initializes SQLite connection with WAL mode and runs migrations.
func Open(customPath string) (*DB, error) {
	dbPath := customPath
	if dbPath == "" {
		dbPath = os.Getenv("GOPOD_DB_PATH")
	}
	if dbPath == "" {
		if _, err := os.Stat("/app/data"); err == nil {
			dbPath = "/app/data/gopod.db"
		} else if _, err := os.Stat("../data"); err == nil {
			// When running from backend/ subdirectory during local development
			dbPath = "../data/gopod.db"
		} else if _, err := os.Stat("data"); err == nil {
			// When running from repository root
			dbPath = "data/gopod.db"
		} else {
			home, err := os.UserHomeDir()
			if err == nil {
				dbPath = filepath.Join(home, ".local", "share", "gopod", "data", "gopod.db")
			} else {
				dbPath = "gopod.db"
			}
		}
	}

	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create db directory %s: %w", dir, err)
	}

	dsn := fmt.Sprintf("%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)", dbPath)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// Serialize SQLite access through a single connection while keeping WAL mode
	// and busy_timeout enabled so concurrent writes never fail with SQLITE_BUSY.
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)
	// Bounded connection lifetimes: every modernc.org/sqlite connection owns a
	// page cache that fills toward a ~2 MiB ceiling inside the Go heap. Without
	// an idle/lifetime bound, connections opened during traffic bursts never
	// close and their page caches stay resident forever (a durable share of
	// the process's steady-state heap).
	conn.SetConnMaxIdleTime(5 * time.Minute)
	conn.SetConnMaxLifetime(time.Hour)

	if err := conn.PingContext(context.Background()); err != nil {
		return nil, fmt.Errorf("failed to ping sqlite database: %w", err)
	}

	database := &DB{DB: conn, path: dbPath}
	if err := database.migrate(); err != nil {
		return nil, fmt.Errorf("database migration failed: %w", err)
	}

	if err := database.seedIfEmpty(); err != nil {
		log.Printf("[WARN] Seeding initial data failed: %v", err)
	}

	log.Printf("[OK] SQLite database ready at: %s (WAL mode)", dbPath)
	return database, nil
}

// Path returns the physical file location.
func (d *DB) Path() string {
	return d.path
}
