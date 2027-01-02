package templates

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

//go:embed catalog/builtin.json
var catalogFS embed.FS

const builtinSeedKey = "templates_seeded_v2"

const templateColumns = "id,name,description,category,icon,icon_url,tags_json,version,source,origin,compose_yaml,env_json,notes,created_at,updated_at"

// Store persists built-in and custom templates in SQLite.
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

var ErrNotFound = errors.New("template not found")

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTemplate(row rowScanner) (*Template, error) {
	var t Template
	var tagsJSON, envJSON, created, updated string
	err := row.Scan(&t.ID, &t.Name, &t.Description, &t.Category, &t.Icon, &t.IconURL, &tagsJSON, &t.Version, &t.Source, &t.Origin, &t.Compose, &envJSON, &t.Notes, &created, &updated)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(tagsJSON), &t.Tags)
	_ = json.Unmarshal([]byte(envJSON), &t.Env)
	if t.Tags == nil {
		t.Tags = []string{}
	}
	if t.Env == nil {
		t.Env = []EnvVar{}
	}
	t.CreatedAt, _ = time.Parse(time.RFC3339, created)
	t.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return &t, nil
}

// SeedBuiltins inserts the curated catalog once. Deleted built-ins stay deleted.
func (s *Store) SeedBuiltins(ctx context.Context) error {
	var marker string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM system_settings WHERE key = ?", builtinSeedKey).Scan(&marker)
	if err == nil && marker != "" {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check template seed marker: %w", err)
	}
	data, err := catalogFS.ReadFile("catalog/builtin.json")
	if err != nil {
		return fmt.Errorf("read built-in catalog: %w", err)
	}
	var items []Template
	if err := json.Unmarshal(data, &items); err != nil {
		return fmt.Errorf("decode built-in catalog: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i := range items {
		t := items[i]
		t.Source = "builtin"
		if t.Origin == "" {
			t.Origin = "GOPOD Catalog"
		}
		tagsJSON, _ := json.Marshal(t.Tags)
		envJSON, _ := json.Marshal(t.Env)
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO templates ("+templateColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			t.ID, t.Name, t.Description, t.Category, t.Icon, t.IconURL, string(tagsJSON), t.Version, t.Source, t.Origin, t.Compose, string(envJSON), t.Notes, now, now); err != nil {
			return fmt.Errorf("seed template %s: %w", t.ID, err)
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO system_settings (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at", builtinSeedKey, "1", now); err != nil {
		return fmt.Errorf("mark built-in catalog seeded: %w", err)
	}
	return tx.Commit()
}

// List returns templates matching the optional filters. Duplicate apps from
// different origins are intentionally preserved.
func (s *Store) List(ctx context.Context, category, source, query string) ([]Template, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	category = strings.TrimSpace(category)
	query = strings.ToLower(strings.TrimSpace(query))
	rows, err := s.db.QueryContext(ctx, "SELECT "+templateColumns+" FROM templates ORDER BY CASE source WHEN 'builtin' THEN 0 ELSE 1 END, LOWER(name), id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		if source != "" && source != "all" && !strings.EqualFold(t.Source, source) {
			continue
		}
		if category != "" && !strings.EqualFold(category, "All") && !strings.EqualFold(t.Category, category) {
			continue
		}
		if query != "" {
			hay := strings.ToLower(strings.Join([]string{t.Name, t.Description, t.Origin, strings.Join(t.Tags, " ")}, " "))
			if !strings.Contains(hay, query) {
				continue
			}
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// Get returns a template by ID.
func (s *Store) Get(ctx context.Context, id string) (*Template, error) {
	t, err := scanTemplate(s.db.QueryRowContext(ctx, "SELECT "+templateColumns+" FROM templates WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

// ValidateIconURL allows empty strings, https:// URLs, or root-relative paths.
func ValidateIconURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if strings.ContainsAny(s, "\x00\r\n") {
		return errors.New("icon URL contains control characters")
	}
	if strings.HasPrefix(s, "https://") {
		return nil
	}
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return nil
	}
	return errors.New("icon URL must be https or a local path")
}

func normalizeTemplateInput(t *Template) error {
	t.Name = strings.TrimSpace(t.Name)
	t.Description = strings.TrimSpace(t.Description)
	t.Compose = strings.TrimSpace(t.Compose)
	t.Icon = strings.TrimSpace(t.Icon)
	t.IconURL = strings.TrimSpace(t.IconURL)
	t.Origin = strings.TrimSpace(t.Origin)
	if err := ValidateIconURL(t.IconURL); err != nil {
		return err
	}
	if t.Name == "" || t.Compose == "" {
		return fmt.Errorf("name and compose are required")
	}
	if len(t.Compose) > 512*1024 {
		return fmt.Errorf("compose template is too large")
	}
	if t.Category == "" {
		t.Category = "Other"
	}
	validCategory := false
	for _, c := range Categories {
		if strings.EqualFold(c, t.Category) {
			t.Category = c
			validCategory = true
			break
		}
	}
	if !validCategory {
		return fmt.Errorf("invalid category")
	}
	if t.Version == "" {
		t.Version = "1.0.0"
	}
	if len(t.Tags) > 32 {
		t.Tags = t.Tags[:32]
	}
	if t.Tags == nil {
		t.Tags = []string{}
	}
	if t.Env == nil {
		t.Env = []EnvVar{}
	}
	seenKeys := map[string]bool{}
	for i := range t.Env {
		t.Env[i].Key = strings.TrimSpace(t.Env[i].Key)
		if t.Env[i].Key == "" {
			return fmt.Errorf("environment variable key is required")
		}
		if seenKeys[t.Env[i].Key] {
			return fmt.Errorf("duplicate environment variable key %q", t.Env[i].Key)
		}
		seenKeys[t.Env[i].Key] = true
	}
	return nil
}

// Save creates a new custom template or updates an existing one.
func (s *Store) Save(ctx context.Context, t Template) (*Template, error) {
	if err := normalizeTemplateInput(&t); err != nil {
		return nil, err
	}
	if t.Origin == "" {
		t.Origin = "Custom"
	}
	if t.Icon == "" {
		t.Icon = "cube"
	}
	tagsJSON, _ := json.Marshal(t.Tags)
	envJSON, _ := json.Marshal(t.Env)
	now := time.Now().UTC().Format(time.RFC3339)
	if t.ID == "" {
		buf := make([]byte, 8)
		_, _ = rand.Read(buf)
		t.ID = "cust-" + hex.EncodeToString(buf)
		t.Source = "custom"
		_, err := s.db.ExecContext(ctx, "INSERT INTO templates ("+templateColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			t.ID, t.Name, t.Description, t.Category, t.Icon, t.IconURL, string(tagsJSON), t.Version, t.Source, t.Origin, t.Compose, string(envJSON), t.Notes, now, now)
		if err != nil {
			return nil, err
		}
		t.CreatedAt, _ = time.Parse(time.RFC3339, now)
		t.UpdatedAt = t.CreatedAt
		return &t, nil
	}
	existing, err := s.Get(ctx, t.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Source = existing.Source
	t.CreatedAt = existing.CreatedAt
	if strings.TrimSpace(t.Origin) == "" {
		t.Origin = existing.Origin
	}
	res, err := s.db.ExecContext(ctx, "UPDATE templates SET name=?,description=?,category=?,icon=?,icon_url=?,tags_json=?,version=?,origin=?,compose_yaml=?,env_json=?,notes=?,updated_at=? WHERE id=?",
		t.Name, t.Description, t.Category, t.Icon, t.IconURL, string(tagsJSON), t.Version, t.Origin, t.Compose, string(envJSON), t.Notes, now, t.ID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	t.UpdatedAt, _ = time.Parse(time.RFC3339, now)
	return &t, nil
}

// SaveBatch validates and inserts multiple custom templates in a single SQLite transaction.
func (s *Store) SaveBatch(ctx context.Context, items []Template) ([]Template, error) {
	if len(items) == 0 {
		return []Template{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339)
	nowTime, _ := time.Parse(time.RFC3339, now)
	saved := make([]Template, 0, len(items))
	for _, t := range items {
		if err := normalizeTemplateInput(&t); err != nil {
			return nil, err
		}
		if t.Origin == "" {
			t.Origin = "Custom"
		}
		if t.Icon == "" {
			t.Icon = "cube"
		}
		buf := make([]byte, 8)
		_, _ = rand.Read(buf)
		t.ID = "cust-" + hex.EncodeToString(buf)
		t.Source = "custom"
		tagsJSON, _ := json.Marshal(t.Tags)
		envJSON, _ := json.Marshal(t.Env)
		if _, err := tx.ExecContext(ctx, "INSERT INTO templates ("+templateColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			t.ID, t.Name, t.Description, t.Category, t.Icon, t.IconURL, string(tagsJSON), t.Version, t.Source, t.Origin, t.Compose, string(envJSON), t.Notes, now, now); err != nil {
			return nil, err
		}
		t.CreatedAt = nowTime
		t.UpdatedAt = nowTime
		saved = append(saved, t)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return saved, nil
}

// Delete removes any template, including seeded built-ins.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM templates WHERE id=?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
