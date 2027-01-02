package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ijon6k/gopod/internal/activity"
	"github.com/ijon6k/gopod/internal/audit"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/credentials"
	"github.com/ijon6k/gopod/internal/dns"
	"github.com/ijon6k/gopod/internal/githubapp"
	"github.com/ijon6k/gopod/internal/ingress"
	"github.com/ijon6k/gopod/internal/notifications"
	"github.com/ijon6k/gopod/internal/projects"
	"github.com/ijon6k/gopod/internal/runtime"
	"github.com/ijon6k/gopod/internal/schedules"
	"github.com/ijon6k/gopod/internal/services"
	"github.com/ijon6k/gopod/internal/storage"
	"github.com/ijon6k/gopod/internal/templates"
)

// RiskLevel classifies the side-effect profile of an action.
type RiskLevel string

const (
	RiskRead        RiskLevel = "read"
	RiskWrite       RiskLevel = "write"
	RiskDestructive RiskLevel = "destructive"
)

var (
	// ErrActionNotFound indicates an unknown action name.
	ErrActionNotFound = errors.New("action not found")
	// ErrForbidden indicates insufficient permission or project scope.
	ErrForbidden = errors.New("forbidden")
	// ErrBadInput indicates invalid action arguments.
	ErrBadInput = errors.New("invalid input")
)

// Caller identifies the authenticated principal executing an action.
type Caller struct {
	User   *auth.User
	Token  *auth.APIToken
	IP     string
	Client string
	Source string // "mcp", "cli", "api"
}

// ActorLabel returns a stable label for audit logs.
func (c Caller) ActorLabel() string {
	if c.Token != nil {
		base := fmt.Sprintf("token:%s", c.Token.Name)
		if c.User != nil && c.User.Email != "" {
			return base + " (" + c.User.Email + ")"
		}
		return base
	}
	if c.User != nil && c.User.Email != "" {
		return c.User.Email
	}
	return "unknown"
}

// HasPermission checks the caller's effective permission strictly.
// API tokens never bypass token permissions via admin ownership.
func (c Caller) HasPermission(perm auth.Permission) bool {
	if c.User == nil {
		return false
	}
	if c.Token != nil {
		return c.Token.Permissions.Has(perm)
	}
	return c.User.HasPermission(perm)
}

// AllowsProject checks whether the caller may access projectID.
func (c Caller) AllowsProject(ctx context.Context, projectID string, access *auth.AccessChecker) bool {
	if c.User == nil {
		return false
	}
	pid := strings.TrimSpace(projectID)
	if pid == "" {
		return false
	}
	if c.Token != nil && !auth.TokenAllowsProject(c.Token.ProjectScope, pid) {
		return false
	}
	if c.User.IsAdmin() {
		return true
	}
	if access == nil {
		return false
	}
	ok, err := access.CanAccessProject(ctx, c.User.ID, pid)
	return err == nil && ok
}

// IsProjectScopedToken reports whether the caller is using an API token restricted to specific projects.
func (c Caller) IsProjectScopedToken() bool {
	return c.Token != nil && strings.TrimSpace(c.Token.ProjectScope) != ""
}

// AllowedProjectSet returns the allowed project IDs when the caller is restricted.
func (c Caller) AllowedProjectSet(ctx context.Context, access *auth.AccessChecker) (restricted bool, allowed map[string]bool) {
	if c.User == nil {
		return true, map[string]bool{}
	}
	var tokenIDs []string
	if c.Token != nil {
		tokenIDs = auth.ParseProjectScope(c.Token.ProjectScope)
	}
	if c.User.IsAdmin() {
		if len(tokenIDs) == 0 {
			return false, nil
		}
		set := make(map[string]bool, len(tokenIDs))
		for _, id := range tokenIDs {
			set[id] = true
		}
		return true, set
	}
	if access == nil {
		return true, map[string]bool{}
	}
	ids, err := access.ListUserProjects(ctx, c.User.ID)
	if err != nil {
		return true, map[string]bool{}
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		if len(tokenIDs) > 0 {
			for _, tid := range tokenIDs {
				if id == tid {
					set[id] = true
					break
				}
			}
		} else {
			set[id] = true
		}
	}
	return true, set
}

// Action defines a single unified capability exposed across HTTP, CLI, and MCP.
type Action struct {
	Name          string                                                                      `json:"name"`
	Description   string                                                                      `json:"description"`
	Category      string                                                                      `json:"category"`
	InputSchema   json.RawMessage                                                             `json:"inputSchema"`
	Permission    auth.Permission                                                             `json:"permission"`
	RiskLevel     RiskLevel                                                                   `json:"riskLevel"`
	ProjectScoped bool                                                                        `json:"projectScoped"`
	Run           func(ctx context.Context, caller Caller, args json.RawMessage) (any, error) `json:"-"`
}

// Deps supplies domain services reused by the action registry.
type Deps struct {
	Projects         *projects.Service
	Services         *services.WorkloadService
	Schedules        *schedules.Service
	Ingress          *ingress.Service
	Runtime          *runtime.Service
	Storage          *storage.Service
	Credentials      *credentials.Service
	DNS              *dns.Service
	GitHubApps       *githubapp.Service
	Notifications    *notifications.Service
	Audit            *audit.Service
	Activity         *activity.Store
	Auth             *auth.Service
	Access           *auth.AccessChecker
	Templates        *templates.Store
	PodmanSocketPath func() string
	Version          string
}

// Registry owns the single catalog of GOPOD actions.
type Registry struct {
	deps    Deps
	actions []Action
	byName  map[string]Action
}

// NewRegistry builds and registers all 50 structured GOPOD actions.
func NewRegistry(deps Deps) *Registry {
	r := &Registry{
		deps:   deps,
		byName: make(map[string]Action),
	}
	for _, a := range buildWorkloadActions(deps) {
		r.register(a)
	}
	for _, a := range buildPlatformActions(deps) {
		r.register(a)
	}
	for _, a := range buildOpsActions(deps) {
		r.register(a)
	}
	for _, a := range buildBatchActions(deps) {
		r.register(a)
	}
	for _, a := range buildScheduleActions(deps) {
		r.register(a)
	}
	return r
}

func (r *Registry) register(a Action) {
	r.actions = append(r.actions, a)
	r.byName[a.Name] = a
}

// TotalCount returns the number of registered actions.
func (r *Registry) TotalCount() int { return len(r.actions) }

// EnabledCount returns how many actions are allowed by permissions p.
func (r *Registry) EnabledCount(p auth.UserPermissions) int {
	n := 0
	for _, a := range r.actions {
		if p.Has(a.Permission) {
			n++
		}
	}
	return n
}

// CountsForPermissions returns enabled and total action counts.
func (r *Registry) CountsForPermissions(p auth.UserPermissions) (enabled, total int) {
	return r.EnabledCount(p), r.TotalCount()
}

// All returns every registered action in stable order.
func (r *Registry) All() []Action {
	out := make([]Action, len(r.actions))
	copy(out, r.actions)
	return out
}

// Get returns a single action by name.
func (r *Registry) Get(name string) (Action, bool) {
	a, ok := r.byName[strings.TrimSpace(name)]
	return a, ok
}

// ListForCaller returns only actions permitted for the caller's active permissions.
func (r *Registry) ListForCaller(caller Caller) []Action {
	out := make([]Action, 0, len(r.actions))
	for _, a := range r.actions {
		if caller.HasPermission(a.Permission) {
			out = append(out, a)
		}
	}
	return out
}

// Execute validates authorization, invokes the action, updates token usage metadata,
// and records an audit log entry with redacted arguments.
func (r *Registry) Execute(ctx context.Context, caller Caller, name string, rawArgs json.RawMessage) (any, error) {
	action, ok := r.Get(name)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrActionNotFound, name)
	}
	if !caller.HasPermission(action.Permission) {
		r.recordAudit(ctx, caller, action, rawArgs, "denied")
		return nil, fmt.Errorf("%w: missing required permission %s for %s", ErrForbidden, action.Permission, action.Name)
	}
	if len(bytesTrimSpace(rawArgs)) == 0 {
		rawArgs = json.RawMessage("{}")
	}

	if r.deps.Auth != nil && caller.Token != nil {
		// HTTP middleware / MCP entry already incremented call_count; only stamp last_tool here.
		r.deps.Auth.UpdateAPITokenTool(ctx, caller.Token.ID, action.Name)
	}

	res, err := action.Run(ctx, caller, rawArgs)
	status := "success"
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			status = "denied"
		} else {
			status = "failure"
		}
	}
	r.recordAudit(ctx, caller, action, rawArgs, status)
	return res, err
}

func (r *Registry) recordAudit(ctx context.Context, caller Caller, action Action, rawArgs json.RawMessage, status string) {
	if r.deps.Audit == nil {
		return
	}
	// Avoid flooding audit table on high-frequency read-only calls unless via API token/MCP
	if action.RiskLevel == RiskRead && caller.Token == nil && caller.Source != "mcp" {
		return
	}
	redacted := RedactArgsJSON(rawArgs)
	source := caller.Source
	if source == "" {
		source = "action"
	}
	auditAction := fmt.Sprintf("%s.%s", source, action.Name)
	category := action.Category
	if category == "" {
		category = "automation"
	}
	target := action.Name
	if redacted != "" && redacted != "{}" {
		if len(redacted) > 280 {
			redacted = redacted[:280] + "..."
		}
		target = fmt.Sprintf("%s args=%s", action.Name, redacted)
	}
	_ = r.deps.Audit.Record(ctx, auditAction, caller.ActorLabel(), target, category, caller.IP, status)
}

func decodeArgs(raw json.RawMessage, dst any) error {
	if len(bytesTrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("%w: %w", ErrBadInput, err)
	}
	return nil
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func schemaJSON(obj map[string]any) json.RawMessage {
	b, _ := json.Marshal(obj)
	return json.RawMessage(b)
}

func objSchema(props map[string]any, required ...string) json.RawMessage {
	if props == nil {
		props = map[string]any{}
	}
	m := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		m["required"] = required
	}
	return schemaJSON(m)
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func enumProp(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": values}
}

func ensureProjectAccess(ctx context.Context, caller Caller, access *auth.AccessChecker, projectID string) error {
	if !caller.AllowsProject(ctx, projectID, access) {
		return fmt.Errorf("%w: project %q is outside allowed scope", ErrForbidden, projectID)
	}
	return nil
}

func formatTimeISO(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
