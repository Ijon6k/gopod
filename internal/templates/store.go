package templates

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	templatesdata "github.com/ijon6k/gopod/templates"
)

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
		s.backfillBuiltinIcons(ctx)
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check template seed marker: %w", err)
	}
	return s.insertBuiltins(ctx, true)
}

// RestoreBuiltins explicitly re-inserts any missing built-in templates from templates/catalog.json
// without modifying or deleting custom templates.
func (s *Store) RestoreBuiltins(ctx context.Context) (int64, error) {
	return s.insertBuiltinsCount(ctx, true)
}

func (s *Store) backfillBuiltinIcons(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx,
		"UPDATE templates SET icon_url = '' WHERE source = 'builtin' AND icon_url IN ('/template-icons/adguard-home.svg', '/template-icons/jellyfin.svg')",
	)
	var items []Template
	if err := json.Unmarshal(templatesdata.BuiltinCatalogJSON, &items); err != nil {
		return
	}
	for _, t := range items {
		if t.IconURL == "" {
			continue
		}
		_, _ = s.db.ExecContext(ctx,
			"UPDATE templates SET icon_url = ? WHERE id = ? AND source = 'builtin' AND icon_url = ''",
			t.IconURL, t.ID,
		)
	}
}

func (s *Store) insertBuiltins(ctx context.Context, setMarker bool) error {
	_, err := s.insertBuiltinsCount(ctx, setMarker)
	return err
}

func (s *Store) insertBuiltinsCount(ctx context.Context, setMarker bool) (int64, error) {
	var items []Template
	if err := json.Unmarshal(templatesdata.BuiltinCatalogJSON, &items); err != nil {
		return 0, fmt.Errorf("decode built-in catalog: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var inserted int64
	for i := range items {
		t := items[i]
		t.Source = "builtin"
		if t.Origin == "" {
			t.Origin = "GOPOD Catalog"
		}
		tagsJSON, _ := json.Marshal(t.Tags)
		envJSON, _ := json.Marshal(t.Env)
		res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO templates ("+templateColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			t.ID, t.Name, t.Description, t.Category, t.Icon, t.IconURL, string(tagsJSON), t.Version, t.Source, t.Origin, t.Compose, string(envJSON), t.Notes, now, now)
		if err != nil {
			return 0, fmt.Errorf("seed template %s: %w", t.ID, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted += n
		}
	}
	if setMarker {
		if _, err := tx.ExecContext(ctx, "INSERT INTO system_settings (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at", builtinSeedKey, "1", now); err != nil {
			return 0, fmt.Errorf("mark built-in catalog seeded: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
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

// DeleteBySource removes all templates matching the given source (e.g., "builtin").
// Built-in seed marker remains set so cleared built-ins do not re-appear on restart.
func (s *Store) DeleteBySource(ctx context.Context, source string) (int64, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	if source == "" {
		return 0, errors.New("source is required")
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM templates WHERE LOWER(source) = ?", source)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// OriginHasBuiltins reports whether any template with the given origin is built-in.
func (s *Store) OriginHasBuiltins(ctx context.Context, origin string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM templates WHERE origin = ? AND source = 'builtin'", strings.TrimSpace(origin)).Scan(&count)
	return count > 0, err
}

// DeleteByOrigin removes all templates belonging to the given origin collection.
func (s *Store) DeleteByOrigin(ctx context.Context, origin string) (int64, error) {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return 0, errors.New("origin is required")
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM templates WHERE origin = ?", origin)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListOrigins returns the distinct origin/collection names in stable alphabetical order.
func (s *Store) ListOrigins(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT origin FROM templates WHERE TRIM(origin) != '' ORDER BY LOWER(origin)")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var origin string
		if err := rows.Scan(&origin); err != nil {
			return nil, err
		}
		out = append(out, origin)
	}
	return out, rows.Err()
}
