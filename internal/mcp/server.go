package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultProtocolVersion = "2025-03-26"
	DefaultMaxBodyBytes    = 1 << 20 // 1 MiB
	DefaultRateLimitReqs   = 120
	DefaultRateLimitWindow = time.Minute
	DefaultServerName      = "twiggy-genie-mcp"
	DefaultServerVersion   = "0.1.0"

	// Standard JSON-RPC 2.0 and MCP error codes.
	rpcErrParseError       = -32700
	rpcErrInvalidRequest   = -32600
	rpcErrMethodNotFound   = -32601
	rpcErrInvalidParams    = -32602
	rpcErrInternal         = -32603
	rpcErrResourceNotFound = -32002
	rpcErrRateLimited      = -32029
)

var supportedProtocolVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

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

// Server serves the Twiggy Genie MCP protocol over Streamable HTTP.
type Server struct {
	svc              CommerceService
	auth             Authenticator
	resources        ResourceReader
	allowedOrigins   map[string]bool
	allowedHostExact map[string]bool
	allowedHostNames map[string]bool
	logger           *slog.Logger
	limiter          *tokenRateLimiter
	maxBodyBytes     int64
	serverName       string
	serverVersion    string
	tools            []registeredTool
	toolsByName      map[string]registeredTool
}

// NewServer constructs a stateless Streamable HTTP MCP server mounted at /mcp.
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
	return s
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

// ServeHTTP enforces method, Host/Origin (SEC-12), Bearer auth (SEC-03),
// per-token rate limiting, body size cap, panic recovery, and JSON-RPC 2.0 dispatch.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	defer func() {
		if rec := recover(); rec != nil {
			s.logger.Error("mcp_panic", "outcome", "panic")
			writeRPCErrorHTTP(w, http.StatusInternalServerError, nil, rpcErrInternal, "internal server error")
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
		if norm == "" || !s.allowedOrigins[norm] {
			s.logger.Warn("mcp_request_rejected", "outcome", "forbidden_origin")
			writeHTTPJSONError(w, http.StatusForbidden, CodeForbidden, "Origin header not allowed")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
	}

	switch r.Method {
	case http.MethodOptions:
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Methods", "POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Session-Id, MCP-Protocol-Version")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPost:
		// Continue below.
	default:
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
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
		writeRPCErrorHTTP(w, http.StatusTooManyRequests, nil, rpcErrRateLimited, "rate limit exceeded")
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

	// Request body size cap (SEC-15).
	limitedReader := http.MaxBytesReader(w, r.Body, s.maxBodyBytes)
	defer limitedReader.Close()
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeHTTPJSONError(w, http.StatusRequestEntityTooLarge, CodeValidationError, "request body too large")
			return
		}
		writeRPCErrorHTTP(w, http.StatusBadRequest, nil, rpcErrParseError, "failed to read request body")
		return
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		writeRPCErrorHTTP(w, http.StatusBadRequest, nil, rpcErrInvalidRequest, "empty request body")
		return
	}

	ctx := WithPrincipal(r.Context(), principal)

	if body[0] == '[' {
		s.handleBatch(ctx, w, principal, body)
		return
	}

	resp, hasResp := s.handleSingle(ctx, principal, body)
	if !hasResp {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) writeUnauthorized(w http.ResponseWriter, reason string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="twiggy-mcp"`)
	s.logger.Warn("mcp_unauthorized", "outcome", reason)
	writeHTTPJSONError(w, http.StatusUnauthorized, CodeUnauthenticated, "Authentication required")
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

// --- JSON-RPC 2.0 wire types ---

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (s *Server) handleBatch(ctx context.Context, w http.ResponseWriter, p Principal, body []byte) {
	var rawItems []json.RawMessage
	if err := json.Unmarshal(body, &rawItems); err != nil {
		writeRPCErrorHTTP(w, http.StatusBadRequest, nil, rpcErrParseError, "invalid JSON batch")
		return
	}
	if len(rawItems) == 0 {
		writeRPCErrorHTTP(w, http.StatusBadRequest, nil, rpcErrInvalidRequest, "empty batch")
		return
	}
	responses := make([]rpcResponse, 0, len(rawItems))
	for _, item := range rawItems {
		if resp, ok := s.handleSingle(ctx, p, item); ok {
			responses = append(responses, resp)
		}
	}
	if len(responses) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, responses)
}

func (s *Server) handleSingle(ctx context.Context, p Principal, raw []byte) (rpcResponse, bool) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: rpcErrParseError, Message: "parse error"},
		}, true
	}

	isNotification := len(bytes.TrimSpace(req.ID)) == 0
	id := req.ID
	if isNotification {
		id = json.RawMessage("null")
	}

	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &rpcError{Code: rpcErrInvalidRequest, Message: "invalid JSON-RPC 2.0 request"},
		}, true
	}

	if isNotification || strings.HasPrefix(req.Method, "notifications/") {
		s.logger.Info("mcp_notification",
			"method", req.Method,
			"user_id", p.UserID,
			"principal_kind", string(p.Kind),
			"outcome", "accepted",
		)
		return rpcResponse{}, false
	}

	start := time.Now()
	result, rpcErr := s.dispatch(ctx, p, req.Method, req.Params)
	if rpcErr != nil {
		s.logger.Warn("mcp_rpc_error",
			"method", req.Method,
			"user_id", p.UserID,
			"principal_kind", string(p.Kind),
			"outcome", "rpc_error",
			"rpc_code", rpcErr.Code,
			"latency_ms", time.Since(start).Milliseconds(),
		)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   rpcErr,
		}, true
	}
	return rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
	}, true
}

func (s *Server) dispatch(ctx context.Context, p Principal, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		return s.handleInitialize(params)
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.Tools()}, nil
	case "tools/call":
		return s.handleToolsCall(ctx, p, params)
	case "resources/list":
		return map[string]any{"resources": listResources()}, nil
	case "resources/read":
		return s.handleResourcesRead(ctx, p, params)
	case "prompts/list":
		return map[string]any{"prompts": listPrompts()}, nil
	case "prompts/get":
		return s.handlePromptsGet(params)
	default:
		return nil, &rpcError{Code: rpcErrMethodNotFound, Message: fmt.Sprintf("method not found: %s", method)}
	}
}

func (s *Server) handleInitialize(params json.RawMessage) (any, *rpcError) {
	var in struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(bytes.TrimSpace(params)) > 0 {
		_ = json.Unmarshal(params, &in)
	}
	ver := DefaultProtocolVersion
	if supportedProtocolVersions[in.ProtocolVersion] {
		ver = in.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": ver,
		"capabilities": map[string]any{
			"tools":     map[string]any{"listChanged": false},
			"resources": map[string]any{"listChanged": false},
			"prompts":   map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    s.serverName,
			"version": s.serverVersion,
		},
	}, nil
}

func (s *Server) handleToolsCall(ctx context.Context, p Principal, params json.RawMessage) (any, *rpcError) {
	var in struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(bytes.TrimSpace(params)) == 0 {
		return nil, &rpcError{Code: rpcErrInvalidParams, Message: "missing tools/call params"}
	}
	if err := json.Unmarshal(params, &in); err != nil {
		return nil, &rpcError{Code: rpcErrInvalidParams, Message: "invalid tools/call params"}
	}
	name := strings.TrimSpace(in.Name)
	tool, ok := s.toolsByName[name]
	if !ok {
		return nil, &rpcError{Code: rpcErrInvalidParams, Message: fmt.Sprintf("unknown tool: %s", name)}
	}

	start := time.Now()
	if !p.HasScope(tool.requiredScope) {
		te := DefaultToolError(CodeForbidden, fmt.Sprintf("missing required scope: %s", tool.requiredScope))
		s.logToolCall(p, name, "error", string(te.Code), start)
		return toolErrorResult(te), nil
	}
	if s.svc == nil {
		te := DefaultToolError(CodeInternal, "")
		s.logToolCall(p, name, "error", string(te.Code), start)
		return toolErrorResult(te), nil
	}

	structured, summary, err := tool.invoke(ctx, s.svc, p, in.Arguments)
	if err != nil {
		te := MapError(err)
		s.logToolCall(p, name, "error", string(te.Code), start)
		return toolErrorResult(te), nil
	}
	s.logToolCall(p, name, "ok", "", start)
	return CallToolResult{
		Content:           []ContentBlock{{Type: "text", Text: summary}},
		StructuredContent: structured,
		IsError:           false,
	}, nil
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

func toolErrorResult(te ToolError) CallToolResult {
	text := fmt.Sprintf("%s: %s. %s", te.Code, te.Message, te.Suggestion)
	return CallToolResult{
		Content:           []ContentBlock{{Type: "text", Text: text}},
		StructuredContent: te,
		IsError:           true,
	}
}

func (s *Server) handleResourcesRead(ctx context.Context, p Principal, params json.RawMessage) (any, *rpcError) {
	var in struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.URI) == "" {
		return nil, &rpcError{Code: rpcErrInvalidParams, Message: "uri is required"}
	}
	start := time.Now()
	contents, rpcErr := s.readResource(ctx, p, strings.TrimSpace(in.URI))
	if rpcErr != nil {
		s.logger.Warn("mcp_resource_read",
			"uri", in.URI,
			"user_id", p.UserID,
			"principal_kind", string(p.Kind),
			"outcome", "error",
			"latency_ms", time.Since(start).Milliseconds(),
		)
		return nil, rpcErr
	}
	s.logger.Info("mcp_resource_read",
		"uri", in.URI,
		"user_id", p.UserID,
		"principal_kind", string(p.Kind),
		"outcome", "ok",
		"latency_ms", time.Since(start).Milliseconds(),
	)
	return map[string]any{"contents": contents}, nil
}

func (s *Server) handlePromptsGet(params json.RawMessage) (any, *rpcError) {
	var in struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.Name) == "" {
		return nil, &rpcError{Code: rpcErrInvalidParams, Message: "name is required"}
	}
	res, rpcErr := getPrompt(strings.TrimSpace(in.Name), in.Arguments)
	if rpcErr != nil {
		return nil, rpcErr
	}
	return res, nil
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

func writeRPCErrorHTTP(w http.ResponseWriter, status int, id json.RawMessage, code int, message string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	writeJSON(w, status, rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: message},
	})
}
