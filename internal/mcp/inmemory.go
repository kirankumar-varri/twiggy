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
	"runtime"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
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

// InMemoryClient invokes the MCP Server in-process over the official Go MCP SDK
// in-memory transport (mcp.NewInMemoryTransports()) without opening a network socket.
// Calls pass through authentication, per-token rate limiting, scope enforcement,
// strict schema validation, output hygiene, and structured logging.
type InMemoryClient struct {
	server *Server
	token  string

	connectMu     sync.Mutex
	clientSession *sdkmcp.ClientSession
	serverSession *sdkmcp.ServerSession
	cancel        context.CancelFunc
	closed        bool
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

	srv := NewServer(svc, allOpts...)

	// Enforce the per-token rate limiter on in-memory SDK calls as well.
	srv.sdkServer.AddReceivingMiddleware(func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			if allowed, _ := srv.limiter.allow(token); !allowed {
				return nil, &jsonrpc.Error{Code: -32029, Message: "rate limit exceeded"}
			}
			return next(ctx, method, req)
		}
	})

	c := &InMemoryClient{
		server: srv,
		token:  token,
	}
	runtime.SetFinalizer(c, func(cl *InMemoryClient) {
		_ = cl.Close()
	})
	return c
}

// Server exposes the underlying Server handler for inspection in tests.
func (c *InMemoryClient) Server() *Server { return c.server }

// Close tears down the underlying in-memory SDK client and server sessions.
func (c *InMemoryClient) Close() error {
	c.connectMu.Lock()
	if c.closed {
		c.connectMu.Unlock()
		return nil
	}
	c.closed = true
	cs := c.clientSession
	ss := c.serverSession
	cancel := c.cancel
	c.clientSession = nil
	c.serverSession = nil
	c.cancel = nil
	c.connectMu.Unlock()

	if cancel != nil {
		cancel()
	}
	var err error
	if cs != nil {
		err = cs.Close()
	}
	if ss != nil {
		if serr := ss.Close(); serr != nil && err == nil {
			err = serr
		}
	}
	return err
}

func (c *InMemoryClient) ensureSession(ctx context.Context) (*sdkmcp.ClientSession, error) {
	c.connectMu.Lock()
	defer c.connectMu.Unlock()
	if c.closed {
		return nil, errors.New("mcp: in-memory client closed")
	}
	if c.clientSession != nil {
		return c.clientSession, nil
	}

	if c.server.auth == nil {
		return nil, DefaultToolError(CodeUnauthenticated, "missing authenticator")
	}
	principal, err := c.server.auth.Authenticate(ctx, c.token)
	if err != nil || principal.UserID == "" {
		return nil, DefaultToolError(CodeUnauthenticated, "invalid token")
	}

	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	sessionCtx, cancel := context.WithCancel(WithPrincipal(context.Background(), principal))

	ss, err := c.server.sdkServer.Connect(sessionCtx, serverTransport, nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("mcp: server in-memory connect: %w", err)
	}

	sdkClient := sdkmcp.NewClient(&sdkmcp.Implementation{
		Name:    "twiggy-inmemory-client",
		Version: DefaultServerVersion,
	}, nil)

	cs, err := sdkClient.Connect(ctx, clientTransport, &sdkmcp.ClientSessionOptions{
		ProtocolVersion: DefaultProtocolVersion,
	})
	if err != nil {
		cancel()
		_ = ss.Close()
		return nil, fmt.Errorf("mcp: client in-memory connect: %w", err)
	}

	c.clientSession = cs
	c.serverSession = ss
	c.cancel = cancel
	return cs, nil
}

// Initialize performs the MCP session handshake over NewInMemoryTransports().
func (c *InMemoryClient) Initialize(ctx context.Context) (json.RawMessage, error) {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return nil, mapSDKError(err)
	}
	initRes := cs.InitializeResult()
	if initRes == nil {
		return json.RawMessage(`{}`), nil
	}
	raw, err := json.Marshal(initRes)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// Ping checks session liveness.
func (c *InMemoryClient) Ping(ctx context.Context) error {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return mapSDKError(err)
	}
	return mapSDKError(cs.Ping(ctx, nil))
}

// ListTools calls tools/list and returns the registered tool definitions.
func (c *InMemoryClient) ListTools(ctx context.Context) ([]ToolDefinition, error) {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return nil, mapSDKError(err)
	}
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		return nil, mapSDKError(err)
	}
	out := make([]ToolDefinition, 0, len(res.Tools))
	for _, t := range res.Tools {
		inSchema, _ := toSchemaMap(t.InputSchema)
		outSchema, _ := toSchemaMap(t.OutputSchema)
		var ann ToolAnnotations
		if t.Annotations != nil {
			ann.ReadOnlyHint = t.Annotations.ReadOnlyHint
			if t.Annotations.DestructiveHint != nil {
				ann.DestructiveHint = *t.Annotations.DestructiveHint
			}
			ann.IdempotentHint = t.Annotations.IdempotentHint
		}
		out = append(out, ToolDefinition{
			Name:         t.Name,
			Description:  t.Description,
			InputSchema:  inSchema,
			OutputSchema: outSchema,
			Annotations:  ann,
		})
	}
	return out, nil
}

// CallTool invokes tools/call with the given name and arguments through the
// full validation, scope, and output-hygiene pipeline.
func (c *InMemoryClient) CallTool(ctx context.Context, name string, args any) (CallToolResult, error) {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return CallToolResult{}, mapSDKError(err)
	}
	params := &sdkmcp.CallToolParams{
		Name:      name,
		Arguments: args,
	}
	if args == nil {
		params.Arguments = map[string]any{}
	}
	res, err := cs.CallTool(ctx, params)
	if err != nil {
		return CallToolResult{}, mapSDKError(err)
	}
	blocks := make([]ContentBlock, 0, len(res.Content))
	for _, item := range res.Content {
		if tc, ok := item.(*sdkmcp.TextContent); ok {
			blocks = append(blocks, ContentBlock{Type: "text", Text: tc.Text})
		}
	}
	return CallToolResult{
		Content:           blocks,
		StructuredContent: res.StructuredContent,
		IsError:           res.IsError,
	}, nil
}

// ListResources calls resources/list.
func (c *InMemoryClient) ListResources(ctx context.Context) ([]ResourceDescriptor, error) {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return nil, mapSDKError(err)
	}
	res, err := cs.ListResources(ctx, nil)
	if err != nil {
		return nil, mapSDKError(err)
	}
	out := make([]ResourceDescriptor, 0, len(res.Resources))
	for _, r := range res.Resources {
		out = append(out, ResourceDescriptor{
			URI:         r.URI,
			Name:        r.Name,
			Description: r.Description,
			MimeType:    r.MIMEType,
		})
	}
	return out, nil
}

// ReadResource calls resources/read for the specified URI.
func (c *InMemoryClient) ReadResource(ctx context.Context, uri string) ([]ResourceContent, error) {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return nil, mapSDKError(err)
	}
	res, err := cs.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: uri})
	if err != nil {
		return nil, mapSDKError(err)
	}
	out := make([]ResourceContent, 0, len(res.Contents))
	for _, rc := range res.Contents {
		out = append(out, ResourceContent{
			URI:      rc.URI,
			MimeType: rc.MIMEType,
			Text:     rc.Text,
		})
	}
	return out, nil
}

// ListPrompts calls prompts/list.
func (c *InMemoryClient) ListPrompts(ctx context.Context) ([]PromptDescriptor, error) {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return nil, mapSDKError(err)
	}
	res, err := cs.ListPrompts(ctx, nil)
	if err != nil {
		return nil, mapSDKError(err)
	}
	out := make([]PromptDescriptor, 0, len(res.Prompts))
	for _, p := range res.Prompts {
		args := make([]PromptArgument, 0, len(p.Arguments))
		for _, a := range p.Arguments {
			args = append(args, PromptArgument{
				Name:        a.Name,
				Description: a.Description,
				Required:    a.Required,
			})
		}
		out = append(out, PromptDescriptor{
			Name:        p.Name,
			Description: p.Description,
			Arguments:   args,
		})
	}
	return out, nil
}

// GetPrompt calls prompts/get for the specified prompt name and optional arguments.
func (c *InMemoryClient) GetPrompt(ctx context.Context, name string, args map[string]string) (PromptResult, error) {
	cs, err := c.ensureSession(ctx)
	if err != nil {
		return PromptResult{}, mapSDKError(err)
	}
	res, err := cs.GetPrompt(ctx, &sdkmcp.GetPromptParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		return PromptResult{}, mapSDKError(err)
	}
	msgs := make([]PromptMessage, 0, len(res.Messages))
	for _, m := range res.Messages {
		text := ""
		if tc, ok := m.Content.(*sdkmcp.TextContent); ok {
			text = tc.Text
		}
		msgs = append(msgs, PromptMessage{
			Role:    string(m.Role),
			Content: ContentBlock{Type: "text", Text: text},
		})
	}
	return PromptResult{
		Description: res.Description,
		Messages:    msgs,
	}, nil
}

// RawRPC executes an arbitrary JSON-RPC payload through the HTTP handler
// (including auth, Host/Origin, rate limiting, body limit, and StreamableHTTPHandler)
// and returns the HTTP status code and raw response body.
func (c *InMemoryClient) RawRPC(ctx context.Context, payload []byte) (int, []byte) {
	req := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", bytes.NewReader(payload))
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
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

func mapSDKError(err error) error {
	if err == nil {
		return nil
	}
	var wireErr *jsonrpc.Error
	if errors.As(err, &wireErr) {
		return &RPCError{
			Code:    int(wireErr.Code),
			Message: wireErr.Message,
		}
	}
	return err
}

func toSchemaMap(v any) (map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	if m, ok := v.(map[string]any); ok {
		return m, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
