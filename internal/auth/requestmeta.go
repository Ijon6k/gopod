package auth

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/ijon6k/gopod/internal/requestmeta"
)

// ApplyRequestMeta enriches r's context with structured audit identity metadata.
func ApplyRequestMeta(r *http.Request, user *User, tok *APIToken) *http.Request {
	if r == nil {
		return r
	}
	meta := requestmeta.Meta{
		IP:        ClientIP(r),
		UserAgent: sanitizeAuditText(r.UserAgent(), 300),
		RequestID: sanitizeAuditText(r.Header.Get("X-Request-ID"), 128),
	}
	if meta.RequestID == "" {
		meta.RequestID = "req-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	}
	path := strings.ToLower(r.URL.Path)
	clientHeader := strings.TrimSpace(r.Header.Get("X-Gopod-Client"))
	ua := strings.ToLower(r.UserAgent())
	source := "web"
	if tok != nil {
		source = "api"
		meta.ActorType = "token"
		meta.AuthMethod = "api_token"
		meta.TokenID = tok.ID
		meta.TokenName = tok.Name
		meta.TokenPrefix = tok.Prefix
		meta.TokenPreset = tok.Preset
		if strings.HasPrefix(path, "/api/mcp") {
			source = "mcp"
		} else if clientHeader != "" || strings.HasPrefix(ua, "gopod-cli") {
			source = "cli"
		}
	} else {
		meta.ActorType = "user"
		meta.AuthMethod = "session"
	}
	if user != nil {
		meta.UserID = user.ID
		meta.Email = user.Email
		meta.Name = user.Name
		meta.Role = string(user.Role)
	}
	if clientHeader != "" {
		meta.ClientLabel = sanitizeAuditText(clientHeader, 160)
	} else {
		meta.ClientLabel = sanitizeAuditText(strings.TrimSpace(r.UserAgent()), 160)
	}
	if meta.ClientLabel != "" {
		if i := strings.LastIndex(meta.ClientLabel, " "); i > 0 && !strings.Contains(meta.ClientLabel, "Mozilla/") {
			meta.ClientName = strings.TrimSpace(meta.ClientLabel[:i])
			meta.ClientVersion = strings.TrimSpace(meta.ClientLabel[i+1:])
		} else {
			meta.ClientName = meta.ClientLabel
		}
	}
	meta.Source = source
	return r.WithContext(requestmeta.With(r.Context(), meta))
}

func sanitizeAuditText(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	if len(s) > max {
		return s[:max]
	}
	return s
}
