package audit

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service coordinates audit logging business logic.
type Service struct {
	repo Repository
}

// NewService creates a new audit Service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Record records a new audit event.
func (s *Service) Record(ctx context.Context, action, actor, target, category, ip, status string) error {
	if actor == "" {
		actor = "system"
	}
	if category == "" {
		category = "runtime"
	}
	if status == "" {
		status = "success"
	}

	log := AuditLog{
		ID:        fmt.Sprintf("aud-%s", uuid.New().String()[:8]),
		Action:    action,
		Actor:     actor,
		Target:    target,
		Category:  category,
		IP:        ip,
		Status:    status,
		CreatedAt: time.Now().UTC(),
	}

	return s.repo.Create(ctx, log)
}

// List returns audit logs filtered by category and limited to limit.
func (s *Service) List(ctx context.Context, category string, limit int) ([]AuditLog, error) {
	return s.repo.List(ctx, category, limit)
}

// ListFiltered returns audit logs matching filter plus the total match count.
// Repositories without native filtering fall back to a bounded List scan.
func (s *Service) ListFiltered(ctx context.Context, filter ListFilter) ([]AuditLog, int, error) {
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	if filter.Limit > 200 {
		filter.Limit = 200
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	if fr, ok := s.repo.(FilteredRepository); ok {
		return fr.ListFiltered(ctx, filter)
	}
	// Fallback for custom repositories/mocks: scan a bounded superset.
	scanLimit := filter.Limit + filter.Offset
	if scanLimit > 500 {
		scanLimit = 500
	}
	logs, err := s.repo.List(ctx, filter.Category, scanLimit)
	if err != nil {
		return nil, 0, err
	}
	action := strings.ToLower(strings.TrimSpace(filter.Action))
	actor := strings.ToLower(strings.TrimSpace(filter.Actor))
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	filtered := make([]AuditLog, 0, len(logs))
	for _, l := range logs {
		if action != "" && strings.ToLower(l.Action) != action {
			continue
		}
		if actor != "" && !strings.Contains(strings.ToLower(l.Actor), actor) {
			continue
		}
		if status != "" && strings.ToLower(l.Status) != status {
			continue
		}
		filtered = append(filtered, l)
	}
	total := len(filtered)
	if filter.Offset >= len(filtered) {
		return []AuditLog{}, total, nil
	}
	end := filter.Offset + filter.Limit
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[filter.Offset:end], total, nil
}
