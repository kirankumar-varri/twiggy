package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	DefaultProtocolVersion = "2025-03-26"
	DefaultMaxBodyBytes    = 1 << 20 // 1 MiB
	DefaultRateLimitReqs   = 120
	DefaultRateLimitWindow = time.Minute
	DefaultServerName      = "twiggy-genie-mcp"
	DefaultServerVersion   = "0.1.0"
)

// Option configures a Server instance.
type Option func(*Server)

// WithAuthenticator configures the bearer token authenticator.
func WithAuthenticator(auth Authenticator) Option {
	return func(s *Server) { s.auth = auth }
}

// WithResourceReader configures the optional reader for twiggy:// resources.
func WithResourceReader(r ResourceReader) Option {
	return func(s *Server) { s.resources = r }
}

// WithAllowedOrigins sets the exact browser Origin allowlist (SEC-12).
// Requests without an Origin header (CLI/SDK MCP clients) are permitted;
// requests with an Origin header must match one of these origins exactly.
func WithAllowedOrigins(origins []string) Option {
	return func(s *Server) {
		m := make(map[string]bool, len(origins))
		for _, o := range origins {
			if norm := normalizeOrigin(o); norm != "" {
				m[norm] = true
			}
		}
		s.allowedOrigins = m
	}
}

// WithAllowedHosts sets the allowed Host header values (SEC-12).
// Entries without a port match any port on that hostname (case-insensitive).
// Defaults to localhost, 127.0.0.1, and ::1.
func WithAllowedHosts(hosts []string) Option {
	return func(s *Server) {
		exact := make(map[string]bool)
		names := make(map[string]bool)
		for _, h := range hosts {
			h = strings.ToLower(strings.TrimSpace(h))
			if h == "" {
				continue
			}
			if _, _, err := net.SplitHostPort(h); err == nil {
				exact[h] = true
			} else {
				names[strings.Trim(h, "[]")] = true
			}
		}
		s.allowedHostExact = exact
		s.allowedHostNames = names
	}
}

// WithLogger configures the structured slog logger.
// Logs contain only tool name, user ID, outcome, error code, and latency.
func WithLogger(l *slog.Logger) Option {
	return func(s *Server) {
		if l != nil {
			s.logger = l
		}
	}
}

// WithRateLimit configures the per-token rate limit (0 disables rate limiting).
func WithRateLimit(requests int, window time.Duration) Option {
	return func(s *Server) {
		s.limiter = newTokenRateLimiter(requests, window)
	}
}

// WithMaxBodyBytes configures the maximum accepted HTTP request body size.
func WithMaxBodyBytes(n int64) Option {
	return func(s *Server) {
		if n > 0 {
			s.maxBodyBytes = n
		}
	}
}

// WithServerInfo overrides the MCP server name and version reported in initialize.
func WithServerInfo(name, version string) Option {
	return func(s *Server) {
		if strings.TrimSpace(name) != "" {
			s.serverName = name
		}
		if strings.TrimSpace(version) != "" {
			s.serverVersion = version
		}
	}
}

// WithResourceMetadataURL sets the RFC 9728 resource_metadata URL included in 401 WWW-Authenticate headers.
// When empty (default), the 401 WWW-Authenticate header remains bare `Bearer realm="twiggy-mcp"`.
func WithResourceMetadataURL(url string) Option {
	return func(s *Server) {
		s.resourceMetadataURL = strings.TrimSpace(url)
	}
}

// Server serves the Twiggy Genie MCP protocol over stateless Streamable HTTP
// using the official github.com/modelcontextprotocol/go-sdk/mcp server.
type Server struct {
	svc                 CommerceService
	auth                Authenticator
	resources           ResourceReader
	allowedOrigins      map[string]bool
	allowedHostExact    map[string]bool
	allowedHostNames    map[string]bool
	logger              *slog.Logger
	limiter             *tokenRateLimiter
	maxBodyBytes        int64
	serverName          string
	serverVersion       string
	resourceMetadataURL string
	tools               []registeredTool
	toolsByName         map[string]registeredTool

	sdkServer   *sdkmcp.Server
	httpHandler *sdkmcp.StreamableHTTPHandler
}

// NewServer constructs a stateless Streamable HTTP MCP server backed by the
// official Go MCP SDK (github.com/modelcontextprotocol/go-sdk v1.9.1).
func NewServer(svc CommerceService, opts ...Option) *Server {
	tools, byName := buildToolRegistry()
	s := &Server{
		svc:              svc,
		allowedOrigins:   map[string]bool{},
		allowedHostExact: map[string]bool{},
		allowedHostNames: map[string]bool{
			"localhost": true,
			"127.0.0.1": true,
			"::1":       true,
		},
		logger:        slog.New(slog.NewJSONHandler(io.Discard, nil)),
		limiter:       newTokenRateLimiter(DefaultRateLimitReqs, DefaultRateLimitWindow),
		maxBodyBytes:  DefaultMaxBodyBytes,
		serverName:    DefaultServerName,
		serverVersion: DefaultServerVersion,
		tools:         tools,
		toolsByName:   byName,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}

	// Discard SDK-internal lifecycle logs so stateless per-request sessions do not
	// drown out structured tool/resource telemetry or risk unredacted metadata.
	discardLogger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	s.sdkServer = sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    s.serverName,
		Version: s.serverVersion,
	}, &sdkmcp.ServerOptions{
		Logger: discardLogger,
		Capabilities: &sdkmcp.ServerCapabilities{
			Tools:     &sdkmcp.ToolCapabilities{},
			Resources: &sdkmcp.ResourceCapabilities{},
			Prompts:   &sdkmcp.PromptCapabilities{},
		},
	})

	s.registerTools()
	s.registerResources()
	s.registerPrompts()

	s.httpHandler = sdkmcp.NewStreamableHTTPHandler(
		func(*http.Request) *sdkmcp.Server { return s.sdkServer },
		&sdkmcp.StreamableHTTPOptions{
			Stateless:                  true,
			JSONResponse:               true,
			MaxRequestBodyBytes:        s.maxBodyBytes,
			DisableLocalhostProtection: true, // Enforced strictly by isAllowedHost middleware (SEC-12).
			Logger:                     discardLogger,
		},
	)
	return s
}

func boolPtr(v bool) *bool { return &v }

func (s *Server) registerTools() {
	for _, rt := range s.tools {
		tool := rt
		s.sdkServer.AddTool(&sdkmcp.Tool{
			Name:         tool.def.Name,
			Description:  tool.def.Description,
			InputSchema:  tool.def.InputSchema,
			OutputSchema: tool.def.OutputSchema,
			Annotations: &sdkmcp.ToolAnnotations{
				ReadOnlyHint:    tool.def.Annotations.ReadOnlyHint,
				DestructiveHint: boolPtr(tool.def.Annotations.DestructiveHint),
				IdempotentHint:  tool.def.Annotations.IdempotentHint,
			},
		}, func(ctx context.Context, req *sdkmcp.CallToolRequest) (res *sdkmcp.CallToolResult, err error) {
			start := time.Now()
			p, ok := PrincipalFromContext(ctx)
			if !ok || strings.TrimSpace(p.UserID) == "" {
				te := DefaultToolError(CodeUnauthenticated, "")
				s.logger.Warn("mcp_tool_call",
					"tool", tool.def.Name,
					"outcome", "error",
					"error_code", string(te.Code),
					"latency_ms", time.Since(start).Milliseconds(),
				)
				return sdkToolErrorResult(te), nil
			}
			defer func() {
				if rec := recover(); rec != nil {
					s.logger.Error("mcp_panic",
						"tool", tool.def.Name,
						"user_id", p.UserID,
						"principal_kind", string(p.Kind),
						"outcome", "panic",
					)
					res = nil
					err = &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "internal server error"}
				}
			}()

			if !p.HasScope(tool.requiredScope) {
				te := DefaultToolError(CodeForbidden, fmt.Sprintf("missing required scope: %s", tool.requiredScope))
				s.logToolCall(p, tool.def.Name, "error", string(te.Code), start)
				return sdkToolErrorResult(te), nil
			}
			if s.svc == nil {
				te := DefaultToolError(CodeInternal, "")
				s.logToolCall(p, tool.def.Name, "error", string(te.Code), start)
				return sdkToolErrorResult(te), nil
			}

			var rawArgs json.RawMessage
			if req != nil && req.Params != nil {
				rawArgs = req.Params.Arguments
			}
			structured, summary, invokeErr := tool.invoke(ctx, s.svc, p, rawArgs)
			if invokeErr != nil {
				te := MapError(invokeErr)
				s.logToolCall(p, tool.def.Name, "error", string(te.Code), start)
				return sdkToolErrorResult(te), nil
			}
			s.logToolCall(p, tool.def.Name, "ok", "", start)
			return &sdkmcp.CallToolResult{
				Content:           []sdkmcp.Content{&sdkmcp.TextContent{Text: summary}},
				StructuredContent: structured,
				IsError:           false,
			}, nil
		})
	}
}

// Handler returns the http.Handler for mounting on a ServeMux (e.g. "/mcp").
func (s *Server) Handler() http.Handler { return s }

// Tools returns a copy of the registered tool definitions.
func (s *Server) Tools() []ToolDefinition {
	out := make([]ToolDefinition, len(s.tools))
	for i, t := range s.tools {
		out[i] = t.def
	}
	return out
}

// ServeHTTP enforces security headers, Host/Origin allowlists (SEC-12),
// stateless HTTP method checks, Bearer authentication (SEC-03), per-token rate
// limiting (SHA-256 keyed), zero token passthrough, body size cap (413), panic
// recovery, and delegates protocol dispatch to the official SDK StreamableHTTPHandler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	defer func() {
		if rec := recover(); rec != nil {
			s.logger.Error("mcp_panic", "outcome", "panic")
			writeRPCErrorHTTP(w, http.StatusInternalServerError, jsonrpc.CodeInternalError, "internal server error")
		}
	}()

	// Strict Host validation (SEC-12: DNS rebinding mitigation).
	if !s.isAllowedHost(r.Host) {
		s.logger.Warn("mcp_request_rejected", "outcome", "forbidden_host")
		writeHTTPJSONError(w, http.StatusForbidden, CodeForbidden, "Host header not allowed")
		return
	}

	// Strict Origin validation (SEC-12: CSRF / DNS rebinding mitigation).
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		norm := normalizeOrigin(origin)
		if !s.isAllowedOrigin(norm) {
			s.logger.Warn("mcp_request_rejected", "outcome", "forbidden_origin")
			writeHTTPJSONError(w, http.StatusForbidden, CodeForbidden, "Origin header not allowed")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, WWW-Authenticate")
	}

	switch r.Method {
	case http.MethodOptions:
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept, X-Request-Id, Mcp-Session-Id, MCP-Protocol-Version")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPost:
		// Continue below.
	default:
		// Stateless Streamable HTTP (go-sdk v1.9.1) permits POST only; GET/DELETE return 405.
		w.Header().Set("Allow", "POST")
		writeHTTPJSONError(w, http.StatusMethodNotAllowed, CodeValidationError, "Method not allowed")
		return
	}

	// Bearer authentication (SEC-03). Never log or forward raw tokens (SEC-13).
	rawToken, ok := extractBearerToken(r.Header.Get("Authorization"))
	if !ok || s.auth == nil {
		s.writeUnauthorized(w, "missing_token")
		return
	}
	principal, err := s.auth.Authenticate(r.Context(), rawToken)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		s.writeUnauthorized(w, "invalid_token")
		return
	}

	// Per-token rate limit (keyed strictly by SHA-256 digest of token).
	if allowed, retryAfter := s.limiter.allow(rawToken); !allowed {
		secs := int(retryAfter.Seconds()) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		s.logger.Warn("mcp_rate_limited",
			"user_id", principal.UserID,
			"principal_kind", string(principal.Kind),
			"outcome", "rate_limited",
		)
		writeRPCErrorHTTP(w, http.StatusTooManyRequests, -32029, "rate limit exceeded")
		return
	}

	// Discard rawToken immediately after authentication and rate-limit check.
	rawToken = ""

	// Verify Content-Type if supplied.
	if ct := strings.TrimSpace(r.Header.Get("Content-Type")); ct != "" {
		mediaType, _, parseErr := mime.ParseMediaType(ct)
		if parseErr != nil || mediaType != "application/json" {
			writeHTTPJSONError(w, http.StatusUnsupportedMediaType, CodeValidationError, "Content-Type must be application/json")
			return
		}
	}

	// Clone request without Authorization header so credentials cannot leak into SDK layers.
	req := r.Clone(WithPrincipal(r.Context(), principal))
	req.Header.Del("Authorization")
	if req.Body != nil && s.maxBodyBytes > 0 {
		req.Body = http.MaxBytesReader(w, req.Body, s.maxBodyBytes)
	}

	s.httpHandler.ServeHTTP(w, req)
}

func (s *Server) writeUnauthorized(w http.ResponseWriter, reason string) {
	hdr := `Bearer realm="twiggy-mcp"`
	if s.resourceMetadataURL != "" {
		hdr = fmt.Sprintf(`Bearer realm="twiggy-mcp", resource_metadata="%s"`, s.resourceMetadataURL)
	}
	w.Header().Set("WWW-Authenticate", hdr)
	s.logger.Warn("mcp_unauthorized", "outcome", reason)
	writeHTTPJSONError(w, http.StatusUnauthorized, CodeUnauthenticated, "Authentication required")
}

var mcpExpoOriginRE = regexp.MustCompile(`^https://[a-z0-9-]+(\.[a-z0-9-]+)*\.expo\.app$`)

func (s *Server) isAllowedOrigin(norm string) bool {
	if norm == "" {
		return false
	}
	if s.allowedOrigins[norm] {
		return true
	}
	return mcpExpoOriginRE.MatchString(norm)
}

func (s *Server) isAllowedHost(hostHeader string) bool {
	h := strings.ToLower(strings.TrimSpace(hostHeader))
	if h == "" {
		return false
	}
	if s.allowedHostExact[h] {
		return true
	}
	name := h
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		name = parsedHost
	}
	name = strings.Trim(name, "[]")
	return s.allowedHostNames[name]
}

func normalizeOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.EqualFold(raw, "null") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if u.Host == "" || u.User != nil {
		return ""
	}
	if u.Path != "" && u.Path != "/" {
		return ""
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return scheme + "://" + strings.ToLower(u.Host)
}

func extractBearerToken(header string) (string, bool) {
	if header == "" {
		return "", false
	}
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}

func (s *Server) logToolCall(p Principal, toolName, outcome, errCode string, start time.Time) {
	attrs := []any{
		"tool", toolName,
		"user_id", p.UserID,
		"principal_kind", string(p.Kind),
		"outcome", outcome,
		"latency_ms", time.Since(start).Milliseconds(),
	}
	if errCode != "" {
		attrs = append(attrs, "error_code", errCode)
	}
	s.logger.Info("mcp_tool_call", attrs...)
}

func sdkToolErrorResult(te ToolError) *sdkmcp.CallToolResult {
	text := fmt.Sprintf("%s: %s. %s", te.Code, te.Message, te.Suggestion)
	return &sdkmcp.CallToolResult{
		Content:           []sdkmcp.Content{&sdkmcp.TextContent{Text: text}},
		StructuredContent: te,
		IsError:           true,
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeHTTPJSONError(w http.ResponseWriter, status int, code ErrorCode, message string) {
	writeJSON(w, status, map[string]any{
		"error": DefaultToolError(code, message),
	})
}

func writeRPCErrorHTTP(w http.ResponseWriter, status int, code int64, message string) {
	writeJSON(w, status, map[string]any{
		"jsonrpc": "2.0",
		"id":      nil,
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}
