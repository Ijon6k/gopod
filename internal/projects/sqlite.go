package projects

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/pkg/crypto"
)

// SQLiteRepository implements projects.Repository using SQLite.
type SQLiteRepository struct {
	db *sql.DB
}

// NewSQLiteRepository creates a new SQLite repository for projects.
func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

func (r *SQLiteRepository) List(ctx context.Context) ([]Project, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT id, name, description, created_at FROM projects WHERE id != 'system' ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	if list == nil {
		list = []Project{}
	}
	return list, rows.Err()
}

func (r *SQLiteRepository) Get(ctx context.Context, id string) (*Project, error) {
	var p Project
	err := r.db.QueryRowContext(ctx, "SELECT id, name, description, created_at FROM projects WHERE id = ?", id).
		Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *SQLiteRepository) Create(ctx context.Context, p Project) error {
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO projects (id, name, description) VALUES (?, ?, ?)",
		p.ID, p.Name, p.Description,
	)
	return err
}

func (r *SQLiteRepository) Update(ctx context.Context, p Project) error {
	_, err := r.db.ExecContext(ctx,
		"UPDATE projects SET name = ?, description = ? WHERE id = ?",
		p.Name, p.Description, p.ID,
	)
	return err
}

func (r *SQLiteRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM projects WHERE id = ?", id)
	return err
}

func (r *SQLiteRepository) GetEnv(ctx context.Context, id string) ([]services.EnvVar, string, error) {
	var varsEnc, rawEnc string
	err := r.db.QueryRowContext(ctx, "SELECT COALESCE(env_vars_encrypted, ''), COALESCE(env_raw_encrypted, '') FROM projects WHERE id = ?", id).
		Scan(&varsEnc, &rawEnc)
	if err == sql.ErrNoRows {
		return nil, "", sql.ErrNoRows
	}
	if err != nil {
		return nil, "", err
	}

	var vars []services.EnvVar
	if varsEnc != "" {
		dec, err := crypto.Decrypt(varsEnc)
		if err != nil {
			return nil, "", fmt.Errorf("decrypt project env vars: %w", err)
		}
		if dec != "" {
			if err := json.Unmarshal([]byte(dec), &vars); err != nil {
				return nil, "", fmt.Errorf("decode project env vars: %w", err)
			}
		}
	}
	if vars == nil {
		vars = []services.EnvVar{}
	}

	var raw string
	if rawEnc != "" {
		dec, err := crypto.Decrypt(rawEnc)
		if err != nil {
			return nil, "", fmt.Errorf("decrypt project raw env: %w", err)
		}
		raw = dec
	}
	return vars, raw, nil
}

func (r *SQLiteRepository) UpdateEnv(ctx context.Context, id string, vars []services.EnvVar, envRaw string) error {
	if vars == nil {
		vars = []services.EnvVar{}
	}
	varsJSON, err := json.Marshal(vars)
	if err != nil {
		return fmt.Errorf("encode project env vars: %w", err)
	}
	varsEnc, err := crypto.Encrypt(string(varsJSON))
	if err != nil {
		return fmt.Errorf("encrypt project env vars: %w", err)
	}
	rawEnc, err := crypto.Encrypt(envRaw)
	if err != nil {
		return fmt.Errorf("encrypt project raw env: %w", err)
	}
	_, err = r.db.ExecContext(ctx,
		"UPDATE projects SET env_vars_encrypted = ?, env_raw_encrypted = ? WHERE id = ?",
		varsEnc, rawEnc, id,
	)
	return err
}
