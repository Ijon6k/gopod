package audit

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

// SQLiteRepository implements audit.Repository using SQLite.
type SQLiteRepository struct {
	db *sql.DB
}

// NewSQLiteRepository creates a new SQLite repository for audit events.
func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

const auditSelectColumns = "id, action, actor, category, ip, outcome, created_at, actor_user_id, actor_email, actor_name, actor_role, actor_type, auth_method, source, token_id, token_name, token_prefix, token_preset, client_name, client_version, client_label, user_agent, request_id, project_id, service_id, target_type, target_id, target_label, summary, detail_json, error, legacy"

func scanAuditLog(scanner interface{ Scan(dest ...any) error }) (AuditLog, error) {
	var l AuditLog
	var createdAtRaw interface{}
	var legacy int
	err := scanner.Scan(
		&l.ID, &l.Action, &l.Actor, &l.Category, &l.IP, &l.Outcome, &createdAtRaw,
		&l.ActorUserID, &l.ActorEmail, &l.ActorName, &l.ActorRole, &l.ActorType,
		&l.AuthMethod, &l.Source, &l.TokenID, &l.TokenName, &l.TokenPrefix, &l.TokenPreset,
		&l.ClientName, &l.ClientVersion, &l.ClientLabel, &l.UserAgent, &l.RequestID,
		&l.ProjectID, &l.ServiceID, &l.TargetType, &l.TargetID, &l.TargetLabel,
		&l.Summary, &l.Detail, &l.Error, &legacy,
	)
	if err != nil {
		return l, err
	}
	l.CreatedAt = parseAuditTime(createdAtRaw)
	l.TimeAgo = formatTimeAgo(l.CreatedAt)
	l.Legacy = legacy != 0
	if l.Outcome == "" {
		l.Outcome = l.Status
	}
	l.Status = l.Outcome
	if l.TargetLabel == "" {
		l.TargetLabel = l.Target
	}
	if l.Target == "" {
		l.Target = l.TargetLabel
	}
	return l, nil
}

func parseAuditTime(raw interface{}) time.Time {
	if t, ok := raw.(time.Time); ok {
		return t
	}
	if s, ok := raw.(string); ok {
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, s); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}

// List returns audit logs optionally filtered by category.
func (r *SQLiteRepository) List(ctx context.Context, category string, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := "SELECT " + auditSelectColumns + " FROM audit_events"
	var args []any
	if category != "" && category != "all" {
		query += " WHERE category = ?"
		args = append(args, category)
	}
	query += " ORDER BY datetime(created_at) DESC, id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectAuditRows(rows)
}

func collectAuditRows(rows *sql.Rows) ([]AuditLog, error) {
	logs := make([]AuditLog, 0)
	for rows.Next() {
		log, err := scanAuditLog(rows)
		if err != nil {
			return nil, err
		}
		logs = append(logs, log)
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
	where, args := buildAuditConditions(CursorFilter{
		Category: f.Category,
		Action:   f.Action,
		Actor:    f.Actor,
		Status:   f.Status,
		From:     f.From,
		To:       f.To,
	})
	total := 0
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_events"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := "SELECT " + auditSelectColumns + " FROM audit_events" + where + " ORDER BY datetime(created_at) DESC, id DESC LIMIT ? OFFSET ?" //nolint:gosec // static column list, parameterized filters
	qargs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := r.db.QueryContext(ctx, query, qargs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	logs, err := collectAuditRows(rows)
	return logs, total, err
}

func buildAuditConditions(f CursorFilter) (string, []any) {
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
	if v := strings.TrimSpace(f.Actor); v != "" && v != "all" {
		conds = append(conds, "(actor LIKE '%' || ? || '%' OR actor_email LIKE '%' || ? || '%' OR actor_name LIKE '%' || ? || '%' OR token_name LIKE '%' || ? || '%')")
		args = append(args, v, v, v, v)
	}
	if v := strings.TrimSpace(f.Source); v != "" && v != "all" {
		conds = append(conds, "source = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.Status); v != "" && v != "all" {
		conds = append(conds, "outcome = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.ProjectID); v != "" && v != "all" {
		conds = append(conds, "project_id = ?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(f.ServiceID); v != "" && v != "all" {
		conds = append(conds, "service_id = ?")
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
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(action LIKE ? OR actor LIKE ? OR actor_email LIKE ? OR actor_name LIKE ? OR target_label LIKE ? OR target_id LIKE ? OR summary LIKE ? OR service_id LIKE ? OR project_id LIKE ?)")
		args = append(args, like, like, like, like, like, like, like, like, like)
	}
	if f.Scoped {
		var scopeParts []string
		if len(f.OpenProjects) > 0 {
			ph := placeholders(len(f.OpenProjects))
			scopeParts = append(scopeParts, "project_id IN ("+ph+")")
			for _, v := range f.OpenProjects {
				args = append(args, v)
			}
		}
		if len(f.ScopedProjects) > 0 {
			ph := placeholders(len(f.ScopedProjects))
			scopeParts = append(scopeParts, "(project_id IN ("+ph+") AND service_id = '')")
			for _, v := range f.ScopedProjects {
				args = append(args, v)
			}
			if len(f.AllowedServices) > 0 {
				sph := placeholders(len(f.AllowedServices))
				scopeParts = append(scopeParts, "(project_id IN ("+ph+") AND service_id IN ("+sph+"))")
				for _, v := range f.ScopedProjects {
					args = append(args, v)
				}
				for _, v := range f.AllowedServices {
					args = append(args, v)
				}
			}
		}
		if f.OwnUserID != "" {
			scopeParts = append(scopeParts, "actor_user_id = ?")
			args = append(args, f.OwnUserID)
		}
		if len(scopeParts) == 0 {
			conds = append(conds, "1 = 0")
		} else {
			conds = append(conds, "("+strings.Join(scopeParts, " OR ")+")")
		}
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListCursor returns a keyset-paginated page and opaque next cursor.
func (r *SQLiteRepository) ListCursor(ctx context.Context, f CursorFilter) ([]AuditLog, string, bool, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 50
	}
	where, args := buildAuditConditions(f)
	conds := where
	if strings.TrimSpace(f.Cursor) != "" {
		ts, id, ok := decodeAuditCursor(f.Cursor)
		if !ok {
			// Invalid cursors end the stream instead of silently restarting it
			// from the first page, which would make infinite scroll loop.
			return []AuditLog{}, "", false, nil
		}
		cond := "(datetime(created_at) < datetime(?) OR (datetime(created_at) = datetime(?) AND id < ?))"
		if conds == "" {
			conds = " WHERE " + cond
		} else {
			conds += " AND " + cond
		}
		args = append(args, ts, ts, id)
	}
	query := "SELECT " + auditSelectColumns + " FROM audit_events" + conds + " ORDER BY datetime(created_at) DESC, id DESC LIMIT ?" //nolint:gosec // static column list, parameterized filters
	qargs := append(append([]any{}, args...), f.Limit+1)
	rows, err := r.db.QueryContext(ctx, query, qargs...)
	if err != nil {
		return nil, "", false, err
	}
	defer rows.Close()
	logs, err := collectAuditRows(rows)
	if err != nil {
		return nil, "", false, err
	}
	hasMore := len(logs) > f.Limit
	if hasMore {
		logs = logs[:f.Limit]
	}
	nextCursor := ""
	if hasMore && len(logs) > 0 {
		last := logs[len(logs)-1]
		nextCursor = encodeAuditCursor(last.CreatedAt, last.ID)
	}
	return logs, nextCursor, hasMore, nil
}

// GetByID returns one audit event.
func (r *SQLiteRepository) GetByID(ctx context.Context, id string) (*AuditLog, error) {
	row := r.db.QueryRowContext(ctx, "SELECT "+auditSelectColumns+" FROM audit_events WHERE id = ?", id)
	log, err := scanAuditLog(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &log, nil
}

// Create inserts a canonical audit event.
func (r *SQLiteRepository) Create(ctx context.Context, log AuditLog) error {
	now := time.Now().UTC()
	if log.CreatedAt.IsZero() {
		log.CreatedAt = now
	} else {
		log.CreatedAt = log.CreatedAt.UTC()
	}
	if log.Outcome == "" {
		log.Outcome = log.Status
	}
	if log.Status == "" {
		log.Status = log.Outcome
	}
	if log.Category == "" {
		log.Category = "runtime"
	}
	if log.TargetLabel == "" {
		log.TargetLabel = log.Target
	}
	if log.Target == "" {
		log.Target = log.TargetLabel
	}
	legacy := 0
	if log.Legacy {
		legacy = 1
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO audit_events (
		id, created_at, action, category, outcome, actor, actor_user_id, actor_email, actor_name,
		actor_role, actor_type, auth_method, source, token_id, token_name, token_prefix, token_preset,
		client_name, client_version, client_label, ip, user_agent, request_id, project_id, service_id,
		target_type, target_id, target_label, summary, detail_json, error, legacy
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.ID, log.CreatedAt.UTC().Format(time.RFC3339Nano), log.Action, log.Category, log.Outcome, log.Actor, log.ActorUserID,
		log.ActorEmail, log.ActorName, log.ActorRole, log.ActorType, log.AuthMethod, log.Source,
		log.TokenID, log.TokenName, log.TokenPrefix, log.TokenPreset, log.ClientName,
		log.ClientVersion, log.ClientLabel, log.IP, log.UserAgent, log.RequestID,
		log.ProjectID, log.ServiceID, log.TargetType, log.TargetID, log.TargetLabel,
		log.Summary, log.Detail, log.Error, legacy,
	)
	return err
}

func encodeAuditCursor(t time.Time, id string) string {
	raw := t.UTC().Format(time.RFC3339Nano) + "|" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeAuditCursor(cursor string) (string, string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", false
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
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

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
