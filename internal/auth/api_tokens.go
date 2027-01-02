package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// APITokenPrefix identifies scoped API bearer tokens issued by GOPOD.
	APITokenPrefix = "gp_"

	// TokenPresetObserver is read-only access to monitoring, activity, runtime, and resources.
	TokenPresetObserver = "observer"
	// TokenPresetOperator allows day-to-day deploy, runtime control, domains, and backups without deletes or secret reveal.
	TokenPresetOperator = "operator"
	// TokenPresetSysadmin grants full management permissions with secret reveal OFF by default.
	TokenPresetSysadmin = "sysadmin"
	// TokenPresetCustom marks a custom permission combination.
	TokenPresetCustom = "custom"
)

var (
	// ErrAPITokenInvalid is returned when a bearer token does not match an active token.
	ErrAPITokenInvalid = errors.New("invalid API token")
	// ErrAPITokenRevoked is returned when a token has been revoked.
	ErrAPITokenRevoked = errors.New("API token has been revoked")
	// ErrAPITokenExpired is returned when a token is past its expiration time.
	ErrAPITokenExpired = errors.New("API token has expired")
	// ErrAPITokenNotFound is returned when updating or revoking an unknown token ID.
	ErrAPITokenNotFound = errors.New("API token not found")
	// ErrPermissionEscalation is returned when a caller requests permissions or project scopes beyond their own account.
	ErrPermissionEscalation = errors.New("requested permissions exceed your account capabilities")
)

// APIToken represents a scoped personal/automation bearer token.
// TokenHash is never serialized to JSON.
type APIToken struct {
	EnabledTools int             `json:"enabledTools,omitempty"`
	TotalTools   int             `json:"totalTools,omitempty"`
	ID           string          `json:"id"`
	UserID       string          `json:"userId"`
	UserName     string          `json:"userName,omitempty"`
	UserEmail    string          `json:"userEmail,omitempty"`
	Name         string          `json:"name"`
	TokenHash    string          `json:"-"`
	Prefix       string          `json:"prefix"`
	Preset       string          `json:"preset"`
	Permissions  UserPermissions `json:"permissions"`
	ProjectScope string          `json:"projectScope,omitempty"`
	ExpiresAt    *time.Time      `json:"expiresAt,omitempty"`
	LastUsedAt   *time.Time      `json:"lastUsedAt,omitempty"`
	LastIP       string          `json:"lastIp,omitempty"`
	LastClient   string          `json:"lastClient,omitempty"`
	LastTool     string          `json:"lastTool,omitempty"`
	CallCount    int64           `json:"callCount"`
	RevokedAt    *time.Time      `json:"revokedAt,omitempty"`
	CreatedAt    time.Time       `json:"createdAt"`
	IsExpired    bool            `json:"isExpired"`
	IsRevoked    bool            `json:"isRevoked"`
}

// CreateAPITokenRequest creates a new scoped API token.
type CreateAPITokenRequest struct {
	Name          string           `json:"name"`
	Preset        string           `json:"preset"`
	Permissions   *UserPermissions `json:"permissions,omitempty"`
	ProjectScope  string           `json:"projectScope,omitempty"`
	ExpiresInDays *int             `json:"expiresInDays,omitempty"`
	ExpiresAt     *time.Time       `json:"expiresAt,omitempty"`
}

// ToolCounts reports enabled and total MCP tools for a permission set.
type ToolCounts struct {
	Enabled int `json:"enabled"`
	Total   int `json:"total"`
}

// ToolCountsResponse reports total tools and counts for built-in presets.
type ToolCountsResponse struct {
	Total   int                   `json:"total"`
	Presets map[string]ToolCounts `json:"presets"`
}

// CreateAPITokenResponse returns the plaintext token exactly once upon creation.
type CreateAPITokenResponse struct {
	Token    string   `json:"token"`
	APIToken APIToken `json:"apiToken"`
}

// UpdateAPITokenRequest updates a token's name, preset, permissions, or project scope live.
type UpdateAPITokenRequest struct {
	Name         *string          `json:"name,omitempty"`
	Preset       *string          `json:"preset,omitempty"`
	Permissions  *UserPermissions `json:"permissions,omitempty"`
	ProjectScope *string          `json:"projectScope,omitempty"`
}

// APITokenRepository persists and queries scoped API tokens.
type APITokenRepository interface {
	CreateAPIToken(ctx context.Context, tok APIToken) error
	GetAPITokenByHash(ctx context.Context, hash string) (*APIToken, *User, error)
	GetAPITokenByID(ctx context.Context, id string) (*APIToken, error)
	ListAPITokens(ctx context.Context, userID string) ([]APIToken, error)
	UpdateAPIToken(ctx context.Context, tok APIToken) error
	RevokeAPIToken(ctx context.Context, id, ownerUserID string, at time.Time) (bool, error)
	DeleteAPIToken(ctx context.Context, id, ownerUserID string) (bool, error)
	RecordAPITokenUsage(ctx context.Context, id, ip, client, tool string, at time.Time) error
	UpdateAPITokenTool(ctx context.Context, id, tool string, at time.Time) error
}

// IsAPITokenString reports whether raw carries the GOPOD API token prefix.
func IsAPITokenString(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), APITokenPrefix)
}

// HashAPIToken returns the lowercase SHA-256 hex digest of a raw API token.
func HashAPIToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

// GenerateAPIToken creates a cryptographically random gp_ token, its display prefix, and SHA-256 hash.
func GenerateAPIToken() (raw string, prefix string, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", err
	}
	encoded := hex.EncodeToString(buf)
	raw = APITokenPrefix + encoded
	prefix = APITokenPrefix + encoded[:8]
	hash = HashAPIToken(raw)
	return raw, prefix, hash, nil
}

// PresetPermissions returns the capability template for the named preset.
// Sysadmin keeps canRevealSecrets OFF by default; callers must opt in explicitly.
func PresetPermissions(preset string) (UserPermissions, bool) {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case TokenPresetObserver:
		return UserPermissions{
			CanAccessRuntime:  true,
			CanViewMonitoring: true,
			CanViewActivity:   true,
		}, true
	case TokenPresetOperator:
		return UserPermissions{
			CanDeployServices: true,
			CanManageDomains:  true,
			CanManageBackups:  true,
			CanAccessRuntime:  true,
			CanControlRuntime: true,
			CanViewMonitoring: true,
			CanViewActivity:   true,
		}, true
	case TokenPresetSysadmin:
		p := AllPermissions()
		p.CanRevealSecrets = false
		return p, true
	default:
		return UserPermissions{}, false
	}
}

// InferTokenPreset identifies which built-in preset matches p, or "custom".
func InferTokenPreset(p UserPermissions) string {
	norm := p.Normalize()
	obs, _ := PresetPermissions(TokenPresetObserver)
	if norm == obs {
		return TokenPresetObserver
	}
	op, _ := PresetPermissions(TokenPresetOperator)
	if norm == op {
		return TokenPresetOperator
	}
	sys, _ := PresetPermissions(TokenPresetSysadmin)
	if norm == sys {
		return TokenPresetSysadmin
	}
	if norm == AllPermissions() {
		return TokenPresetSysadmin
	}
	return TokenPresetCustom
}

// NormalizeProjectScope trims and normalizes an optional comma-separated project scope list.
func NormalizeProjectScope(scope string) string {
	parts := strings.Split(scope, ",")
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		id := strings.TrimSpace(p)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return strings.Join(out, ",")
}

// ParseProjectScope splits a project scope string into individual project IDs.
// Empty slice means unrestricted (all projects allowed).
func ParseProjectScope(scope string) []string {
	norm := NormalizeProjectScope(scope)
	if norm == "" {
		return nil
	}
	return strings.Split(norm, ",")
}

// TokenAllowsProject reports whether a token's projectScope permits access to projectID.
// Empty projectScope means all projects are permitted.
func TokenAllowsProject(projectScope, projectID string) bool {
	ids := ParseProjectScope(projectScope)
	if len(ids) == 0 {
		return true
	}
	target := strings.TrimSpace(projectID)
	if target == "" {
		return false
	}
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

// EffectiveTokenPermissions returns the active permissions for a token, clamped
// against the owning user's permissions for non-admin accounts.
func EffectiveTokenPermissions(tok *APIToken, user *User) UserPermissions {
	if tok == nil || user == nil {
		return DefaultMemberPermissions()
	}
	tp := tok.Permissions.Normalize()
	if user.IsAdmin() {
		return tp
	}
	up := user.EffectivePermissions()
	return UserPermissions{
		CanCreateProjects: tp.CanCreateProjects && up.CanCreateProjects,
		CanDeleteProjects: tp.CanDeleteProjects && up.CanDeleteProjects,
		CanCreateServices: tp.CanCreateServices && up.CanCreateServices,
		CanDeployServices: tp.CanDeployServices && up.CanDeployServices,
		CanDeleteServices: tp.CanDeleteServices && up.CanDeleteServices,
		CanRevealSecrets:  tp.CanRevealSecrets && up.CanRevealSecrets,
		CanExecContainers: tp.CanExecContainers && up.CanExecContainers,
		CanManageDomains:  tp.CanManageDomains && up.CanManageDomains,
		CanManageBackups:  tp.CanManageBackups && up.CanManageBackups,
		CanAccessRuntime:  tp.CanAccessRuntime && up.CanAccessRuntime,
		CanControlRuntime: tp.CanControlRuntime && up.CanControlRuntime,
		CanViewMonitoring: tp.CanViewMonitoring && up.CanViewMonitoring,
		CanViewActivity:   tp.CanViewActivity && up.CanViewActivity,
	}.Normalize()
}

func (s *Service) toolCountsFor(p UserPermissions) (enabled, total int) {
	if s.toolCounter == nil {
		return 0, 0
	}
	return s.toolCounter(p.Normalize())
}

func (s *Service) decorateTokenToolCounts(tok *APIToken) {
	if tok == nil {
		return
	}
	enabled, total := s.toolCountsFor(tok.Permissions)
	tok.EnabledTools = enabled
	tok.TotalTools = total
}

// ToolCountsSummary returns tool counts for the UI and built-in token presets.
func (s *Service) ToolCountsSummary() ToolCountsResponse {
	resp := ToolCountsResponse{Presets: map[string]ToolCounts{}}
	for _, preset := range []string{TokenPresetObserver, TokenPresetOperator, TokenPresetSysadmin} {
		perms, _ := PresetPermissions(preset)
		enabled, total := s.toolCountsFor(perms)
		resp.Total = total
		resp.Presets[preset] = ToolCounts{Enabled: enabled, Total: total}
	}
	sysPerms, _ := PresetPermissions(TokenPresetSysadmin)
	sysPerms.CanRevealSecrets = true
	enabled, total := s.toolCountsFor(sysPerms)
	if total > 0 {
		resp.Total = total
	}
	resp.Presets["sysadminWithSecretReveal"] = ToolCounts{Enabled: enabled, Total: total}
	return resp
}

// CreateAPIToken validates input, persists the hashed token, and returns the raw token once.
func (s *Service) CreateAPIToken(ctx context.Context, user *User, req CreateAPITokenRequest, ip string) (*CreateAPITokenResponse, error) {
	if s.tokenRepo == nil {
		return nil, errors.New("API token store not initialized")
	}
	if user == nil || strings.TrimSpace(user.ID) == "" {
		return nil, errors.New("authenticated user required")
	}
	name := strings.TrimSpace(req.Name)
	if len(name) < 2 {
		return nil, errors.New("token name must be at least 2 characters")
	}
	if len(name) > 80 {
		return nil, errors.New("token name cannot exceed 80 characters")
	}

	var perms UserPermissions
	preset := strings.ToLower(strings.TrimSpace(req.Preset))
	if req.Permissions != nil {
		perms = req.Permissions.Normalize()
		if preset == "" {
			preset = InferTokenPreset(perms)
		}
	} else {
		if preset == "" {
			preset = TokenPresetObserver
		}
		var ok bool
		perms, ok = PresetPermissions(preset)
		if !ok {
			return nil, fmt.Errorf("unknown token preset %q (use observer, operator, or sysadmin)", req.Preset)
		}
	}

	// Enforce strict permission ceiling: never silently clamp an escalation request.
	ceiling := user.EffectivePermissions()
	if exceeded := perms.Exceeds(ceiling); len(exceeded) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrPermissionEscalation, joinPermissions(exceeded))
	}
	projectScope := NormalizeProjectScope(req.ProjectScope)
	if err := s.enforceProjectScopeCeiling(ctx, user, projectScope); err != nil {
		return nil, err
	}
	if req.Permissions != nil && preset == "" {
		preset = InferTokenPreset(perms)
	}

	var expiresAt *time.Time
	if req.ExpiresAt != nil {
		t := req.ExpiresAt.UTC()
		if t.Before(time.Now()) {
			return nil, errors.New("expiration date must be in the future")
		}
		expiresAt = &t
	} else if req.ExpiresInDays != nil && *req.ExpiresInDays > 0 {
		if *req.ExpiresInDays > 3650 {
			return nil, errors.New("expiration cannot exceed 3650 days")
		}
		t := time.Now().UTC().Add(time.Duration(*req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}

	raw, prefix, hash, err := GenerateAPIToken()
	if err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}
	idHex, err := GenerateRandomToken(8)
	if err != nil {
		return nil, fmt.Errorf("generate token id: %w", err)
	}

	now := time.Now().UTC()
	tok := APIToken{
		ID:           "tok_" + idHex,
		UserID:       user.ID,
		UserName:     user.Name,
		UserEmail:    user.Email,
		Name:         name,
		TokenHash:    hash,
		Prefix:       prefix,
		Preset:       preset,
		Permissions:  perms,
		ProjectScope: projectScope,
		ExpiresAt:    expiresAt,
		CreatedAt:    now,
	}

	if err := s.tokenRepo.CreateAPIToken(ctx, tok); err != nil {
		return nil, err
	}

	if s.audit != nil {
		_ = s.audit.Record(ctx, "api_token.create", user.Email, fmt.Sprintf("%s (%s, preset=%s)", tok.Name, tok.Prefix, tok.Preset), "security", ip, "success")
	}

	s.decorateTokenToolCounts(&tok)
	return &CreateAPITokenResponse{
		Token:    raw,
		APIToken: tok,
	}, nil
}

// ValidateAPIToken verifies a raw gp_ bearer token and returns the active token + user.
func (s *Service) ValidateAPIToken(ctx context.Context, raw string) (*APIToken, *User, error) {
	if s.tokenRepo == nil {
		return nil, nil, ErrAPITokenInvalid
	}
	trimmed := strings.TrimSpace(raw)
	if !IsAPITokenString(trimmed) {
		return nil, nil, ErrAPITokenInvalid
	}
	tok, user, err := s.tokenRepo.GetAPITokenByHash(ctx, HashAPIToken(trimmed))
	if err != nil {
		return nil, nil, err
	}
	if tok == nil || user == nil {
		return nil, nil, ErrAPITokenInvalid
	}
	if tok.RevokedAt != nil {
		return nil, nil, ErrAPITokenRevoked
	}
	if tok.ExpiresAt != nil && tok.ExpiresAt.Before(time.Now()) {
		return nil, nil, ErrAPITokenExpired
	}
	// Clamp non-admin token permissions against owner's live permissions.
	tok.Permissions = EffectiveTokenPermissions(tok, user)
	return tok, user, nil
}

// RecordAPITokenUsage updates last_used_at, call_count, and optional ip/client/tool metadata.
func (s *Service) RecordAPITokenUsage(ctx context.Context, tokenID, ip, client, tool string) {
	if s.tokenRepo == nil || strings.TrimSpace(tokenID) == "" {
		return
	}
	_ = s.tokenRepo.RecordAPITokenUsage(ctx, tokenID, strings.TrimSpace(ip), SanitizeUserAgent(client), strings.TrimSpace(tool), time.Now().UTC())
}

// UpdateAPITokenTool records the latest executed action/tool name without double-counting call_count.
func (s *Service) UpdateAPITokenTool(ctx context.Context, tokenID, tool string) {
	if s.tokenRepo == nil || strings.TrimSpace(tokenID) == "" || strings.TrimSpace(tool) == "" {
		return
	}
	_ = s.tokenRepo.UpdateAPITokenTool(ctx, tokenID, strings.TrimSpace(tool), time.Now().UTC())
}

// ListAPITokens lists tokens for user (all tokens if admin, own tokens otherwise).
func (s *Service) ListAPITokens(ctx context.Context, user *User) ([]APIToken, error) {
	if s.tokenRepo == nil {
		return []APIToken{}, nil
	}
	if user == nil {
		return nil, errors.New("authenticated user required")
	}
	filterUserID := user.ID
	if user.IsAdmin() {
		filterUserID = ""
	}
	tokens, err := s.tokenRepo.ListAPITokens(ctx, filterUserID)
	if err != nil {
		return nil, err
	}
	for i := range tokens {
		s.decorateTokenToolCounts(&tokens[i])
	}
	return tokens, nil
}

// UpdateAPIToken updates a token's metadata, preset, permissions, or project scope live.
func (s *Service) UpdateAPIToken(ctx context.Context, actor *User, id string, req UpdateAPITokenRequest, ip string) (*APIToken, error) {
	if s.tokenRepo == nil {
		return nil, errors.New("API token store not initialized")
	}
	if actor == nil {
		return nil, errors.New("authenticated user required")
	}
	existing, err := s.tokenRepo.GetAPITokenByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrAPITokenNotFound
	}
	if !actor.IsAdmin() && existing.UserID != actor.ID {
		return nil, ErrAPITokenNotFound
	}
	if existing.RevokedAt != nil {
		return nil, errors.New("cannot update a revoked API token")
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if len(name) < 2 || len(name) > 80 {
			return nil, errors.New("token name must be between 2 and 80 characters")
		}
		existing.Name = name
	}
	if req.ProjectScope != nil {
		projectScope := NormalizeProjectScope(*req.ProjectScope)
		if err := s.enforceProjectScopeCeiling(ctx, actor, projectScope); err != nil {
			return nil, err
		}
		existing.ProjectScope = projectScope
	}
	if req.Permissions != nil {
		existing.Permissions = req.Permissions.Normalize()
		if req.Preset != nil && strings.TrimSpace(*req.Preset) != "" {
			existing.Preset = strings.ToLower(strings.TrimSpace(*req.Preset))
		} else {
			existing.Preset = InferTokenPreset(existing.Permissions)
		}
	} else if req.Preset != nil {
		preset := strings.ToLower(strings.TrimSpace(*req.Preset))
		perms, ok := PresetPermissions(preset)
		if !ok {
			return nil, fmt.Errorf("unknown token preset %q", *req.Preset)
		}
		// Preserve explicit canRevealSecrets if switching to sysadmin only? No, keep default OFF when switching preset!
		existing.Permissions = perms
		existing.Preset = preset
	}

	if exceeded := existing.Permissions.Exceeds(actor.EffectivePermissions()); len(exceeded) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrPermissionEscalation, joinPermissions(exceeded))
	}
	if err := s.enforceProjectScopeCeiling(ctx, actor, existing.ProjectScope); err != nil {
		return nil, err
	}

	if err := s.tokenRepo.UpdateAPIToken(ctx, *existing); err != nil {
		return nil, err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, "api_token.update", actor.Email, fmt.Sprintf("%s (%s, preset=%s)", existing.Name, existing.Prefix, existing.Preset), "security", ip, "success")
	}
	return existing, nil
}

func joinPermissions(perms []Permission) string {
	parts := make([]string, len(perms))
	for i, p := range perms {
		parts[i] = string(p)
	}
	return strings.Join(parts, ", ")
}

func (s *Service) enforceProjectScopeCeiling(ctx context.Context, user *User, projectScope string) error {
	if user == nil || user.IsAdmin() {
		return nil
	}
	if s.access == nil {
		return fmt.Errorf("%w: project scope store unavailable", ErrPermissionEscalation)
	}
	allowedIDs, err := s.access.ListUserProjects(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("%w: failed to verify project access", ErrPermissionEscalation)
	}
	requested := ParseProjectScope(projectScope)
	if len(requested) == 0 {
		return fmt.Errorf("%w: non-admin tokens must specify a project scope", ErrPermissionEscalation)
	}
	allowed := make(map[string]bool, len(allowedIDs))
	for _, id := range allowedIDs {
		allowed[id] = true
	}
	for _, id := range requested {
		if !allowed[id] {
			return fmt.Errorf("%w: project %q is outside your access scope", ErrPermissionEscalation, id)
		}
	}
	return nil
}

// RevokeAPIToken marks a token revoked (or permanently deletes it when hard=true).
func (s *Service) RevokeAPIToken(ctx context.Context, actor *User, id string, hard bool, ip string) error {
	if s.tokenRepo == nil {
		return errors.New("API token store not initialized")
	}
	if actor == nil {
		return errors.New("authenticated user required")
	}
	ownerID := actor.ID
	if actor.IsAdmin() {
		ownerID = ""
	}
	existing, _ := s.tokenRepo.GetAPITokenByID(ctx, id)
	var ok bool
	var err error
	if hard {
		ok, err = s.tokenRepo.DeleteAPIToken(ctx, id, ownerID)
	} else {
		ok, err = s.tokenRepo.RevokeAPIToken(ctx, id, ownerID, time.Now().UTC())
	}
	if err != nil {
		return err
	}
	if !ok {
		return ErrAPITokenNotFound
	}
	target := id
	if existing != nil {
		target = fmt.Sprintf("%s (%s)", existing.Name, existing.Prefix)
	}
	action := "api_token.revoke"
	if hard {
		action = "api_token.delete"
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, action, actor.Email, target, "security", ip, "success")
	}
	return nil
}
