package audit

import "time"

// AuditLog represents a structured infrastructure or security event.
type AuditLog struct {
	ID            string    `json:"id"`
	Action        string    `json:"action"`
	Actor         string    `json:"actor"`
	Target        string    `json:"target"`
	Category      string    `json:"category"`
	IP            string    `json:"ip"`
	Status        string    `json:"status"`
	Outcome       string    `json:"outcome"`
	ActorUserID   string    `json:"actorUserId,omitempty"`
	ActorEmail    string    `json:"actorEmail,omitempty"`
	ActorName     string    `json:"actorName,omitempty"`
	ActorRole     string    `json:"actorRole,omitempty"`
	ActorType     string    `json:"actorType,omitempty"`
	AuthMethod    string    `json:"authMethod,omitempty"`
	Source        string    `json:"source"`
	TokenID       string    `json:"tokenId,omitempty"`
	TokenName     string    `json:"tokenName,omitempty"`
	TokenPrefix   string    `json:"tokenPrefix,omitempty"`
	TokenPreset   string    `json:"tokenPreset,omitempty"`
	ClientName    string    `json:"clientName,omitempty"`
	ClientVersion string    `json:"clientVersion,omitempty"`
	ClientLabel   string    `json:"clientLabel,omitempty"`
	UserAgent     string    `json:"userAgent,omitempty"`
	RequestID     string    `json:"requestId,omitempty"`
	ProjectID     string    `json:"projectId,omitempty"`
	ServiceID     string    `json:"serviceId,omitempty"`
	TargetType    string    `json:"targetType,omitempty"`
	TargetID      string    `json:"targetId,omitempty"`
	TargetLabel   string    `json:"targetLabel,omitempty"`
	Summary       string    `json:"summary,omitempty"`
	Detail        string    `json:"detail,omitempty"`
	Error         string    `json:"error,omitempty"`
	Legacy        bool      `json:"legacy,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	TimeAgo       string    `json:"timeAgo"`
}

// Event is the input for a canonical audit event. Request identity fields are
// filled from requestmeta in the context when not explicitly provided.
type Event struct {
	Action      string
	Category    string
	Outcome     string
	Actor       string
	Target      string
	TargetType  string
	TargetID    string
	TargetLabel string
	ProjectID   string
	ServiceID   string
	Summary     string
	Detail      string
	Error       string
	IP          string
	Source      string
}

// CursorFilter describes keyset-paginated audit queries. Scope fields are
// applied in SQL before the cursor limit so callers never see out-of-scope
// rows or counts.
type CursorFilter struct {
	Query           string
	Category        string
	Action          string
	Actor           string
	Source          string
	Status          string
	ProjectID       string
	ServiceID       string
	From            string
	To              string
	Limit           int
	Cursor          string
	Scoped          bool
	OpenProjects    []string // projects where all services/events are visible
	ScopedProjects  []string // projects filtered to AllowedServices
	AllowedServices []string
	OwnUserID       string
}
