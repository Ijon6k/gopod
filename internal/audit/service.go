package audit

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ijon6k/gopod/internal/requestmeta"
)

// Service coordinates audit logging business logic.
type Service struct {
	repo Repository
}

// NewService creates a new audit Service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Record records a compatibility audit event, enriched with request metadata.
func (s *Service) Record(ctx context.Context, action, actor, target, category, ip, status string) error {
	return s.RecordEvent(ctx, Event{
		Action:   action,
		Actor:    actor,
		Target:   target,
		Category: category,
		IP:       ip,
		Outcome:  status,
	})
}

// RecordEvent records a canonical structured audit event.
func (s *Service) RecordEvent(ctx context.Context, ev Event) error {
	meta := requestmeta.From(ctx)
	if strings.TrimSpace(ev.Action) == "" {
		return nil
	}
	if ev.Category == "" {
		ev.Category = "runtime"
	}
	if ev.Outcome == "" {
		ev.Outcome = "success"
	}
	if ev.Actor == "" {
		switch {
		case meta.Email != "":
			ev.Actor = meta.Email
		case meta.Name != "":
			ev.Actor = meta.Name
		case meta.TokenName != "":
			ev.Actor = "token:" + meta.TokenName
		default:
			ev.Actor = "system"
		}
	}
	actorType := meta.ActorType
	if actorType == "" {
		if ev.Actor == "system" {
			actorType = "system"
		} else if strings.HasPrefix(ev.Actor, "token:") {
			actorType = "token"
		} else {
			actorType = "user"
		}
	}
	source := meta.Source
	if source == "" {
		source = ev.Source
	}
	if source == "" {
		source = "system"
	}
	ip := meta.IP
	if ip == "" {
		ip = ev.IP
	}
	targetLabel := ev.TargetLabel
	if targetLabel == "" {
		targetLabel = ev.Target
	}
	targetType := ev.TargetType
	targetID := ev.TargetID
	if targetID == "" && targetLabel != "" {
		targetID = targetLabel
	}
	createdAt := time.Now().UTC()
	log := AuditLog{
		ID:            "aud-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16],
		Action:        ev.Action,
		Category:      ev.Category,
		Outcome:       ev.Outcome,
		Status:        ev.Outcome,
		Actor:         ev.Actor,
		ActorUserID:   meta.UserID,
		ActorEmail:    meta.Email,
		ActorName:     meta.Name,
		ActorRole:     meta.Role,
		ActorType:     actorType,
		AuthMethod:    meta.AuthMethod,
		Source:        source,
		TokenID:       meta.TokenID,
		TokenName:     meta.TokenName,
		TokenPrefix:   meta.TokenPrefix,
		TokenPreset:   meta.TokenPreset,
		ClientName:    meta.ClientName,
		ClientVersion: meta.ClientVersion,
		ClientLabel:   meta.ClientLabel,
		IP:            ip,
		UserAgent:     meta.UserAgent,
		RequestID:     meta.RequestID,
		ProjectID:     ev.ProjectID,
		ServiceID:     ev.ServiceID,
		TargetType:    targetType,
		TargetID:      targetID,
		TargetLabel:   targetLabel,
		Target:        targetLabel,
		Summary:       ev.Summary,
		Detail:        ev.Detail,
		Error:         ev.Error,
		CreatedAt:     createdAt,
	}
	if len(log.Detail) > 8000 {
		log.Detail = log.Detail[:8000]
	}
	if len(log.Summary) > 1000 {
		log.Summary = log.Summary[:1000]
	}
	return s.repo.Create(ctx, log)
}

// List returns audit logs filtered by category and limited to limit.
func (s *Service) List(ctx context.Context, category string, limit int) ([]AuditLog, error) {
	return s.repo.List(ctx, category, limit)
}

// ListFiltered returns audit logs matching filter plus the total match count.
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
	return nil, 0, fmt.Errorf("audit filtering not supported")
}

// ListCursor returns a keyset page plus an opaque next cursor.
func (s *Service) ListCursor(ctx context.Context, filter CursorFilter) ([]AuditLog, string, bool, error) {
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	if filter.Limit > 100 {
		filter.Limit = 100
	}
	if cr, ok := s.repo.(CursorRepository); ok {
		return cr.ListCursor(ctx, filter)
	}
	logs, err := s.repo.List(ctx, filter.Category, filter.Limit)
	if err != nil {
		return nil, "", false, err
	}
	return logs, "", false, nil
}

// GetByID returns a single audit event.
func (s *Service) GetByID(ctx context.Context, id string) (*AuditLog, error) {
	if cr, ok := s.repo.(CursorRepository); ok {
		return cr.GetByID(ctx, id)
	}
	return nil, nil
}
