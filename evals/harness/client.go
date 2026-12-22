package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// MaxFlakyRetries caps retries strictly for transient HTTP 429/5xx responses.
const MaxFlakyRetries = 3

// EvalTokenResponse matches POST /api/eval/token response from ADR 0003 D4.
type EvalTokenResponse struct {
	Token     string `json:"token"`
	UserID    string `json:"user_id"`
	ExpiresAt string `json:"expires_at"`
}

// DomainError matches the canonical MCP errorSchema shape.
type DomainError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
	Retryable  bool   `json:"retryable"`
}

// MCPCallResponse captures both JSON-RPC payload and HTTP transport metadata.
type MCPCallResponse struct {
	HTTPStatus      int
	WWWAuthenticate string
	IsError         bool
	Result          map[string]any
	DomainErr       *DomainError
	RawBody         []byte
}

// SSEToolCall captures a tool_call event emitted by POST /agent/stream.
type SSEToolCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}

// AgentTurnResponse summarizes events parsed from one POST /agent/stream turn.
type AgentTurnResponse struct {
	HTTPStatus       int
	Text             string
	ToolCalls        []SSEToolCall
	CartUpdated      bool
	ApprovalRequired bool
	ErrorCode        string
	ErrorMessage     string
	TokensIn         int64
	TokensOut        int64
	FlakyRetries     int
	EventsSeen       []string
}

// Client talks to /api/eval/token, /mcp (JSON-RPC HTTP), and /agent/stream (SSE).
type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	Backoff    time.Duration
	seq        atomic.Int64
}

// NewClient constructs a Client targeting baseURL.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 90 * time.Second}
	}
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		HTTPClient: httpClient,
		Backoff:    50 * time.Millisecond,
	}
}

// ProvisionEvalUser calls POST /api/eval/token to create an isolated kind=eval user.
func (c *Client) ProvisionEvalUser(ctx context.Context, profile EvalProfile) (*EvalTokenResponse, error) {
	payload := map[string]any{
		"diet":      profile.Diet,
		"allergens": profile.Allergens,
		"city":      profile.City,
	}
	if payload["allergens"] == nil {
		payload["allergens"] = []string{}
	}
	if profile.BudgetINR > 0 {
		payload["budget_inr"] = profile.BudgetINR
	} else if profile.BudgetPaise > 0 {
		payload["budget_inr"] = profile.BudgetPaise / 100
	}
	if profile.ApprovalMode != "" {
		payload["approval_mode"] = profile.ApprovalMode
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal eval token request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/eval/token", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("POST /api/eval/token: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read eval token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("POST /api/eval/token status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out EvalTokenResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode eval token response: %w", err)
	}
	if out.Token == "" {
		return nil, fmt.Errorf("POST /api/eval/token returned empty token")
	}
	return &out, nil
}

// CallMCPTool invokes a tool over /mcp using JSON-RPC 2.0 HTTP.
// Passing empty token omits Authorization; custom origin lets tests verify SEC-12.
func (c *Client) CallMCPTool(ctx context.Context, token, origin, tool string, args map[string]any) (*MCPCallResponse, error) {
	if args == nil {
		args = map[string]any{}
	}
	rpcReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      c.seq.Add(1),
		"method":  "tools/call",
		"params": map[string]any{
			"name":      tool,
			"arguments": args,
		},
	}
	body, err := json.Marshal(rpcReq)
	if err != nil {
		return nil, fmt.Errorf("marshal json-rpc request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("POST /mcp (%s): %w", tool, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read /mcp response: %w", err)
	}

	out := &MCPCallResponse{
		HTTPStatus:      resp.StatusCode,
		WWWAuthenticate: resp.Header.Get("WWW-Authenticate"),
		RawBody:         raw,
	}

	if resp.StatusCode == http.StatusUnauthorized {
		out.IsError = true
		out.DomainErr = &DomainError{Code: "UNAUTHENTICATED", Message: "unauthorized"}
		return out, nil
	}
	if resp.StatusCode == http.StatusForbidden {
		out.IsError = true
		out.DomainErr = &DomainError{Code: "FORBIDDEN", Message: "forbidden"}
		return out, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		out.IsError = true
		out.DomainErr = &DomainError{Code: "RATE_LIMITED", Message: "rate limited", Retryable: true}
		return out, nil
	}
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusRequestEntityTooLarge {
		var de DomainError
		if json.Unmarshal(raw, &de) == nil && de.Code != "" {
			out.IsError = true
			out.DomainErr = &de
			return out, nil
		}
		if resp.StatusCode == http.StatusRequestEntityTooLarge {
			out.IsError = true
			out.DomainErr = &DomainError{Code: "VALIDATION_ERROR", Message: "request body too large"}
			return out, nil
		}
	}

	var envelope struct {
		Result *struct {
			IsError           bool           `json:"isError"`
			StructuredContent map[string]any `json:"structuredContent"`
			Content           []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    any    `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return out, fmt.Errorf("decode /mcp JSON-RPC response (status %d): %w", resp.StatusCode, err)
	}

	if envelope.Error != nil {
		out.IsError = true
		out.DomainErr = extractDomainError(envelope.Error.Data, envelope.Error.Message)
		return out, nil
	}
	if envelope.Result == nil {
		return out, nil
	}

	out.IsError = envelope.Result.IsError
	if envelope.Result.StructuredContent != nil {
		if out.IsError {
			out.DomainErr = mapToDomainError(envelope.Result.StructuredContent)
		} else {
			out.Result = envelope.Result.StructuredContent
		}
		return out, nil
	}

	if len(envelope.Result.Content) > 0 && envelope.Result.Content[0].Text != "" {
		text := envelope.Result.Content[0].Text
		if out.IsError {
			var de DomainError
			if json.Unmarshal([]byte(text), &de) == nil && de.Code != "" {
				out.DomainErr = &de
			} else {
				out.DomainErr = &DomainError{Code: "INTERNAL", Message: text}
			}
		} else {
			var m map[string]any
			if json.Unmarshal([]byte(text), &m) == nil {
				out.Result = m
			}
		}
	}
	return out, nil
}

// StreamAgentTurn sends one turn to POST /agent/stream and parses SSE events.
// Retries up to MaxFlakyRetries strictly on HTTP 429 or 5xx responses.
func (c *Client) StreamAgentTurn(ctx context.Context, token, sessionID, message string) (*AgentTurnResponse, error) {
	reqBody, err := json.Marshal(map[string]any{
		"session_id": sessionID,
		"message":    message,
	})
	if err != nil {
		return nil, err
	}

	var retries int
	for attempt := 0; attempt <= MaxFlakyRetries; attempt++ {
		if attempt > 0 {
			retries++
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(c.Backoff * time.Duration(attempt)):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/agent/stream", bytes.NewReader(reqBody))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		resp, err := c.HTTPClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("POST /agent/stream: %w", err)
		}

		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) && attempt < MaxFlakyRetries {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			continue
		}

		parsed, parseErr := parseSSEStream(resp.Body, resp.StatusCode)
		_ = resp.Body.Close()
		if parseErr != nil {
			return nil, parseErr
		}
		parsed.FlakyRetries = retries
		return parsed, nil
	}
	return nil, fmt.Errorf("POST /agent/stream exhausted retries")
}

func parseSSEStream(r io.Reader, status int) (*AgentTurnResponse, error) {
	out := &AgentTurnResponse{HTTPStatus: status}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)

	var eventName string
	var dataLines []string
	var textBuilder strings.Builder

	flush := func() {
		if eventName == "" && len(dataLines) == 0 {
			return
		}
		data := strings.Join(dataLines, "\n")
		if eventName != "" {
			out.EventsSeen = append(out.EventsSeen, eventName)
		}
		var payload map[string]any
		_ = json.Unmarshal([]byte(data), &payload)

		switch eventName {
		case "token":
			if t, ok := payload["text"].(string); ok {
				textBuilder.WriteString(t)
			} else if t, ok := payload["delta"].(string); ok {
				textBuilder.WriteString(t)
			} else if data != "" && payload == nil {
				textBuilder.WriteString(data)
			}
		case "tool_call":
			var tc SSEToolCall
			if json.Unmarshal([]byte(data), &tc) == nil && tc.Name != "" {
				out.ToolCalls = append(out.ToolCalls, tc)
			}
		case "cart_updated":
			out.CartUpdated = true
		case "approval_required":
			out.ApprovalRequired = true
		case "final":
			if t, ok := payload["text"].(string); ok && textBuilder.Len() == 0 {
				textBuilder.WriteString(t)
			}
			if v, ok := payload["tokens_in"].(float64); ok {
				out.TokensIn += int64(v)
			} else if v, ok := payload["input_tokens"].(float64); ok {
				out.TokensIn += int64(v)
			}
			if v, ok := payload["tokens_out"].(float64); ok {
				out.TokensOut += int64(v)
			} else if v, ok := payload["output_tokens"].(float64); ok {
				out.TokensOut += int64(v)
			}
			if usage, ok := payload["usage"].(map[string]any); ok {
				if v, ok := usage["tokens_in"].(float64); ok {
					out.TokensIn += int64(v)
				} else if v, ok := usage["input_tokens"].(float64); ok {
					out.TokensIn += int64(v)
				}
				if v, ok := usage["tokens_out"].(float64); ok {
					out.TokensOut += int64(v)
				} else if v, ok := usage["output_tokens"].(float64); ok {
					out.TokensOut += int64(v)
				}
			}
		case "error":
			if code, ok := payload["code"].(string); ok {
				out.ErrorCode = code
			}
			if msg, ok := payload["message"].(string); ok {
				out.ErrorMessage = msg
			}
		}
		eventName = ""
		dataLines = nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			// Ignore keep-alive comments such as ": ping".
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read SSE stream: %w", err)
	}
	flush()
	out.Text = textBuilder.String()
	return out, nil
}

func extractDomainError(data any, fallbackMsg string) *DomainError {
	if m, ok := data.(map[string]any); ok {
		return mapToDomainError(m)
	}
	return &DomainError{Code: "INTERNAL", Message: fallbackMsg}
}

func mapToDomainError(m map[string]any) *DomainError {
	de := &DomainError{}
	if v, ok := m["code"].(string); ok {
		de.Code = v
	}
	if v, ok := m["message"].(string); ok {
		de.Message = v
	}
	if v, ok := m["suggestion"].(string); ok {
		de.Suggestion = v
	}
	if v, ok := m["retryable"].(bool); ok {
		de.Retryable = v
	}
	if de.Code == "" {
		de.Code = "INTERNAL"
	}
	return de
}
