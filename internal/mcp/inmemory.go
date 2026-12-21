package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
)

type staticTokenAuth struct {
	token     []byte
	principal Principal
}

func (a *staticTokenAuth) Authenticate(_ context.Context, rawToken string) (Principal, error) {
	if subtle.ConstantTimeCompare([]byte(rawToken), a.token) != 1 {
		return Principal{}, DefaultToolError(CodeUnauthenticated, "invalid token")
	}
	return a.principal, nil
}

// InMemoryClient invokes the MCP Server handler in-process without opening a
// network socket. Every call passes through the identical HTTP middleware,
// bearer authentication, rate limiter, JSON-RPC 2.0 dispatch, schema validation,
// and output hygiene path as remote /mcp requests.
type InMemoryClient struct {
	server *Server
	token  string
	nextID atomic.Int64
}

// NewInMemoryClient builds an in-process MCP client bound to principal and svc.
// Options passed via opts configure the underlying Server (e.g. WithLogger,
// WithResourceReader, WithRateLimit). An ephemeral random token and dedicated
// Authenticator are always injected so requests execute the full auth path.
func NewInMemoryClient(principal Principal, svc CommerceService, opts ...Option) *InMemoryClient {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic("mcp: failed to generate ephemeral token: " + err.Error())
	}
	token := "twg_inm_" + hex.EncodeToString(raw)

	allOpts := make([]Option, 0, len(opts)+1)
	allOpts = append(allOpts, opts...)
	allOpts = append(allOpts, WithAuthenticator(&staticTokenAuth{
		token:     []byte(token),
		principal: principal,
	}))

	return &InMemoryClient{
		server: NewServer(svc, allOpts...),
		token:  token,
	}
}

// Server exposes the underlying Server handler for inspection in tests.
func (c *InMemoryClient) Server() *Server { return c.server }

// Initialize performs the MCP initialize handshake.
func (c *InMemoryClient) Initialize(ctx context.Context) (json.RawMessage, error) {
	return c.call(ctx, "initialize", map[string]any{
		"protocolVersion": DefaultProtocolVersion,
		"clientInfo":      map[string]any{"name": "twiggy-inmemory-client", "version": "0.1.0"},
	})
}

// Ping checks handler liveness.
func (c *InMemoryClient) Ping(ctx context.Context) error {
	_, err := c.call(ctx, "ping", nil)
	return err
}

// ListTools calls tools/list and returns the registered tool definitions.
func (c *InMemoryClient) ListTools(ctx context.Context) ([]ToolDefinition, error) {
	raw, err := c.call(ctx, "tools/list", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []ToolDefinition `json:"tools"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Tools, nil
}

// CallTool invokes tools/call with the given name and arguments through the
// full validation, scope, and output-hygiene pipeline.
func (c *InMemoryClient) CallTool(ctx context.Context, name string, args any) (CallToolResult, error) {
	params := map[string]any{
		"name":      name,
		"arguments": args,
	}
	raw, err := c.call(ctx, "tools/call", params)
	if err != nil {
		return CallToolResult{}, err
	}
	var res CallToolResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return CallToolResult{}, err
	}
	return res, nil
}

// ListResources calls resources/list.
func (c *InMemoryClient) ListResources(ctx context.Context) ([]ResourceDescriptor, error) {
	raw, err := c.call(ctx, "resources/list", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Resources []ResourceDescriptor `json:"resources"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Resources, nil
}

// ReadResource calls resources/read for the specified URI.
func (c *InMemoryClient) ReadResource(ctx context.Context, uri string) ([]ResourceContent, error) {
	raw, err := c.call(ctx, "resources/read", map[string]any{"uri": uri})
	if err != nil {
		return nil, err
	}
	var out struct {
		Contents []ResourceContent `json:"contents"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Contents, nil
}

// ListPrompts calls prompts/list.
func (c *InMemoryClient) ListPrompts(ctx context.Context) ([]PromptDescriptor, error) {
	raw, err := c.call(ctx, "prompts/list", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Prompts []PromptDescriptor `json:"prompts"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Prompts, nil
}

// GetPrompt calls prompts/get for the specified prompt name and optional arguments.
func (c *InMemoryClient) GetPrompt(ctx context.Context, name string, args map[string]string) (PromptResult, error) {
	raw, err := c.call(ctx, "prompts/get", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return PromptResult{}, err
	}
	var res PromptResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return PromptResult{}, err
	}
	return res, nil
}

// RawRPC executes an arbitrary JSON-RPC payload through the HTTP handler and
// returns the HTTP status code and raw response body.
func (c *InMemoryClient) RawRPC(ctx context.Context, payload []byte) (int, []byte) {
	req := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", bytes.NewReader(payload))
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	rec := httptest.NewRecorder()
	c.server.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// RPCError reports a JSON-RPC protocol-level error returned by the server.
type RPCError struct {
	HTTPStatus int
	Code       int
	Message    string
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("mcp rpc error %d (http %d): %s", e.Code, e.HTTPStatus, e.Message)
}

func (c *InMemoryClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	reqBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		reqBody["params"] = params
	}
	encoded, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	status, body := c.RawRPC(ctx, encoded)
	var resp struct {
		JSONRPC string          `json:"jsonrpc"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("mcp: decode response (http %d): %w", status, err)
	}
	if resp.Error != nil {
		return nil, &RPCError{HTTPStatus: status, Code: resp.Error.Code, Message: resp.Error.Message}
	}
	if status < 200 || status >= 300 {
		return nil, errors.New("mcp: unexpected http status " + http.StatusText(status))
	}
	return resp.Result, nil
}
