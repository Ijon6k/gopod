package storage

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ijon6k/gopod/internal/db"
)

func TestDetectDatabaseEngine(t *testing.T) {
	cases := []struct {
		name     string
		image    string
		env      map[string]string
		expected string
	}{
		{
			name:     "postgres by image",
			image:    "docker.io/library/postgres:16-alpine",
			env:      map[string]string{},
			expected: "postgres",
		},
		{
			name:     "mariadb by image",
			image:    "docker.io/library/mariadb:11.4",
			env:      map[string]string{},
			expected: "mariadb",
		},
		{
			name:     "mysql by image",
			image:    "docker.io/library/mysql:8.0",
			env:      map[string]string{},
			expected: "mysql",
		},
		{
			name:     "redis by image",
			image:    "docker.io/library/redis:7-alpine",
			env:      map[string]string{},
			expected: "redis",
		},
		{
			name:     "valkey by image",
			image:    "docker.io/valkey/valkey:8",
			env:      map[string]string{},
			expected: "redis",
		},
		{
			name:     "mongo by image",
			image:    "docker.io/library/mongo:6",
			env:      map[string]string{},
			expected: "mongodb",
		},
		{
			name:     "postgres by env",
			image:    "custom-app:latest",
			env:      map[string]string{"POSTGRES_PASSWORD": "secret"},
			expected: "postgres",
		},
		{
			name:     "mysql by env",
			image:    "custom-app:latest",
			env:      map[string]string{"MYSQL_ROOT_PASSWORD": "secret"},
			expected: "mysql",
		},
		{
			name:     "custom fallback",
			image:    "custom-app:latest",
			env:      map[string]string{"APP_PORT": "3000"},
			expected: "custom",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectDatabaseEngine(tc.image, tc.env)
			if got != tc.expected {
				t.Fatalf("expected engine %s, got %s", tc.expected, got)
			}
		})
	}
}

func TestRestoreSnapshotGuardsAndValidation(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "restore.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	svc := NewService(NewSQLiteRepository(database.DB))
	svc.SetSystemSource(database.DB, t.TempDir())
	ctx := context.Background()

	// Unsupported system archive restore stays rejected
	_ = svc.repo.CreateSnapshot(ctx, VolumeSnapshot{
		ID:         "sys-1",
		ProjectID:  "system",
		VolumeName: "system:gopod",
		Filename:   "sys.tar.gz",
	})
	if err := svc.RestoreSnapshot(ctx, "sys-1"); !errors.Is(err, ErrSystemRestoreUnsupported) {
		t.Fatalf("expected ErrSystemRestoreUnsupported, got %v", err)
	}

	// Database dump restore rejects missing running container / leading-dash credentials
	_ = svc.repo.CreateSnapshot(ctx, VolumeSnapshot{
		ID:         "db-snap-1",
		ProjectID:  "system",
		VolumeName: "db:postgres",
		Filename:   "db-postgres.sql.gz",
	})
	// Re-insert under non-system project to exercise DB validation branch
	_, _ = database.Exec(`INSERT OR IGNORE INTO projects (id, name) VALUES ('proj-1', 'App')`)
	_ = svc.repo.CreateSnapshot(ctx, VolumeSnapshot{
		ID:         "db-snap-2",
		ProjectID:  "proj-1",
		ServiceID:  "",
		VolumeName: "db:postgres",
		Filename:   "db-postgres.sql.gz",
	})
	err = svc.RestoreSnapshotWithOptions(ctx, "db-snap-2", DatabaseRestoreRequest{
		Username: "-baduser",
	})
	if err == nil || (!strings.Contains(err.Error(), "snapshot file missing") && !strings.Contains(err.Error(), "serviceId")) {
		t.Fatalf("expected missing snapshot / validation error, got: %v", err)
	}
}

func TestPickMatchingComposeDatabaseContainer(t *testing.T) {
	cands := []containerCandidate{
		{Name: "my-app-memos_app_1", Image: "ghcr.io/usememos/memos:stable"},
		{Name: "my-app-memos_db_1", Image: "docker.io/library/postgres:16-alpine"},
		{Name: "my-app-memos_redis_1", Image: "docker.io/library/redis:7-alpine"},
	}

	if got := pickMatchingContainer(cands, "postgres", ""); got != "my-app-memos_db_1" {
		t.Fatalf("expected postgres container, got %q", got)
	}
	if got := pickMatchingContainer(cands, "redis", ""); got != "my-app-memos_redis_1" {
		t.Fatalf("expected redis container, got %q", got)
	}
	if got := pickMatchingContainer(cands, "postgres", "my-app-memos_redis_1"); got != "my-app-memos_redis_1" {
		t.Fatalf("expected explicit override to win, got %q", got)
	}
	if !matchesServiceContainerName("my-app-memos_db_1", "my-app-memos") {
		t.Fatal("expected compose underscore prefix to match serviceID")
	}
}

func TestSelectServiceContainerByMemberNameAndEngineErrors(t *testing.T) {
	// Quadlet stack: app containers come first and the DB image is a custom
	// pgvector image whose name does not contain "postgres".
	cands := []containerCandidate{
		{Name: "codeva-codeva-4fe3db-admin", Image: "ghcr.io/ijon6k/codeva-admin:sha-622fcb4"},
		{Name: "codeva-codeva-4fe3db-api", Image: "ghcr.io/ijon6k/codeva-api:sha-622fcb4"},
		{Name: "codeva-codeva-4fe3db-db", Image: "docker.io/pgvector/pgvector:pg16"},
	}
	if got := pickMatchingContainer(cands, "postgres", ""); got != "codeva-codeva-4fe3db-db" {
		t.Fatalf("expected -db member via name fallback, got %q", got)
	}
	if got, err := selectServiceContainer(cands, "postgres", "codeva-codeva-4fe3db-db"); err != nil || got != "codeva-codeva-4fe3db-db" {
		t.Fatalf("explicit override failed: got %q err=%v", got, err)
	}
	// No DB container present: must fail clearly rather than exec into the first app container.
	appOnly := []containerCandidate{
		{Name: "codeva-codeva-4fe3db-admin", Image: "ghcr.io/ijon6k/codeva-admin:sha-622fcb4"},
		{Name: "codeva-codeva-4fe3db-api", Image: "ghcr.io/ijon6k/codeva-api:sha-622fcb4"},
	}
	if got, err := selectServiceContainer(appOnly, "postgres", ""); err == nil || got != "" {
		t.Fatalf("expected no-engine-match error, got %q err=%v", got, err)
	} else if !strings.Contains(err.Error(), "codeva-codeva-4fe3db-admin") || !strings.Contains(err.Error(), "containerName") {
		t.Fatalf("error should list candidates and hint containerName, got: %v", err)
	}
	if _, err := selectServiceContainer(cands, "postgres", "missing-db"); err == nil || !strings.Contains(err.Error(), "available") {
		t.Fatalf("expected explicit missing override error with available list, got: %v", err)
	}
	// Requesting the wrong engine must not fall back to the pgvector/db member.
	if got, err := selectServiceContainer(cands, "mysql", ""); err == nil || got != "" {
		t.Fatalf("wrong engine must error instead of selecting %q, err=%v", got, err)
	}
	// An opaque/custom image named "<service>-db" can still be matched via the
	// generic db member-name hint.
	custom := []containerCandidate{
		{Name: "legacy-app", Image: "example/app:latest"},
		{Name: "legacy-db", Image: "example/internal-store:latest"},
	}
	if got, err := selectServiceContainer(custom, "postgres", ""); err != nil || got != "legacy-db" {
		t.Fatalf("custom image -db fallback failed: got %q err=%v", got, err)
	}
}

func TestExtractDBCredsFromEnv(t *testing.T) {
	t.Run("engine-specific keys take precedence over generic DB_* keys", func(t *testing.T) {
		env := map[string]string{
			"POSTGRES_USER":              "pg_u",
			"POSTGRES_PASSWORD":          "pg_p",
			"POSTGRES_DB":                "pg_d",
			"MYSQL_USER":                 "my_u",
			"MYSQL_PASSWORD":             "my_p",
			"MYSQL_DATABASE":             "my_d",
			"MARIADB_USER":               "ma_u",
			"MARIADB_PASSWORD":           "ma_p",
			"MARIADB_DATABASE":           "ma_d",
			"MONGO_INITDB_ROOT_USERNAME": "mo_u",
			"MONGO_INITDB_ROOT_PASSWORD": "mo_p",
			"MONGO_INITDB_DATABASE":      "mo_d",
			"REDIS_PASSWORD":             "re_p",
			"DB_USERNAME":                "gen_u",
			"DB_USER":                    "gen_u2",
			"DB_PASSWORD":                "gen_p",
			"DB_DATABASE":                "gen_d",
			"DB_NAME":                    "gen_d2",
		}
		if u, p, d := extractDBCredsFromEnv("postgres", env); u != "pg_u" || p != "pg_p" || d != "pg_d" {
			t.Fatalf("postgres mismatch: %q %q %q", u, p, d)
		}
		if u, p, d := extractDBCredsFromEnv("mysql", env); u != "my_u" || p != "my_p" || d != "my_d" {
			t.Fatalf("mysql mismatch: %q %q %q", u, p, d)
		}
		if u, p, d := extractDBCredsFromEnv("mariadb", env); u != "ma_u" || p != "ma_p" || d != "ma_d" {
			t.Fatalf("mariadb mismatch: %q %q %q", u, p, d)
		}
		if u, p, d := extractDBCredsFromEnv("mongodb", env); u != "mo_u" || p != "mo_p" || d != "mo_d" {
			t.Fatalf("mongodb mismatch: %q %q %q", u, p, d)
		}
		if _, p, _ := extractDBCredsFromEnv("redis", env); p != "re_p" {
			t.Fatalf("redis mismatch: %q", p)
		}
	})

	t.Run("generic Compose/Quadlet DB_* fallback keys", func(t *testing.T) {
		env := map[string]string{
			"DB_USERNAME": "codeva_app",
			"DB_PASSWORD": "secret",
			"DB_DATABASE": "codeva",
		}
		for _, eng := range []string{"postgres", "mysql", "mariadb", "mongodb"} {
			u, p, d := extractDBCredsFromEnv(eng, env)
			if u != "codeva_app" || p != "secret" || d != "codeva" {
				t.Fatalf("%s generic fallback mismatch: %q %q %q", eng, u, p, d)
			}
		}
		if _, p, _ := extractDBCredsFromEnv("redis", env); p != "secret" {
			t.Fatalf("redis generic fallback mismatch: %q", p)
		}

		altEnv := map[string]string{
			"DB_USER":     "alt_user",
			"DB_PASSWORD": "alt_pass",
			"DB_NAME":     "alt_db",
		}
		if u, p, d := extractDBCredsFromEnv("postgres", altEnv); u != "alt_user" || p != "alt_pass" || d != "alt_db" {
			t.Fatalf("alt fallback mismatch: %q %q %q", u, p, d)
		}
	})

	t.Run("mysql and mariadb root password promotes root user", func(t *testing.T) {
		if u, p, d := extractDBCredsFromEnv("mysql", map[string]string{
			"MYSQL_USER":          "ignored",
			"MYSQL_ROOT_PASSWORD": "root-secret",
			"DB_PASSWORD":         "gen-secret",
			"MYSQL_DATABASE":      "appdb",
		}); u != "root" || p != "root-secret" || d != "appdb" {
			t.Fatalf("mysql root promotion mismatch: %q %q %q", u, p, d)
		}
		if u, p, d := extractDBCredsFromEnv("mariadb", map[string]string{
			"MARIADB_USER":          "ignored",
			"MARIADB_ROOT_PASSWORD": "maria-root-secret",
			"DB_PASSWORD":           "gen-secret",
			"DB_NAME":               "mariadb",
		}); u != "root" || p != "maria-root-secret" || d != "mariadb" {
			t.Fatalf("mariadb root promotion mismatch: %q %q %q", u, p, d)
		}
	})
}

func TestBuildDatabaseDumpArgs(t *testing.T) {
	contains := func(slice []string, want string) bool {
		for _, v := range slice {
			if v == want {
				return true
			}
		}
		return false
	}

	t.Run("postgres", func(t *testing.T) {
		args, extraEnv, err := buildDatabaseDumpArgs("postgres", "pg-ctr", DatabaseDumpRequest{
			Username: "appuser",
			Password: "pg-secret-value",
			Database: "appdb",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, flag := range []string{"pg_dump", "--clean", "--if-exists", "--no-acl", "--no-owner", "PGPASSWORD"} {
			if !contains(args, flag) {
				t.Fatalf("postgres args missing %q: %v", flag, args)
			}
		}
		if contains(args, "pg-secret-value") {
			t.Fatalf("postgres password leaked into argv: %v", args)
		}
		if !contains(extraEnv, "PGPASSWORD=pg-secret-value") {
			t.Fatalf("expected PGPASSWORD in extraEnv: %v", extraEnv)
		}
	})

	t.Run("mysql", func(t *testing.T) {
		args, extraEnv, err := buildDatabaseDumpArgs("mysql", "my-ctr", DatabaseDumpRequest{
			Username: "myuser",
			Password: "my-secret-value",
			Database: "mydb",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, flag := range []string{"mysqldump", "--single-transaction", "--quick", "--add-drop-table", "MYSQL_PWD", "mydb"} {
			if !contains(args, flag) {
				t.Fatalf("mysql args missing %q: %v", flag, args)
			}
		}
		if contains(args, "my-secret-value") || !contains(extraEnv, "MYSQL_PWD=my-secret-value") {
			t.Fatalf("mysql password env handling broken: args=%v env=%v", args, extraEnv)
		}
	})

	t.Run("mariadb all-databases", func(t *testing.T) {
		args, extraEnv, err := buildDatabaseDumpArgs("mariadb", "ma-ctr", DatabaseDumpRequest{
			Username: "root",
			Password: "ma-secret-value",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, flag := range []string{"mariadb-dump", "--single-transaction", "--quick", "--add-drop-table", "--all-databases", "MYSQL_PWD"} {
			if !contains(args, flag) {
				t.Fatalf("mariadb args missing %q: %v", flag, args)
			}
		}
		if contains(args, "ma-secret-value") || !contains(extraEnv, "MYSQL_PWD=ma-secret-value") {
			t.Fatalf("mariadb password env handling broken: args=%v env=%v", args, extraEnv)
		}
	})

	t.Run("mongodb", func(t *testing.T) {
		args, extraEnv, err := buildDatabaseDumpArgs("mongodb", "mo-ctr", DatabaseDumpRequest{
			Username: "root",
			Password: "mo-secret-value",
			Database: "modb",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, flag := range []string{"mongodump", "--archive", "GOPOD_MONGO_PASS", "modb"} {
			if !contains(args, flag) {
				t.Fatalf("mongodb args missing %q: %v", flag, args)
			}
		}
		if contains(args, "mo-secret-value") || !contains(extraEnv, "GOPOD_MONGO_PASS=mo-secret-value") {
			t.Fatalf("mongodb password env handling broken: args=%v env=%v", args, extraEnv)
		}
	})

	t.Run("redis", func(t *testing.T) {
		args, extraEnv, err := buildDatabaseDumpArgs("redis", "re-ctr", DatabaseDumpRequest{
			Password: "re-secret-value",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, flag := range []string{"redis-cli", "--rdb", "-", "REDISCLI_AUTH"} {
			if !contains(args, flag) {
				t.Fatalf("redis args missing %q: %v", flag, args)
			}
		}
		if contains(args, "re-secret-value") || !contains(extraEnv, "REDISCLI_AUTH=re-secret-value") {
			t.Fatalf("redis password env handling broken: args=%v env=%v", args, extraEnv)
		}
	})
}
