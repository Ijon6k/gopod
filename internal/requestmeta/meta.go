package requestmeta

import (
	"context"
	"strings"
)

// Meta carries request-scope identity and transport metadata for audit records.
type Meta struct {
	UserID        string
	Email         string
	Name          string
	Role          string
	ActorType     string
	AuthMethod    string
	Source        string
	TokenID       string
	TokenName     string
	TokenPrefix   string
	TokenPreset   string
	ClientName    string
	ClientVersion string
	ClientLabel   string
	IP            string
	UserAgent     string
	RequestID     string
}

type contextKey struct{}

// With returns a copy of ctx carrying meta.
func With(ctx context.Context, meta Meta) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, contextKey{}, meta)
}

// From returns request metadata placed into ctx by auth/action/MCP boundaries.
func From(ctx context.Context) Meta {
	if ctx == nil {
		return Meta{}
	}
	m, _ := ctx.Value(contextKey{}).(Meta)
	return m
}

// WithClient returns a copy of ctx with client label fields updated.
func WithClient(ctx context.Context, label string) context.Context {
	m := From(ctx)
	m.ClientLabel = strings.TrimSpace(label)
	if m.ClientName == "" {
		m.ClientName = m.ClientLabel
	}
	if m.ClientVersion == "" {
		if i := strings.LastIndex(m.ClientLabel, " "); i > 0 {
			m.ClientName = strings.TrimSpace(m.ClientLabel[:i])
			m.ClientVersion = strings.TrimSpace(m.ClientLabel[i+1:])
		}
	}
	return With(ctx, m)
}
