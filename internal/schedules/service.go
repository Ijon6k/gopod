package schedules

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/ijon6k/gopod/internal/notifications"
	"github.com/ijon6k/gopod/internal/podman"
	"github.com/ijon6k/gopod/internal/runtime"
)

// RuntimeExecutor provides non-interactive container execution and discovery.
type RuntimeExecutor interface {
	GetContainers(ctx context.Context) ([]podman.ContainerItem, error)
	ExecContainer(ctx context.Context, container string, argv []string, timeout time.Duration, maxBytes int) (runtime.ExecResult, error)
}

// ServiceResolver returns the projectID for a serviceID.
type ServiceResolver func(ctx context.Context, serviceID string) (string, error)

// AuditRecorder persists schedule audit events without coupling to internal/audit.
type AuditRecorder interface {
	Record(ctx context.Context, action, actor, target, category, ip, status string) error
}

// Notifier emits alerts asynchronously on schedule failure.
type Notifier interface {
	NotifyAsync(event, title, message string, fields map[string]string)
}

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Service coordinates persisted service schedules with a live cron runner.
type Service struct {
	store    *Store
	runtime  RuntimeExecutor
	resolve  ServiceResolver
	audit    AuditRecorder
	notifier Notifier

	mu      sync.Mutex
	cron    *cron.Cron
	entries map[string]cron.EntryID
	ctx     context.Context
	cancel  context.CancelFunc
	started bool
}

func NewService(store *Store, rt RuntimeExecutor, resolve ServiceResolver) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		store:   store,
		runtime: rt,
		resolve: resolve,
		cron:    cron.New(cron.WithParser(cronParser)),
		entries: make(map[string]cron.EntryID),
		ctx:     ctx,
		cancel:  cancel,
	}
}

func (s *Service) SetAuditRecorder(a AuditRecorder) { s.audit = a }
func (s *Service) SetNotifier(n Notifier)           { s.notifier = n }

func (s *Service) Start(ctx context.Context) error {
	items, err := s.store.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("load service schedules: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil
	}
	for _, item := range items {
		if item.Enabled {
			s.registerLocked(item)
		}
	}
	s.cron.Start()
	s.started = true
	return nil
}

func (s *Service) Stop() {
	s.cancel()
	s.mu.Lock()
	c := s.cron
	s.started = false
	s.entries = make(map[string]cron.EntryID)
	s.mu.Unlock()
	if c != nil {
		<-c.Stop().Done()
	}
}

func (s *Service) registerLocked(item Schedule) {
	if old, ok := s.entries[item.ID]; ok {
		s.cron.Remove(old)
		delete(s.entries, item.ID)
	}
	if !item.Enabled {
		return
	}
	id := item.ID
	serviceID := item.ServiceID
	eid, err := s.cron.AddFunc(item.Cron, func() {
		runCtx, cancel := context.WithTimeout(s.ctx, time.Duration(clampTimeout(item.TimeoutSec)+15)*time.Second)
		defer cancel()
		if _, err := s.RunNow(runCtx, serviceID, id, "scheduler", ""); err != nil {
			log.Printf("[schedules] scheduled run failed for %s (%s): %v", item.Name, id, err)
		}
	})
	if err != nil {
		log.Printf("[schedules] invalid cron %q for %s: %v", item.Cron, id, err)
		return
	}
	s.entries[id] = eid
}

func (s *Service) unregisterLocked(id string) {
	if old, ok := s.entries[id]; ok {
		s.cron.Remove(old)
		delete(s.entries, id)
	}
}

func (s *Service) List(ctx context.Context, serviceID string) ([]Schedule, error) {
	return s.store.ListByService(ctx, serviceID)
}

func (s *Service) Get(ctx context.Context, serviceID, id string) (*Schedule, error) {
	item, err := s.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if item.ServiceID != serviceID {
		return nil, ErrNotFound
	}
	return item, nil
}

func (s *Service) ResolveProjectID(ctx context.Context, serviceID string) (string, error) {
	if s.resolve == nil {
		return "", ErrNotFound
	}
	return s.resolve(ctx, serviceID)
}

func (s *Service) Create(ctx context.Context, serviceID string, req CreateRequest, actor, ip string) (*Schedule, error) {
	projectID, err := s.ResolveProjectID(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrBadInput)
	}
	cronExpr := strings.TrimSpace(req.Cron)
	if err := validateCron(cronExpr); err != nil {
		return nil, err
	}
	argv, err := validateArgv(req.Argv)
	if err != nil {
		return nil, err
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item := Schedule{
		ServiceID:     serviceID,
		ProjectID:     projectID,
		ContainerName: strings.TrimSpace(req.ContainerName),
		Name:          name,
		Cron:          cronExpr,
		Argv:          argv,
		TimeoutSec:    clampTimeout(req.TimeoutSec),
		Enabled:       enabled,
	}
	created, err := s.store.Create(ctx, item)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.registerLocked(*created)
	s.mu.Unlock()
	if s.audit != nil {
		_ = s.audit.Record(ctx, "schedule.create", actor, created.ServiceID+"/"+created.Name, "services", ip, "success")
	}
	return created, nil
}

func (s *Service) Update(ctx context.Context, serviceID, id string, req UpdateRequest, actor, ip string) (*Schedule, error) {
	existing, err := s.Get(ctx, serviceID, id)
	if err != nil {
		return nil, err
	}
	next := *existing
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", ErrBadInput)
		}
		next.Name = name
	}
	if req.ContainerName != nil {
		next.ContainerName = strings.TrimSpace(*req.ContainerName)
	}
	if req.Cron != nil {
		cronExpr := strings.TrimSpace(*req.Cron)
		if err := validateCron(cronExpr); err != nil {
			return nil, err
		}
		next.Cron = cronExpr
	}
	if req.Argv != nil {
		argv, err := validateArgv(*req.Argv)
		if err != nil {
			return nil, err
		}
		next.Argv = argv
	}
	if req.TimeoutSec != nil {
		next.TimeoutSec = clampTimeout(*req.TimeoutSec)
	}
	if req.Enabled != nil {
		next.Enabled = *req.Enabled
	}
	updated, err := s.store.Update(ctx, next)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.registerLocked(*updated)
	s.mu.Unlock()
	if s.audit != nil {
		_ = s.audit.Record(ctx, "schedule.update", actor, updated.ServiceID+"/"+updated.Name, "services", ip, "success")
	}
	return updated, nil
}

func (s *Service) Delete(ctx context.Context, serviceID, id, actor, ip string) error {
	existing, err := s.Get(ctx, serviceID, id)
	if err != nil {
		return err
	}
	if err := s.store.Delete(ctx, serviceID, id); err != nil {
		return err
	}
	s.mu.Lock()
	s.unregisterLocked(id)
	s.mu.Unlock()
	if s.audit != nil {
		_ = s.audit.Record(ctx, "schedule.delete", actor, existing.ServiceID+"/"+existing.Name, "services", ip, "success")
	}
	return nil
}

func (s *Service) RunNow(ctx context.Context, serviceID, id, actor, ip string) (*RunResult, error) {
	item, err := s.Get(ctx, serviceID, id)
	if err != nil {
		return nil, err
	}
	if s.runtime == nil {
		return nil, fmt.Errorf("container runtime not initialized")
	}
	containers, err := s.runtime.GetContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	targetName, err := resolveServiceContainer(serviceID, item.ContainerName, containers)
	if err != nil {
		ranAt := time.Now().UTC().Format(time.RFC3339)
		_ = s.store.RecordRun(ctx, item.ID, ranAt, "error", -1, err.Error())
		return nil, err
	}

	timeout := time.Duration(clampTimeout(item.TimeoutSec)) * time.Second
	execRes, execErr := s.runtime.ExecContainer(ctx, targetName, item.Argv, timeout, 24*1024)
	ranAt := time.Now().UTC().Format(time.RFC3339)
	combined := combineOutput(execRes.Stdout, execRes.Stderr)
	status := "succeeded"
	exitCode := execRes.ExitCode
	if execErr != nil {
		status = "error"
		exitCode = -1
		combined = execErr.Error()
	} else if execRes.TimedOut {
		status = "timeout"
	} else if execRes.ExitCode != 0 {
		status = "failed"
	}
	_ = s.store.RecordRun(ctx, item.ID, ranAt, status, exitCode, combined)

	if status != "succeeded" && s.notifier != nil {
		s.notifier.NotifyAsync(
			notifications.EventContainerAlert,
			fmt.Sprintf("Schedule failed: %s", item.Name),
			fmt.Sprintf("Scheduled command on service %s (%s) exited with status %s (code %d).", item.ServiceID, targetName, status, exitCode),
			map[string]string{
				"projectId":  item.ProjectID,
				"serviceId":  item.ServiceID,
				"scheduleId": item.ID,
				"container":  targetName,
				"status":     status,
			},
		)
	}
	if s.audit != nil {
		auditStatus := "success"
		if status != "succeeded" {
			auditStatus = "failed"
		}
		_ = s.audit.Record(ctx, "schedule.run", actor, item.ServiceID+"/"+item.Name, "services", ip, auditStatus)
	}
	return &RunResult{
		ScheduleID: item.ID,
		Container:  targetName,
		Status:     status,
		ExitCode:   exitCode,
		Output:     truncateTail(combined, MaxOutputBytes),
		DurationMs: execRes.DurationMs,
		TimedOut:   execRes.TimedOut,
		Truncated:  execRes.Truncated,
		RanAt:      ranAt,
	}, nil
}

func validateCron(expr string) error {
	if expr == "" {
		return fmt.Errorf("%w: cron expression is required", ErrBadInput)
	}
	if _, err := cronParser.Parse(expr); err != nil {
		return fmt.Errorf("%w: invalid cron expression %q: %w", ErrBadInput, expr, err)
	}
	return nil
}

func validateArgv(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, a := range in {
		if strings.ContainsRune(a, '\x00') {
			return nil, fmt.Errorf("%w: argv must not contain NUL bytes", ErrBadInput)
		}
		out = append(out, a)
	}
	if len(out) == 0 || strings.TrimSpace(out[0]) == "" {
		return nil, fmt.Errorf("%w: argv command array must be non-empty", ErrBadInput)
	}
	return out, nil
}

func clampTimeout(sec int) int {
	if sec <= 0 {
		return DefaultTimeoutSec
	}
	if sec < MinTimeoutSec {
		return MinTimeoutSec
	}
	if sec > MaxTimeoutSec {
		return MaxTimeoutSec
	}
	return sec
}

func combineOutput(stdout, stderr string) string {
	stdout = strings.TrimRight(stdout, "\n")
	stderr = strings.TrimRight(stderr, "\n")
	if stdout != "" && stderr != "" {
		return stdout + "\n" + stderr
	}
	if stdout != "" {
		return stdout
	}
	return stderr
}

func resolveServiceContainer(serviceID, requested string, containers []podman.ContainerItem) (string, error) {
	req := strings.TrimSpace(requested)
	var matches []podman.ContainerItem
	for _, c := range containers {
		if c.Labels["gopod.service"] == serviceID || strings.HasPrefix(containerDisplayName(c), serviceID) {
			matches = append(matches, c)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return containerDisplayName(matches[i]) < containerDisplayName(matches[j])
	})
	if req != "" {
		for _, c := range matches {
			name := containerDisplayName(c)
			if name == req || c.ID == req || (len(c.ID) >= 12 && strings.HasPrefix(c.ID, req)) {
				if isControlPlane(name, c.Labels) {
					return "", fmt.Errorf("refusing to execute scheduled job inside control-plane container %q", name)
				}
				return name, nil
			}
		}
		return "", fmt.Errorf("%w: container %q not found for service %s", ErrBadInput, req, serviceID)
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("%w: no running container found for service %s", ErrBadInput, serviceID)
	}
	picked := matches[0]
	name := containerDisplayName(picked)
	if isControlPlane(name, picked.Labels) {
		return "", fmt.Errorf("refusing to execute scheduled job inside control-plane container %q", name)
	}
	return name, nil
}

func isControlPlane(name string, labels map[string]string) bool {
	if labels["gopod.role"] == "control-plane" || labels["gopod.role"] == "proxy" {
		return true
	}
	lower := strings.ToLower(name)
	return lower == "gopod" || lower == "gopod-caddy"
}

func containerDisplayName(c podman.ContainerItem) string {
	for _, n := range c.Names {
		if clean := strings.TrimPrefix(n, "/"); clean != "" {
			return clean
		}
	}
	return c.ID
}
