package audit

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// SQLiteRepository implements audit.Repository using SQLite.
type SQLiteRepository struct {
	db *sql.DB
}

// NewSQLiteRepository creates a new SQLite repository for audit logs.
func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

// List returns audit logs optionally filtered by category.
func (r *SQLiteRepository) List(ctx context.Context, category string, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	var rows *sql.Rows
	var err error

	if category != "" && category != "all" {
		query := "SELECT id, action, actor, target, category, ip, status, created_at FROM audit_logs WHERE category = ? ORDER BY created_at DESC LIMIT ?"
		rows, err = r.db.QueryContext(ctx, query, category, limit)
	} else {
		query := "SELECT id, action, actor, target, category, ip, status, created_at FROM audit_logs ORDER BY created_at DESC LIMIT ?"
		rows, err = r.db.QueryContext(ctx, query, limit)
	}

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []AuditLog
	for rows.Next() {
		var log AuditLog
		var createdAtRaw interface{}
		if err := rows.Scan(&log.ID, &log.Action, &log.Actor, &log.Target, &log.Category, &log.IP, &log.Status, &createdAtRaw); err != nil {
			return nil, err
		}

		if t, ok := createdAtRaw.(time.Time); ok {
			log.CreatedAt = t
		} else if s, ok := createdAtRaw.(string); ok {
			if parsed, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
				log.CreatedAt = parsed
			} else if parsed, err := time.Parse(time.RFC3339, s); err == nil {
				log.CreatedAt = parsed
			}
		}

		log.TimeAgo = formatTimeAgo(log.CreatedAt)
		logs = append(logs, log)
	}

	if logs == nil {
		logs = []AuditLog{}
	}
	return logs, rows.Err()
}

// ListFiltered returns audit logs matching filter plus the total match count.
func (r *SQLiteRepository) ListFiltered(ctx context.Context, f ListFilter) ([]AuditLog, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	var conds []string
	var args []any
	if v := strings.TrimSpace(f.Category); v != "" && v != "all" {
		conds = append(conds, "category = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Action); v != "" && v != "all" {
		conds = append(conds, "action = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Actor); v != "" {
		conds = append(conds, "actor LIKE '%' || ? || '%'")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Status); v != "" && v != "all" {
		conds = append(conds, "status = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.From); v != "" {
		conds = append(conds, "datetime(created_at) >= datetime(?)")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.To); v != "" {
		conds = append(conds, "datetime(created_at) <= datetime(?)")
		args = append(args, v)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	total := 0
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := "SELECT id, action, actor, target, category, ip, status, created_at FROM audit_logs" + where + " ORDER BY created_at DESC LIMIT ? OFFSET ?"
	qargs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := r.db.QueryContext(ctx, query, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	logs := make([]AuditLog, 0)
	for rows.Next() {
		var log AuditLog
		var createdAtRaw interface{}
		if err := rows.Scan(&log.ID, &log.Action, &log.Actor, &log.Target, &log.Category, &log.IP, &log.Status, &createdAtRaw); err != nil {
			return nil, 0, err
		}
		if t, ok := createdAtRaw.(time.Time); ok {
			log.CreatedAt = t
		} else if s, ok := createdAtRaw.(string); ok {
			if parsed, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
				log.CreatedAt = parsed
			} else if parsed, err := time.Parse(time.RFC3339, s); err == nil {
				log.CreatedAt = parsed
			}
		}
		log.TimeAgo = formatTimeAgo(log.CreatedAt)
		logs = append(logs, log)
	}
	return logs, total, rows.Err()
}

// Create inserts a new audit log.
func (r *SQLiteRepository) Create(ctx context.Context, log AuditLog) error {
	now := time.Now().UTC()
	if log.CreatedAt.IsZero() {
		log.CreatedAt = now
	}
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO audit_logs (id, action, actor, target, category, ip, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		log.ID, log.Action, log.Actor, log.Target, log.Category, log.IP, log.Status, log.CreatedAt,
	)
	return err
}

func formatTimeAgo(t time.Time) string {
	if t.IsZero() {
		return "Recently"
	}
	diff := time.Since(t)
	switch {
	case diff < time.Minute:
		return "Just now"
	case diff < time.Hour:
		return fmt.Sprintf("%dm ago", int(diff.Minutes()))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(diff.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(diff.Hours()/24))
	}
}
