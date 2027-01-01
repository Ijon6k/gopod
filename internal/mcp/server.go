package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ijon6k/gopod/internal/actions"
	"github.com/ijon6k/gopod/internal/auth"
	"github.com/ijon6k/gopod/internal/requestmeta"
	"github.com/ijon6k/gopod/pkg/httputil"
)

const (
	defaultRateLimit   = 120
	defaultRateWindow  = time.Minute
	maxMCPRequestBytes = 2 << 20
)

type rateBucket struct {
	count int
	reset time.Time
}

type rateLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	items  map[string]*rateBucket
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		limit:  limit,
		window: window,
		items:  make(map[string]*rateBucket),
	}
}

func (rl *rateLimiter) allow(key string) bool {
	if rl == nil || rl.limit <= 0 {
		return true
	}
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()
	b, ok := rl.items[key]
	if !ok || now.After(b.reset) {
		rl.items[key] = &rateBucket{count: 1, reset: now.Add(rl.window)}
		// Opportunistic sweep when map grows large.
		if len(rl.items) > 1024 {
			for k, v := range rl.items {
				if now.After(v.reset) {
					delete(rl.items, k)
				}
			}
		}
		return true
	}
	if b.count >= rl.limit {
		return false
	}
	b.count++
	return true
}

type clientInfoContextKey struct{}

// Handler serves the GOPOD MCP Streamable HTTP endpoint (POST /api/mcp).
// Authentication strictly requires a valid scoped Bearer API token (gp_...).
type Handler struct {
	registry    *actions.Registry
	authService *auth.Service
	version     string
	limiter     *rateLimiter
	stream      http.Handler
}

// NewHandler creates a new MCP Streamable HTTP handler backed by registry.
func NewHandler(registry *actions.Registry, authService *auth.Service, version string) *Handler {
	if strings.TrimSpace(version) == "" {
		version = "dev"
	}
	h := &Handler{
		registry:    registry,
		authService: authService,
		version:     version,
		limiter:     newRateLimiter(defaultRateLimit, defaultRateWindow),
	}
	h.stream = mcp.NewStreamableHTTPHandler(h.buildServerForRequest, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: true, // Auth is strictly Bearer API token; reverse proxies forward external Host headers to 127.0.0.1.
		MaxRequestBodyBytes:        maxMCPRequestBytes,
	})
	return h
}

// RegisterRoutes mounts the single Streamable HTTP MCP endpoint.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/mcp", h.ServeHTTP)
	mux.HandleFunc("GET /api/mcp", h.handleMethodNotAllowed)
	mux.HandleFunc("DELETE /api/mcp", h.handleMethodNotAllowed)
}

func (h *Handler) handleMethodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	httputil.WriteError(w, http.StatusMethodNotAllowed, "Use HTTP POST on /api/mcp (stateless Streamable HTTP).")
}

// ServeHTTP authenticates the scoped Bearer token, rate-limits calls, records clientInfo on initialize,
// and dispatches to the MCP Streamable HTTP server with dynamically filtered tools.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawToken := auth.ExtractBearerToken(r)
	if !auth.IsAPITokenString(rawToken) {
		httputil.WriteError(w, http.StatusUnauthorized, "Scoped GOPOD API token (Authorization: Bearer gp_...) is required for MCP access.")
		return
	}
	tok, user, err := h.authService.ValidateAPIToken(r.Context(), rawToken)
	if err != nil || tok == nil || user == nil {
		httputil.WriteError(w, http.StatusUnauthorized, "Invalid, expired, or revoked API token.")
		return
	}

	ip := auth.ClientIP(r)
	if !h.limiter.allow(tok.ID) {
		httputil.WriteError(w, http.StatusTooManyRequests, "MCP rate limit exceeded. Please slow down.")
		return
	}

	// Capture clientInfo.name/version from initialize handshake without consuming the body.
	clientLabel := tok.LastClient
	var toolCallName string
	if r.Body != nil {
		bodyBytes, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMCPRequestBytes))
		if readErr != nil {
			httputil.WriteError(w, http.StatusRequestEntityTooLarge, "MCP request body exceeds limit.")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		if detected := extractInitializeClient(bodyBytes); detected != "" {
			clientLabel = detected
		}
		toolCallName = extractToolCallName(bodyBytes)
	}

	if clientLabel == "" {
		clientLabel = auth.SanitizeUserAgent(r.UserAgent())
	}

	h.authService.RecordAPITokenUsage(r.Context(), tok.ID, ip, clientLabel, toolCallName)

	r = auth.ApplyRequestMeta(r, user, tok)
	ctx := auth.WithAPIToken(auth.WithUser(r.Context(), user), tok)
	ctx = context.WithValue(ctx, clientInfoContextKey{}, clientLabel)
	ctx = requestmeta.WithClient(ctx, clientLabel)
	h.stream.ServeHTTP(w, r.WithContext(ctx))
}

func (h *Handler) buildServerForRequest(r *http.Request) *mcp.Server {
	user, okU := auth.UserFromContext(r.Context())
	tok, okT := auth.APITokenFromContext(r.Context())
	if !okU || !okT {
		return nil
	}
	clientLabel, _ := r.Context().Value(clientInfoContextKey{}).(string)
	baseMeta := requestmeta.From(r.Context())
	caller := actions.Caller{
		User:   user,
		Token:  tok,
		IP:     auth.ClientIP(r),
		Client: clientLabel,
		Source: "mcp",
	}

	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "gopod",
		Title:   "GOPOD Control Plane",
		Version: h.version,
	}, &mcp.ServerOptions{
		Instructions: "GOPOD rootless Podman PaaS control plane. Only tools allowed by the active API token scope are listed. Secret values are masked unless canRevealSecrets is explicitly enabled.",
	})

	for _, act := range h.registry.ListForCaller(caller) {
		action := act
		destructive := action.RiskLevel == actions.RiskDestructive
		readOnly := action.RiskLevel == actions.RiskRead
		tool := &mcp.Tool{
			Name:        action.Name,
			Description: action.Description,
			InputSchema: action.InputSchema,
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    readOnly,
				DestructiveHint: &destructive,
			},
		}
		srv.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var rawArgs json.RawMessage
			if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
				rawArgs = req.Params.Arguments
			} else {
				rawArgs = json.RawMessage("{}")
			}
			callClient := clientLabel
			if req != nil && req.Session != nil {
				if iparams := req.Session.InitializeParams(); iparams != nil && iparams.ClientInfo != nil && iparams.ClientInfo.Name != "" {
					callClient = formatClientInfo(iparams.ClientInfo.Name, iparams.ClientInfo.Version)
				}
			}
			callCaller := caller
			callCaller.Client = callClient

			toolCtx := requestmeta.With(ctx, baseMeta)
			toolCtx = requestmeta.WithClient(toolCtx, callClient)
			result, err := h.registry.Execute(toolCtx, callCaller, action.Name, rawArgs)
			if err != nil {
				if errors.Is(err, actions.ErrActionNotFound) {
					return nil, err
				}
				return &mcp.CallToolResult{
					IsError: true,
					Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
				}, nil
			}
			encoded, marshalErr := json.Marshal(compactMCPResult(result))
			if marshalErr != nil {
				//nolint:nilerr // MCP protocol returns tool errors inside CallToolResult
				return &mcp.CallToolResult{
					IsError: true,
					Content: []mcp.Content{&mcp.TextContent{Text: "failed to encode result: " + marshalErr.Error()}},
				}, nil
			}
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: string(encoded)}},
			}, nil
		})
	}

	return srv
}

type rpcEnvelope struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func extractInitializeClient(body []byte) string {
	var env rpcEnvelope
	if err := json.Unmarshal(body, &env); err != nil || env.Method != "initialize" {
		return ""
	}
	var params struct {
		ClientInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}
	if err := json.Unmarshal(env.Params, &params); err != nil {
		return ""
	}
	return formatClientInfo(params.ClientInfo.Name, params.ClientInfo.Version)
}

func extractToolCallName(body []byte) string {
	var env rpcEnvelope
	if err := json.Unmarshal(body, &env); err != nil || env.Method != "tools/call" {
		return ""
	}
	var params struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(env.Params, &params); err != nil {
		return ""
	}
	return strings.TrimSpace(params.Name)
}

func formatClientInfo(name, version string) string {
	name = strings.TrimSpace(name)
	version = strings.TrimSpace(version)
	if name == "" {
		return ""
	}
	if version != "" {
		return name + " " + version
	}
	return name
}
