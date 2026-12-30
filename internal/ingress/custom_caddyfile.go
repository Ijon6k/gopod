package ingress

import (
	"context"
	"fmt"
	"strings"
)

const customCaddyfileSettingKey = "custom_caddyfile"

// SetCustomCaddyfile stores custom Caddyfile directives appended after auto-reconciled blocks.
func (r *Reconciler) SetCustomCaddyfile(raw string) {
	r.mu.Lock()
	r.customCaddyfile = strings.TrimSpace(raw)
	r.mu.Unlock()
}

// GetCustomCaddyfile returns the stored custom Caddyfile snippet.
func (r *Reconciler) GetCustomCaddyfile() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.customCaddyfile
}

// ValidateCustomCaddyfile checks brace balance and rejects control characters.
func ValidateCustomCaddyfile(raw string) error {
	if strings.ContainsRune(raw, '\x00') {
		return fmt.Errorf("%w: custom Caddyfile contains null bytes", ErrValidation)
	}
	if len(raw) > 64*1024 {
		return fmt.Errorf("%w: custom Caddyfile exceeds 64 KB limit", ErrValidation)
	}
	depth := 0
	inQuote := false
	escaped := false
	inComment := false
	for _, ch := range raw {
		if ch == '\n' {
			inComment = false
			escaped = false
			continue
		}
		if inComment {
			continue
		}
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '#' {
			inComment = true
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return fmt.Errorf("%w: unexpected closing brace '}' in custom Caddyfile", ErrValidation)
			}
		}
	}
	if inQuote {
		return fmt.Errorf("%w: unclosed quote in custom Caddyfile", ErrValidation)
	}
	if depth != 0 {
		return fmt.Errorf("%w: unbalanced braces in custom Caddyfile (missing %d '}')", ErrValidation, depth)
	}
	return nil
}

// LoadCustomCaddyfile loads the persisted custom Caddyfile snippet from SQLite.
func (s *Service) LoadCustomCaddyfile(ctx context.Context) (string, error) {
	if s.settingsDB == nil {
		if s.reconciler != nil {
			return s.reconciler.GetCustomCaddyfile(), nil
		}
		return "", nil
	}
	var val string
	err := s.settingsDB.QueryRowContext(ctx, `SELECT value FROM system_settings WHERE key = ?`, customCaddyfileSettingKey).Scan(&val)
	if err != nil {
		return "", nil //nolint:nilerr // missing setting row falls back to empty snippet
	}
	val = strings.TrimSpace(val)
	if s.reconciler != nil {
		s.reconciler.SetCustomCaddyfile(val)
	}
	return val, nil
}

// GetCustomCaddyfile returns the active custom Caddyfile snippet.
func (s *Service) GetCustomCaddyfile(ctx context.Context) string {
	if s.reconciler != nil {
		if cur := s.reconciler.GetCustomCaddyfile(); cur != "" {
			return cur
		}
	}
	val, _ := s.LoadCustomCaddyfile(ctx)
	return val
}

// SaveCustomCaddyfile validates, persists, and reconciles the custom Caddyfile snippet.
func (s *Service) SaveCustomCaddyfile(ctx context.Context, raw string) error {
	cleaned := strings.TrimSpace(raw)
	if err := ValidateCustomCaddyfile(cleaned); err != nil {
		return err
	}
	if s.settingsDB != nil {
		if _, err := s.settingsDB.ExecContext(ctx, `
			INSERT INTO system_settings (key, value, updated_at)
			VALUES (?, ?, CURRENT_TIMESTAMP)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
		`, customCaddyfileSettingKey, cleaned); err != nil {
			return err
		}
	}
	if s.reconciler != nil {
		s.reconciler.SetCustomCaddyfile(cleaned)
	}
	return s.ReloadCaddy(ctx)
}
