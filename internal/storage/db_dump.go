package storage

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DatabaseDumpRequest contains parameters to trigger a database dump.
type DatabaseDumpRequest struct {
	ProjectID     string `json:"projectId"`
	ServiceID     string `json:"serviceId"`
	ContainerName string `json:"containerName,omitempty"` // Optional override for multi-container compose stacks
	Engine        string `json:"engine"`                  // postgres, mysql, mariadb, mongodb, redis
	Database      string `json:"database"`                // Target DB name
	Username      string `json:"username"`                // DB user
	Password      string `json:"password"`                // DB password
	DestinationID string `json:"destinationId"`           // Optional remote mirror
}

// DetectDatabaseEngine identifies the engine from image string and environment keys.
func DetectDatabaseEngine(image string, env map[string]string) string {
	img := strings.ToLower(image)
	if strings.Contains(img, "postgres") || strings.Contains(img, "pgsql") || strings.Contains(img, "psql") || strings.Contains(img, "pgvector") {
		return "postgres"
	}
	if strings.Contains(img, "mariadb") {
		return "mariadb"
	}
	if strings.Contains(img, "mysql") {
		return "mysql"
	}
	if strings.Contains(img, "redis") || strings.Contains(img, "valkey") {
		return "redis"
	}
	if strings.Contains(img, "mongo") {
		return "mongodb"
	}

	for k := range env {
		kUpper := strings.ToUpper(k)
		if strings.HasPrefix(kUpper, "POSTGRES_") {
			return "postgres"
		}
		if strings.HasPrefix(kUpper, "MARIADB_") {
			return "mariadb"
		}
		if strings.HasPrefix(kUpper, "MYSQL_") {
			return "mysql"
		}
		if strings.HasPrefix(kUpper, "REDIS_") {
			return "redis"
		}
		if strings.HasPrefix(kUpper, "MONGO_") {
			return "mongodb"
		}
	}
	return "custom"
}

type containerCandidate struct {
	Name  string
	Image string
}

// normalizeDatabaseEngine folds common engine aliases to the canonical names
// used by DetectDatabaseEngine and the MCP input schema.
func normalizeDatabaseEngine(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgresql", "pgsql", "pg":
		return "postgres"
	case "mongo":
		return "mongodb"
	case "valkey":
		return "redis"
	default:
		return strings.ToLower(strings.TrimSpace(engine))
	}
}

// candidateMatchesEngine reports whether a container candidate runs the
// requested database engine. A recognizable image engine always wins; only
// opaque/custom images fall back to member-name hints (including the common
// "<service>-db" suffix). That prevents a wrong-engine request from silently
// running e.g. mysqldump inside a Postgres/pgvector container.
func candidateMatchesEngine(c containerCandidate, engine string) bool {
	eng := normalizeDatabaseEngine(engine)
	if eng == "" {
		return false
	}
	if actual := DetectDatabaseEngine(c.Image, nil); actual != "" && actual != "custom" {
		return normalizeDatabaseEngine(actual) == eng
	}
	name := strings.ToLower(strings.TrimSpace(c.Name))
	if name == "" {
		return false
	}
	tokens := strings.FieldsFunc(name, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == '/'
	})
	hasToken := func(wanted ...string) bool {
		for _, tok := range tokens {
			for _, w := range wanted {
				if tok == w {
					return true
				}
			}
		}
		return false
	}
	engineTokens := map[string][]string{
		"postgres": {"postgres", "postgresql", "pgsql", "pg"},
		"mysql":    {"mysql"},
		"mariadb":  {"mariadb"},
		"redis":    {"redis", "valkey"},
		"mongodb":  {"mongo", "mongodb"},
	}
	if hasToken(engineTokens[eng]...) {
		return true
	}
	for other, toks := range engineTokens {
		if other != eng && hasToken(toks...) {
			return false
		}
	}
	return hasToken("db", "database")
}

// selectServiceContainer picks the container matching an explicit override or
// the requested database engine. It never returns an unrelated container when
// an engine was requested: a wrong pick would run pg_dump inside e.g. the web
// app container and fail with a confusing "executable not found" error.
func selectServiceContainer(candidates []containerCandidate, engine, overrideName string) (string, error) {
	if overrideName != "" {
		for _, c := range candidates {
			if c.Name == overrideName {
				return c.Name, nil
			}
		}
		names := make([]string, 0, len(candidates))
		for _, c := range candidates {
			names = append(names, c.Name)
		}
		if len(names) > 0 {
			return "", fmt.Errorf("container %q not found for service (available: %s)", overrideName, strings.Join(names, ", "))
		}
		return "", fmt.Errorf("no running container found matching %q", overrideName)
	}
	if engine != "" {
		for _, c := range candidates {
			if candidateMatchesEngine(c, engine) {
				return c.Name, nil
			}
		}
		if len(candidates) > 0 {
			names := make([]string, 0, len(candidates))
			for _, c := range candidates {
				names = append(names, c.Name)
			}
			return "", fmt.Errorf("no running %s container found for service (candidates: %s); pass containerName to choose explicitly", engine, strings.Join(names, ", "))
		}
		return "", nil
	}
	if len(candidates) > 0 {
		return candidates[0].Name, nil
	}
	return "", nil
}

func pickMatchingContainer(candidates []containerCandidate, engine, overrideName string) string {
	picked, _ := selectServiceContainer(candidates, engine, overrideName)
	return picked
}

func matchesServiceContainerName(name, serviceID string) bool {
	return name == serviceID ||
		strings.HasPrefix(name, serviceID+"-") ||
		strings.HasPrefix(name, serviceID+"_") ||
		strings.HasSuffix(name, "-"+serviceID)
}

// FindServiceContainer looks up the running container name for the service
// (matching engine image/name or explicit container override for Compose/Quadlet stacks).
func FindServiceContainer(ctx context.Context, serviceID string, opts ...string) (string, error) {
	if serviceID == "" {
		return "", errors.New("serviceID is required")
	}
	var engine, overrideName string
	if len(opts) > 0 {
		engine = strings.ToLower(strings.TrimSpace(opts[0]))
	}
	if len(opts) > 1 {
		overrideName = strings.TrimSpace(opts[1])
	}

	var cands []containerCandidate
	seen := make(map[string]bool)
	addLine := func(line string, requireServiceMatch bool) {
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		parts := strings.SplitN(line, "\t", 2)
		name := strings.TrimSpace(parts[0])
		if name == "" || seen[name] {
			return
		}
		if requireServiceMatch && !matchesServiceContainerName(name, serviceID) {
			return
		}
		cand := containerCandidate{Name: name}
		if len(parts) > 1 {
			cand.Image = strings.TrimSpace(parts[1])
		}
		seen[name] = true
		cands = append(cands, cand)
	}

	// 1. Try exact label match: io.gopod.service=<serviceID>
	cmd := exec.CommandContext(ctx, "podman", "ps", "--filter", "label=io.gopod.service="+serviceID, "--format", "{{.Names}}\t{{.Image}}")
	setupCmdEnv(cmd)
	if out, err := cmd.Output(); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			addLine(l, false)
		}
	}

	// 2. Fallback: exact match or compose/service delimited prefix/suffix
	cmd = exec.CommandContext(ctx, "podman", "ps", "--format", "{{.Names}}\t{{.Image}}")
	setupCmdEnv(cmd)
	if out, err := cmd.Output(); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			addLine(l, true)
		}
	}

	if picked, err := selectServiceContainer(cands, engine, overrideName); err != nil {
		return "", err
	} else if picked != "" {
		return picked, nil
	}

	return "", fmt.Errorf("no running container found for service '%s'", serviceID)
}

// CreateDatabaseDump runs an engine-native dump command streaming into a .sql.gz or .rdb.gz archive.
func (s *Service) CreateDatabaseDump(ctx context.Context, req DatabaseDumpRequest) (*VolumeSnapshot, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	if req.ServiceID == "" {
		return nil, errors.New("serviceId is required")
	}
	if req.ProjectID == "" {
		return nil, errors.New("projectId is required")
	}

	engine := strings.ToLower(strings.TrimSpace(req.Engine))
	if engine == "" || engine == "custom" {
		engine = "postgres" // fallback default
	}
	switch engine {
	case "postgres", "mysql", "mariadb", "mongodb", "redis":
	default:
		return nil, fmt.Errorf("unsupported database engine '%s'", engine)
	}

	containerName, err := FindServiceContainer(ctx, req.ServiceID, engine, req.ContainerName)
	if err != nil {
		return nil, err
	}

	ext := "sql.gz"
	if engine == "redis" {
		ext = "rdb.gz"
	}

	b := make([]byte, 4)
	_, _ = rand.Read(b)
	snapID := fmt.Sprintf("dump-%s", hex.EncodeToString(b))
	filename := fmt.Sprintf("db-%s-%s-%d.%s", engine, req.ServiceID, time.Now().Unix(), ext)
	backupDir := s.backupDir()
	_ = os.MkdirAll(backupDir, 0700)
	filePath := filepath.Join(backupDir, filename)

	if (req.Username == "" || req.Password == "" || req.Database == "") && s.envResolver != nil {
		if envMap, envErr := s.envResolver(ctx, req.ServiceID); envErr == nil && len(envMap) > 0 {
			eu, ep, edb := extractDBCredsFromEnv(engine, envMap)
			if req.Username == "" {
				req.Username = eu
			}
			if req.Password == "" {
				req.Password = ep
			}
			if req.Database == "" {
				req.Database = edb
			}
		}
	}

	if strings.HasPrefix(strings.TrimSpace(req.Username), "-") {
		return nil, errors.New("database username must not start with '-'")
	}
	if strings.HasPrefix(strings.TrimSpace(req.Database), "-") {
		return nil, errors.New("database name must not start with '-'")
	}

	outFile, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return nil, fmt.Errorf("create backup file: %w", err)
	}
	defer outFile.Close()

	var dumpErr error
	var stderrBuf bytes.Buffer
	runDump := func(args []string, extraEnv ...string) error {
		gw := gzip.NewWriter(outFile)
		cmd := exec.CommandContext(ctx, "podman", args...)
		setupCmdEnv(cmd)
		if len(extraEnv) > 0 {
			cmd.Env = append(cmd.Env, extraEnv...)
		}
		cmd.Stdout = gw
		cmd.Stderr = &stderrBuf
		runErr := cmd.Run()
		_ = gw.Close()
		if runErr != nil && stderrBuf.Len() > 0 {
			msg := strings.TrimSpace(stderrBuf.String())
			if len(msg) > 512 {
				msg = msg[:512]
			}
			return fmt.Errorf("%w: %s", runErr, msg)
		}
		return runErr
	}

	args, extraEnv, buildErr := buildDatabaseDumpArgs(engine, containerName, req)
	if buildErr != nil {
		dumpErr = buildErr
	} else {
		dumpErr = runDump(args, extraEnv...)
	}

	snap := VolumeSnapshot{
		ID:          snapID,
		ProjectID:   req.ProjectID,
		ServiceID:   req.ServiceID,
		VolumeName:  "db:" + engine,
		Filename:    filename,
		Compression: "gzip",
		CreatedAt:   time.Now(),
	}

	fi, statErr := os.Stat(filePath)
	if dumpErr == nil && statErr == nil && fi.Size() > 0 {
		snap.SizeBytes = fi.Size()
		snap.Size = formatSnapshotSize(fi.Size())
		snap.Status = "completed"

		// Remote mirror push if destination specified
		if req.DestinationID != "" {
			snap.DestinationID = req.DestinationID
			state := s.mirrorSnapshotToDestination(ctx, &snap, filePath)
			snap.RemoteStatus = state.Status
			snap.RemoteProvider = state.Provider
			snap.RemoteDestinationID = state.DestinationID
			snap.RemoteKey = state.RemoteKey
			snap.Checksum = state.Checksum
			snap.RemoteError = state.ErrText
		}
	} else {
		snap.Size = formatSnapshotSize(0)
		snap.Status = "failed"
		_ = os.Remove(filePath)
		if dumpErr != nil {
			return nil, fmt.Errorf("database dump failed: %w", dumpErr)
		}
		return nil, errors.New("dump produced 0 bytes")
	}

	if err := s.repo.CreateSnapshot(ctx, snap); err != nil {
		return nil, err
	}
	if snap.RemoteStatus != "" {
		_ = s.repo.UpdateSnapshotRemote(ctx, snap.ID, SnapshotRemoteState{
			Status:        snap.RemoteStatus,
			Provider:      snap.RemoteProvider,
			DestinationID: snap.RemoteDestinationID,
			RemoteKey:     snap.RemoteKey,
			Checksum:      snap.Checksum,
			ErrText:       snap.RemoteError,
		})
	}

	return &snap, nil
}

// DatabaseRestoreRequest holds optional overrides when restoring a DB dump snapshot.
type DatabaseRestoreRequest struct {
	ServiceID     string `json:"serviceId"`
	ContainerName string `json:"containerName,omitempty"`
	Database      string `json:"database"`
	Username      string `json:"username"`
	Password      string `json:"password"`
}

func firstNonEmptyEnv(env map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(env[k]); v != "" {
			return v
		}
	}
	return ""
}

// RestoreDatabaseDump streams a saved .sql.gz or .rdb.gz dump back into the
// target service's database container.
func (s *Service) RestoreDatabaseDump(ctx context.Context, snap *VolumeSnapshot, archivePath string, req DatabaseRestoreRequest) error {
	if snap == nil {
		return ErrSnapshotNotFound
	}
	engine := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(snap.VolumeName, "db:")))
	switch engine {
	case "postgres", "mysql", "mariadb", "mongodb", "redis":
	default:
		return fmt.Errorf("unsupported database snapshot target %q", snap.VolumeName)
	}

	serviceID := strings.TrimSpace(req.ServiceID)
	if serviceID == "" {
		serviceID = snap.ServiceID
	}
	if serviceID == "" {
		return errors.New("serviceId is required to restore a database dump")
	}

	containerName, err := FindServiceContainer(ctx, serviceID, engine, req.ContainerName)
	if err != nil {
		return err
	}

	var env map[string]string
	if s.envResolver != nil {
		env, _ = s.envResolver(ctx, serviceID)
	}

	user := strings.TrimSpace(req.Username)
	dbName := strings.TrimSpace(req.Database)
	pass := req.Password

	switch engine {
	case "postgres":
		if user == "" {
			user = firstNonEmptyEnv(env, "POSTGRES_USER", "DB_USERNAME", "DB_USER")
			if user == "" {
				user = "postgres"
			}
		}
		if dbName == "" {
			dbName = firstNonEmptyEnv(env, "POSTGRES_DB", "DB_DATABASE", "DB_NAME")
			if dbName == "" {
				dbName = user
			}
		}
		if pass == "" {
			pass = firstNonEmptyEnv(env, "POSTGRES_PASSWORD", "DB_PASSWORD")
		}
	case "mysql", "mariadb":
		if user == "" {
			user = firstNonEmptyEnv(env, "MYSQL_USER", "MARIADB_USER", "DB_USERNAME", "DB_USER")
			if user == "" {
				user = "root"
			}
		}
		if dbName == "" {
			dbName = firstNonEmptyEnv(env, "MYSQL_DATABASE", "MARIADB_DATABASE", "DB_DATABASE", "DB_NAME")
		}
		if pass == "" {
			if user == "root" {
				pass = firstNonEmptyEnv(env, "MYSQL_ROOT_PASSWORD", "MARIADB_ROOT_PASSWORD", "MYSQL_PASSWORD", "MARIADB_PASSWORD", "DB_PASSWORD")
			} else {
				pass = firstNonEmptyEnv(env, "MYSQL_PASSWORD", "MARIADB_PASSWORD", "MYSQL_ROOT_PASSWORD", "MARIADB_ROOT_PASSWORD", "DB_PASSWORD")
			}
		}
	case "mongodb":
		if user == "" {
			user = firstNonEmptyEnv(env, "MONGO_INITDB_ROOT_USERNAME", "DB_USERNAME", "DB_USER")
		}
		if dbName == "" {
			dbName = firstNonEmptyEnv(env, "MONGO_INITDB_DATABASE", "DB_DATABASE", "DB_NAME")
		}
		if pass == "" {
			pass = firstNonEmptyEnv(env, "MONGO_INITDB_ROOT_PASSWORD", "DB_PASSWORD")
		}
	}

	if strings.HasPrefix(user, "-") {
		return errors.New("database username must not start with '-'")
	}
	if strings.HasPrefix(dbName, "-") {
		return errors.New("database name must not start with '-'")
	}

	inFile, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open backup archive: %w", err)
	}
	defer inFile.Close()

	runExecStream := func(stdin io.Reader, args []string, extraEnv ...string) error {
		var stderrBuf bytes.Buffer
		cmd := exec.CommandContext(ctx, "podman", args...)
		setupCmdEnv(cmd)
		if len(extraEnv) > 0 {
			cmd.Env = append(cmd.Env, extraEnv...)
		}
		cmd.Stdin = stdin
		cmd.Stderr = &stderrBuf
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(stderrBuf.String())
			if len(msg) > 512 {
				msg = msg[:512]
			}
			if msg != "" {
				return fmt.Errorf("%w: %s", err, msg)
			}
			return err
		}
		return nil
	}

	switch engine {
	case "postgres":
		gr, err := gzip.NewReader(inFile)
		if err != nil {
			return fmt.Errorf("invalid gzip database archive: %w", err)
		}
		defer gr.Close()

		args := []string{"exec", "-i"}
		var extraEnv []string
		if pass != "" {
			args = append(args, "-e", "PGPASSWORD")
			extraEnv = append(extraEnv, "PGPASSWORD="+pass)
		}
		args = append(args, containerName, "psql", "-v", "ON_ERROR_STOP=1", "-U", user, "-h", "localhost", "-d", dbName)
		return runExecStream(gr, args, extraEnv...)

	case "mysql", "mariadb":
		gr, err := gzip.NewReader(inFile)
		if err != nil {
			return fmt.Errorf("invalid gzip database archive: %w", err)
		}
		defer gr.Close()

		bin := "mysql"
		if engine == "mariadb" {
			bin = "mariadb"
		}
		args := []string{"exec", "-i"}
		var extraEnv []string
		if pass != "" {
			args = append(args, "-e", "MYSQL_PWD")
			extraEnv = append(extraEnv, "MYSQL_PWD="+pass)
		}
		args = append(args, containerName, bin, "-u", user)
		if dbName != "" {
			args = append(args, "--", dbName)
		}
		return runExecStream(gr, args, extraEnv...)

	case "mongodb":
		gr, err := gzip.NewReader(inFile)
		if err != nil {
			return fmt.Errorf("invalid gzip archive: %w", err)
		}
		defer gr.Close()

		args := []string{"exec", "-i"}
		var extraEnv []string
		mongoArgs := []string{"mongorestore", "--archive", "--drop"}
		if user != "" {
			mongoArgs = append(mongoArgs, "-u", user)
		}
		if dbName != "" {
			mongoArgs = append(mongoArgs, "-d", dbName)
		}
		if pass != "" {
			args = append(args, "-e", "GOPOD_MONGO_PASS")
			extraEnv = append(extraEnv, "GOPOD_MONGO_PASS="+pass)
			args = append(args, containerName, "sh", "-c", `exec "$@" -p "$GOPOD_MONGO_PASS"`, "sh")
			args = append(args, mongoArgs...)
		} else {
			args = append(args, containerName)
			args = append(args, mongoArgs...)
		}
		return runExecStream(gr, args, extraEnv...)

	case "redis":
		gr, err := gzip.NewReader(inFile)
		if err != nil {
			return fmt.Errorf("invalid gzip redis archive: %w", err)
		}
		defer gr.Close()

		volName, err := findContainerDataVolume(ctx, containerName)
		if err != nil {
			return err
		}

		stopCmd := exec.CommandContext(ctx, "podman", "stop", "-t", "10", "--", containerName)
		setupCmdEnv(stopCmd)
		if out, err := stopCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("stop redis container for restore: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		defer func() {
			startCmd := exec.CommandContext(context.Background(), "podman", "start", "--", containerName)
			setupCmdEnv(startCmd)
			_ = startCmd.Run()
		}()

		args := []string{"run", "--rm", "-i", "-v", fmt.Sprintf("%s:/data:Z", volName), "docker.io/library/alpine:latest", "sh", "-c", "cat > /data/dump.rdb"}
		return runExecStream(gr, args)
	}
	return nil
}

func buildDatabaseDumpArgs(engine, containerName string, req DatabaseDumpRequest) (args []string, extraEnv []string, err error) {
	switch engine {
	case "postgres":
		user := req.Username
		if user == "" {
			user = "postgres"
		}
		dbName := req.Database
		if dbName == "" {
			dbName = user
		}
		args = []string{"exec", "-i"}
		if req.Password != "" {
			args = append(args, "-e", "PGPASSWORD")
			extraEnv = append(extraEnv, "PGPASSWORD="+req.Password)
		}
		args = append(args, containerName, "pg_dump", "-U", user, "-h", "localhost", "--clean", "--if-exists", "--no-acl", "--no-owner", "--", dbName)
		return args, extraEnv, nil

	case "mysql", "mariadb":
		user := req.Username
		if user == "" {
			user = "root"
		}
		dbName := req.Database
		bin := "mysqldump"
		if engine == "mariadb" {
			bin = "mariadb-dump"
		}
		args = []string{"exec", "-i"}
		if req.Password != "" {
			args = append(args, "-e", "MYSQL_PWD")
			extraEnv = append(extraEnv, "MYSQL_PWD="+req.Password)
		}
		args = append(args, containerName, bin, "-u", user, "--single-transaction", "--quick", "--add-drop-table")
		if dbName != "" {
			args = append(args, "--", dbName)
		} else {
			args = append(args, "--all-databases")
		}
		return args, extraEnv, nil

	case "mongodb":
		args = []string{"exec", "-i"}
		mongoArgs := []string{"mongodump"}
		if req.Username != "" {
			mongoArgs = append(mongoArgs, "-u", req.Username)
		}
		if req.Database != "" {
			mongoArgs = append(mongoArgs, "-d", req.Database)
		}
		mongoArgs = append(mongoArgs, "--archive")
		if req.Password != "" {
			args = append(args, "-e", "GOPOD_MONGO_PASS")
			extraEnv = append(extraEnv, "GOPOD_MONGO_PASS="+req.Password)
			args = append(args, containerName, "sh", "-c", `exec "$@" -p "$GOPOD_MONGO_PASS"`, "sh")
			args = append(args, mongoArgs...)
		} else {
			args = append(args, containerName)
			args = append(args, mongoArgs...)
		}
		return args, extraEnv, nil

	case "redis":
		args = []string{"exec", "-i"}
		if req.Password != "" {
			args = append(args, "-e", "REDISCLI_AUTH")
			extraEnv = append(extraEnv, "REDISCLI_AUTH="+req.Password)
		}
		args = append(args, containerName, "redis-cli", "--rdb", "-")
		return args, extraEnv, nil

	default:
		return nil, nil, fmt.Errorf("unsupported database engine '%s'", engine)
	}
}

func findContainerDataVolume(ctx context.Context, containerName string) (string, error) {
	cmd := exec.CommandContext(ctx, "podman", "inspect", "--format", "json", "--", containerName)
	setupCmdEnv(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("inspect redis container mounts: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	var inspected []struct {
		Mounts []struct {
			Type        string `json:"Type"`
			Name        string `json:"Name"`
			Destination string `json:"Destination"`
		} `json:"Mounts"`
	}
	if err := json.Unmarshal(out, &inspected); err != nil || len(inspected) == 0 {
		return "", fmt.Errorf("parse redis mounts failed: %w", err)
	}
	for _, m := range inspected[0].Mounts {
		if m.Destination == "/data" && m.Type == "volume" && m.Name != "" {
			if err := validateVolumeName(m.Name); err == nil {
				return m.Name, nil
			}
		}
	}
	for _, m := range inspected[0].Mounts {
		if m.Type == "volume" && m.Name != "" {
			if err := validateVolumeName(m.Name); err == nil {
				return m.Name, nil
			}
		}
	}
	return "", errors.New("no named volume mount found on redis container for RDB restore")
}
