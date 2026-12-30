package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

func (r *SQLiteRepository) CreateAPIToken(ctx context.Context, tok APIToken) error {
	var expiresAt any
	if tok.ExpiresAt != nil {
		expiresAt = tok.ExpiresAt.UTC()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO api_tokens (id, user_id, name, token_hash, prefix, preset, permissions_json, project_scope, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tok.ID,
		tok.UserID,
		tok.Name,
		tok.TokenHash,
		tok.Prefix,
		tok.Preset,
		tok.Permissions.MarshalJSONString(),
		NormalizeProjectScope(tok.ProjectScope),
		expiresAt,
		tok.CreatedAt.UTC(),
	)
	return err
}

func scanAPIToken(scanner interface{ Scan(dest ...any) error }, tok *APIToken, user *User) error {
	var rawTokPerms, projectScope, lastIP, lastClient, lastTool sql.NullString
	var expiresAt, lastUsedAt, revokedAt sql.NullTime
	var userName, userEmail sql.NullString

	if user != nil {
		var rawUserPerms sql.NullString
		err := scanner.Scan(
			&tok.ID, &tok.UserID, &tok.Name, &tok.TokenHash, &tok.Prefix, &tok.Preset,
			&rawTokPerms, &projectScope, &expiresAt, &lastUsedAt,
			&lastIP, &lastClient, &lastTool, &tok.CallCount, &revokedAt, &tok.CreatedAt,
			&user.ID, &user.Email, &user.Name, &user.Role, &rawUserPerms, &user.CreatedAt,
		)
		if err != nil {
			return err
		}
		tok.UserName = user.Name
		tok.UserEmail = user.Email
		hydrateUserPermissions(user, rawUserPerms)
	} else {
		err := scanner.Scan(
			&tok.ID, &tok.UserID, &tok.Name, &tok.TokenHash, &tok.Prefix, &tok.Preset,
			&rawTokPerms, &projectScope, &expiresAt, &lastUsedAt,
			&lastIP, &lastClient, &lastTool, &tok.CallCount, &revokedAt, &tok.CreatedAt,
			&userName, &userEmail,
		)
		if err != nil {
			return err
		}
		tok.UserName = userName.String
		tok.UserEmail = userEmail.String
	}

	tok.Permissions = ParsePermissions(rawTokPerms.String)
	if tok.Preset == "" {
		tok.Preset = InferTokenPreset(tok.Permissions)
	}
	tok.ProjectScope = NormalizeProjectScope(projectScope.String)
	tok.LastIP = lastIP.String
	tok.LastClient = lastClient.String
	tok.LastTool = lastTool.String
	if expiresAt.Valid {
		t := expiresAt.Time.UTC()
		tok.ExpiresAt = &t
		tok.IsExpired = t.Before(time.Now())
	}
	if lastUsedAt.Valid {
		t := lastUsedAt.Time.UTC()
		tok.LastUsedAt = &t
	}
	if revokedAt.Valid {
		t := revokedAt.Time.UTC()
		tok.RevokedAt = &t
		tok.IsRevoked = true
	}
	return nil
}

func (r *SQLiteRepository) GetAPITokenByHash(ctx context.Context, hash string) (*APIToken, *User, error) {
	var tok APIToken
	var user User
	row := r.db.QueryRowContext(ctx, `
		SELECT t.id, t.user_id, t.name, t.token_hash, t.prefix, t.preset,
		       t.permissions_json, COALESCE(t.project_scope, ''), t.expires_at, t.last_used_at,
		       COALESCE(t.last_ip, ''), COALESCE(t.last_client, ''), COALESCE(t.last_tool, ''),
		       t.call_count, t.revoked_at, t.created_at,
		       u.id, u.email, u.name, u.role, COALESCE(u.permissions_json, '{}'), u.created_at
		FROM api_tokens t
		JOIN users u ON t.user_id = u.id
		WHERE t.token_hash = ?`, hash)
	if err := scanAPIToken(row, &tok, &user); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	return &tok, &user, nil
}

func (r *SQLiteRepository) GetAPITokenByID(ctx context.Context, id string) (*APIToken, error) {
	var tok APIToken
	row := r.db.QueryRowContext(ctx, `
		SELECT t.id, t.user_id, t.name, t.token_hash, t.prefix, t.preset,
		       t.permissions_json, COALESCE(t.project_scope, ''), t.expires_at, t.last_used_at,
		       COALESCE(t.last_ip, ''), COALESCE(t.last_client, ''), COALESCE(t.last_tool, ''),
		       t.call_count, t.revoked_at, t.created_at,
		       u.name, u.email
		FROM api_tokens t
		JOIN users u ON t.user_id = u.id
		WHERE t.id = ?`, id)
	if err := scanAPIToken(row, &tok, nil); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &tok, nil
}

func (r *SQLiteRepository) ListAPITokens(ctx context.Context, userID string) ([]APIToken, error) {
	query := `
		SELECT t.id, t.user_id, t.name, t.token_hash, t.prefix, t.preset,
		       t.permissions_json, COALESCE(t.project_scope, ''), t.expires_at, t.last_used_at,
		       COALESCE(t.last_ip, ''), COALESCE(t.last_client, ''), COALESCE(t.last_tool, ''),
		       t.call_count, t.revoked_at, t.created_at,
		       u.name, u.email
		FROM api_tokens t
		JOIN users u ON t.user_id = u.id`
	var args []any
	if strings.TrimSpace(userID) != "" {
		query += " WHERE t.user_id = ?"
		args = append(args, userID)
	}
	query += " ORDER BY (t.revoked_at IS NOT NULL) ASC, t.created_at DESC"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]APIToken, 0)
	for rows.Next() {
		var tok APIToken
		if err := scanAPIToken(rows, &tok, nil); err != nil {
			return nil, err
		}
		out = append(out, tok)
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) UpdateAPIToken(ctx context.Context, tok APIToken) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE api_tokens
		SET name = ?, preset = ?, permissions_json = ?, project_scope = ?
		WHERE id = ?`,
		tok.Name,
		tok.Preset,
		tok.Permissions.MarshalJSONString(),
		NormalizeProjectScope(tok.ProjectScope),
		tok.ID,
	)
	return err
}

func (r *SQLiteRepository) RevokeAPIToken(ctx context.Context, id, ownerUserID string, at time.Time) (bool, error) {
	var res sql.Result
	var err error
	if strings.TrimSpace(ownerUserID) != "" {
		res, err = r.db.ExecContext(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`, at.UTC(), id, ownerUserID)
	} else {
		res, err = r.db.ExecContext(ctx, `UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, at.UTC(), id)
	}
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *SQLiteRepository) DeleteAPIToken(ctx context.Context, id, ownerUserID string) (bool, error) {
	var res sql.Result
	var err error
	if strings.TrimSpace(ownerUserID) != "" {
		res, err = r.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, ownerUserID)
	} else {
		res, err = r.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ?`, id)
	}
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (r *SQLiteRepository) RecordAPITokenUsage(ctx context.Context, id, ip, client, tool string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE api_tokens
		SET last_used_at = ?,
		    last_ip = CASE WHEN ? <> '' THEN ? ELSE last_ip END,
		    last_client = CASE WHEN ? <> '' THEN ? ELSE last_client END,
		    last_tool = CASE WHEN ? <> '' THEN ? ELSE last_tool END,
		    call_count = call_count + 1
		WHERE id = ?`,
		at.UTC(),
		ip, ip,
		client, client,
		tool, tool,
		id,
	)
	return err
}

func (r *SQLiteRepository) UpdateAPITokenTool(ctx context.Context, id, tool string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE api_tokens
		SET last_used_at = ?,
		    last_tool = ?
		WHERE id = ?`,
		at.UTC(),
		tool,
		id,
	)
	return err
}
