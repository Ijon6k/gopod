package audit

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ijon6k/gopod/internal/requestmeta"
)

// EngineEventEmitter forwards structured audit mutations into the unified engine console stream.
type EngineEventEmitter func(ctx context.Context, level, scope, serviceID, projectID, actor, action, message string, data any)

// Service coordinates audit logging business logic.
type Service struct {
	repo    Repository
	emitter EngineEventEmitter
}

// NewService creates a new audit Service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// SetEngineEventEmitter wires a non-blocking emitter into the unified engine console stream.
func (s *Service) SetEngineEventEmitter(fn EngineEventEmitter) {
	s.emitter = fn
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
	err := s.repo.Create(ctx, log)
	if err == nil && s.emitter != nil {
		level := "info"
		switch strings.ToLower(log.Outcome) {
		case "failed", "failure", "error":
			level = "error"
		case "denied", "cancelled":
			level = "warn"
		}
		scope := "system"
		if log.ServiceID != "" {
			scope = "service"
		} else if log.ProjectID != "" {
			scope = "project"
		}
		msg := log.Summary
		if msg == "" {
			if log.TargetLabel != "" {
				msg = fmt.Sprintf("%s -> %s (%s)", log.Action, log.TargetLabel, log.Outcome)
			} else {
				msg = fmt.Sprintf("%s (%s)", log.Action, log.Outcome)
			}
		}
		data := map[string]any{
			"source":  log.Source,
			"outcome": log.Outcome,
		}
		if log.TokenName != "" {
			data["token"] = log.TokenName
		}
		if log.RequestID != "" {
			data["requestId"] = log.RequestID
		}
		if log.TargetLabel != "" {
			data["target"] = log.TargetLabel
		}
		if log.Error != "" {
			data["error"] = log.Error
		}
		s.emitter(ctx, level, scope, log.ServiceID, log.ProjectID, log.Actor, log.Action, msg, data)
	}
	return err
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
