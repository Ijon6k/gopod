package schedules

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Store persists service schedules in SQLite.
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

const scheduleCols = "id, service_id, project_id, container_name, name, cron, argv_json, timeout_sec, enabled, last_run_at, last_exit_code, last_status, last_output, created_at, updated_at"

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSchedule(row rowScanner) (Schedule, error) {
	var s Schedule
	var argvJSON string
	var enabled int
	var lastRun sql.NullString
	var lastExit sql.NullInt64
	if err := row.Scan(
		&s.ID, &s.ServiceID, &s.ProjectID, &s.ContainerName, &s.Name,
		&s.Cron, &argvJSON, &s.TimeoutSec, &enabled,
		&lastRun, &lastExit, &s.LastStatus, &s.LastOutput,
		&s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return s, err
	}
	s.Enabled = enabled != 0
	if lastRun.Valid && lastRun.String != "" {
		v := lastRun.String
		s.LastRunAt = &v
	}
	if lastExit.Valid {
		v := int(lastExit.Int64)
		s.LastExitCode = &v
	}
	_ = json.Unmarshal([]byte(argvJSON), &s.Argv)
	if s.Argv == nil {
		s.Argv = []string{}
	}
	return s, nil
}

func newScheduleID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "sched_" + hex.EncodeToString(b[:])
}

func truncateTail(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	return s[len(s)-maxBytes:]
}

func (s *Store) ListAll(ctx context.Context) ([]Schedule, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+scheduleCols+" FROM service_schedules ORDER BY created_at ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		item, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ListByService(ctx context.Context, serviceID string) ([]Schedule, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+scheduleCols+" FROM service_schedules WHERE service_id = ? ORDER BY created_at ASC", serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		item, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) Get(ctx context.Context, id string) (*Schedule, error) {
	item, err := scanSchedule(s.db.QueryRowContext(ctx, "SELECT "+scheduleCols+" FROM service_schedules WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) Create(ctx context.Context, item Schedule) (*Schedule, error) {
	if item.ID == "" {
		item.ID = newScheduleID()
	}
	now := time.Now().UTC().Format(time.RFC3339)
	item.CreatedAt = now
	item.UpdatedAt = now
	if item.LastStatus == "" {
		item.LastStatus = "never"
	}
	argvJSON, err := json.Marshal(item.Argv)
	if err != nil {
		return nil, fmt.Errorf("encode argv: %w", err)
	}
	enabled := 0
	if item.Enabled {
		enabled = 1
	}
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO service_schedules ("+scheduleCols+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		item.ID, item.ServiceID, item.ProjectID, item.ContainerName, item.Name,
		item.Cron, string(argvJSON), item.TimeoutSec, enabled,
		nil, nil, item.LastStatus, "", item.CreatedAt, item.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) Update(ctx context.Context, item Schedule) (*Schedule, error) {
	item.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	argvJSON, err := json.Marshal(item.Argv)
	if err != nil {
		return nil, fmt.Errorf("encode argv: %w", err)
	}
	enabled := 0
	if item.Enabled {
		enabled = 1
	}
	res, err := s.db.ExecContext(ctx,
		"UPDATE service_schedules SET container_name=?, name=?, cron=?, argv_json=?, timeout_sec=?, enabled=?, updated_at=? WHERE id=? AND service_id=?",
		item.ContainerName, item.Name, item.Cron, string(argvJSON), item.TimeoutSec, enabled, item.UpdatedAt, item.ID, item.ServiceID,
	)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.Get(ctx, item.ID)
}

func (s *Store) Delete(ctx context.Context, serviceID, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM service_schedules WHERE id = ? AND service_id = ?", id, serviceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RecordRun(ctx context.Context, id, ranAt, status string, exitCode int, output string) error {
	truncated := truncateTail(output, MaxOutputBytes)
	_, err := s.db.ExecContext(ctx,
		"UPDATE service_schedules SET last_run_at=?, last_exit_code=?, last_status=?, last_output=?, updated_at=? WHERE id=?",
		ranAt, exitCode, status, truncated, ranAt, id,
	)
	return err
}
