package projects

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/services"
)

// ServiceChecker checks the number of services running inside a project.
type ServiceChecker func(ctx context.Context, projectID string) (int, error)

// ServiceProvider returns all services for a specific project.
type ServiceProvider func(ctx context.Context, projectID string) ([]services.Service, error)

// DomainProvider returns all domains for a specific project.
type DomainProvider func(ctx context.Context, projectID string) ([]ProjectDomain, error)

// Service encapsulates project management business logic.
type Service struct {
	repo            Repository
	serviceChecker  ServiceChecker
	serviceProvider ServiceProvider
	domainProvider  DomainProvider
}

// NewService creates a new projects domain service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// SetServiceChecker configures the active services checker.
func (s *Service) SetServiceChecker(checker ServiceChecker) {
	s.serviceChecker = checker
}

// SetProviders configures service and domain providers for rich project aggregation.
func (s *Service) SetProviders(sp ServiceProvider, dp DomainProvider) {
	s.serviceProvider = sp
	s.domainProvider = dp
}

func recomputeProjectStats(p *Project) {
	var totalCPU float64
	var totalMem int64
	hasDeploying := false
	hasFailed := false
	allStopped := len(p.Services) > 0

	for _, svc := range p.Services {
		totalCPU += svc.CPULimit
		totalMem += int64(svc.MemoryLimit)

		switch svc.Status {
		case "deploying", "building", "starting":
			hasDeploying = true
			allStopped = false
		case "failed", "unhealthy", "degraded":
			hasFailed = true
			allStopped = false
		case "running", "healthy":
			allStopped = false
		}
	}

	p.ServiceCount = len(p.Services)
	p.DomainCount = len(p.Domains)
	p.CPU = totalCPU
	p.Memory = totalMem

	if len(p.Services) == 0 {
		p.Status = "healthy"
	} else if hasDeploying {
		p.Status = "deploying"
	} else if hasFailed {
		p.Status = "degraded"
	} else if allStopped {
		p.Status = "stopped"
	} else {
		p.Status = "healthy"
	}
}

// FilterProjectForAllowedServices narrows embedded services & domains to those
// permitted for a restricted caller and recomputes aggregated metrics/status.
func FilterProjectForAllowedServices(p *Project, canAccess func(serviceID string) bool) {
	if p == nil || canAccess == nil {
		return
	}
	allowedIDs := make(map[string]bool, len(p.Services))
	filteredSvcs := make([]services.Service, 0, len(p.Services))
	for _, svc := range p.Services {
		if canAccess(svc.ID) {
			allowedIDs[svc.ID] = true
			filteredSvcs = append(filteredSvcs, svc)
		}
	}
	p.Services = filteredSvcs

	filteredDoms := make([]ProjectDomain, 0, len(p.Domains))
	for _, d := range p.Domains {
		if d.ServiceID == "" || allowedIDs[d.ServiceID] {
			filteredDoms = append(filteredDoms, d)
		}
	}
	p.Domains = filteredDoms
	recomputeProjectStats(p)
}

// enrichProject populates child services, domains, metrics, and health status on the project.
func (s *Service) enrichProject(ctx context.Context, p *Project) {
	if p.Services == nil {
		p.Services = []services.Service{}
	}
	if p.Domains == nil {
		p.Domains = []ProjectDomain{}
	}
	p.MemoryTotal = 16384 // 16GB baseline

	if s.serviceProvider != nil {
		svcs, err := s.serviceProvider(ctx, p.ID)
		if err == nil && svcs != nil {
			p.Services = svcs
		}
	}
	if s.domainProvider != nil {
		doms, err := s.domainProvider(ctx, p.ID)
		if err == nil && doms != nil {
			p.Domains = doms
		}
	}
	recomputeProjectStats(p)

	// Serialization boundary: project responses embed full service objects, so
	// the same redaction the services API applies must run here too (secret env
	// values masked, webhook token removed). Metrics above only need
	// status/limits, which are untouched.
	p.Services = services.RedactServices(p.Services)
}

// ListProjects retrieves all projects with rich pre-computed telemetry and child items.
func (s *Service) ListProjects(ctx context.Context) ([]Project, error) {
	if s.repo == nil {
		return []Project{}, nil
	}
	list, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		s.enrichProject(ctx, &list[i])
	}
	return list, nil
}

// GetProject retrieves a single project by ID with rich child items.
func (s *Service) GetProject(ctx context.Context, id string) (*Project, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	p, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if p != nil {
		s.enrichProject(ctx, p)
	}
	return p, nil
}

// CreateProject validates input, generates slug/ID, and persists a new project.
func (s *Service) CreateProject(ctx context.Context, input CreateProjectInput) (*Project, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, errors.New("project name is required")
	}

	id := strings.ToLower(strings.TrimSpace(input.ID))
	if id != "" {
		if id == "system" {
			return nil, errors.New("project ID 'system' is reserved")
		}
		if err := services.ValidateIdentifier("project id", id); err != nil {
			return nil, err
		}
	} else {
		id = strings.ReplaceAll(strings.ToLower(name), " ", "-")
		cleanID := ""
		for _, r := range id {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				cleanID += string(r)
			}
		}
		id = strings.Trim(cleanID, "-")
	}
	if id == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		id = fmt.Sprintf("proj-%s", hex.EncodeToString(b))
	}

	// Check if already exists
	existing, err := s.repo.Get(ctx, id)
	if err == nil && existing != nil {
		return nil, fmt.Errorf("project with ID '%s' already exists", id)
	}

	project := Project{
		ID:          id,
		Name:        name,
		Description: input.Description,
		Status:      "healthy",
		Services:    []services.Service{},
		Domains:     []ProjectDomain{},
		CreatedAt:   time.Now(),
	}

	if err := s.repo.Create(ctx, project); err != nil {
		return nil, err
	}

	s.enrichProject(ctx, &project)
	return &project, nil
}

// UpdateProject updates a project's name and description.
func (s *Service) UpdateProject(ctx context.Context, id, name, description string) (*Project, error) {
	if s.repo == nil {
		return nil, errors.New("repository not initialized")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("project id is required")
	}
	if id == "system" {
		return nil, errors.New("cannot update system project")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("project name is required")
	}
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("project not found")
	}
	existing.Name = name
	existing.Description = description
	if err := s.repo.Update(ctx, *existing); err != nil {
		return nil, err
	}
	s.enrichProject(ctx, existing)
	return existing, nil
}

// DeleteProject deletes a project by ID, preventing deletion if services exist.
func (s *Service) DeleteProject(ctx context.Context, id string) error {
	if id == "system" {
		return errors.New("cannot delete system project")
	}
	if s.repo == nil {
		return errors.New("repository not initialized")
	}
	if s.serviceChecker != nil {
		count, err := s.serviceChecker(ctx, id)
		if err == nil && count > 0 {
			return fmt.Errorf("cannot delete project: project contains %d active service(s), please delete them first", count)
		}
	}
	return s.repo.Delete(ctx, id)
}

// GetProjectEnv returns the decrypted shared environment variables and raw .env
// text for a project. Callers returning data to HTTP/MCP clients must redact
// secret values via services.RedactEnvVars.
func (s *Service) GetProjectEnv(ctx context.Context, id string) ([]services.EnvVar, string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, "", errors.New("project id is required")
	}
	if s.repo == nil {
		return []services.EnvVar{}, "", nil
	}
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if existing == nil {
		return nil, "", errors.New("project not found")
	}
	return s.repo.GetEnv(ctx, id)
}

// UpdateProjectEnv validates, preserves masked secrets, encrypts, and stores
// project-level shared environment variables.
func (s *Service) UpdateProjectEnv(ctx context.Context, id string, vars []services.EnvVar, envRaw string) ([]services.EnvVar, string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, "", errors.New("project id is required")
	}
	if id == "system" {
		return nil, "", errors.New("cannot update system project environment")
	}
	if s.repo == nil {
		return nil, "", errors.New("repository not initialized")
	}
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if existing == nil {
		return nil, "", errors.New("project not found")
	}

	prevVars, _, _ := s.repo.GetEnv(ctx, id)
	stored := make(map[string]services.EnvVar, len(prevVars))
	for _, v := range prevVars {
		stored[v.Key] = v
	}

	cleaned := make([]services.EnvVar, 0, len(vars))
	seen := make(map[string]int, len(vars))
	for _, v := range vars {
		key := strings.TrimSpace(v.Key)
		if key == "" {
			continue
		}
		v.Key = key
		if v.Value == services.EnvSecretMask || (v.Secret && v.Value == "") {
			if prev, ok := stored[key]; ok {
				v.Value = prev.Value
				if prev.Secret {
					v.Secret = true
				}
			}
		} else if prev, ok := stored[key]; ok && prev.Secret {
			v.Secret = true
		}
		if idx, ok := seen[key]; ok {
			cleaned[idx] = v
		} else {
			seen[key] = len(cleaned)
			cleaned = append(cleaned, v)
		}
	}

	if err := s.repo.UpdateEnv(ctx, id, cleaned, envRaw); err != nil {
		return nil, "", err
	}
	return cleaned, envRaw, nil
}

// RedactProjectEnvMasks masks secret values in both structured env vars and raw .env text.
func RedactProjectEnvMasks(vars []services.EnvVar, raw string) ProjectEnv {
	redactedVars := services.RedactEnvVars(vars)
	if redactedVars == nil {
		redactedVars = []services.EnvVar{}
	}
	if raw == "" {
		return ProjectEnv{EnvVars: redactedVars, EnvRaw: ""}
	}
	secretKeys := make(map[string]bool)
	for _, v := range vars {
		if v.Secret {
			secretKeys[v.Key] = true
		}
	}
	if len(secretKeys) == 0 {
		return ProjectEnv{EnvVars: redactedVars, EnvRaw: raw}
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line[:eq]), "export "))
		if secretKeys[k] {
			lines[i] = line[:eq+1] + services.EnvSecretMask
		}
	}
	return ProjectEnv{EnvVars: redactedVars, EnvRaw: strings.Join(lines, "\n")}
}
