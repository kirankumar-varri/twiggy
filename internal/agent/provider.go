package agent

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SystemPromptVersion identifies the embedded system prompt revision.
const SystemPromptVersion = "system_v1"

// EmbeddedSystemPrompt is the versioned system prompt with zero restaurant text and zero secrets.
//
//go:embed prompts/system_v1.txt
var EmbeddedSystemPrompt string

// Role identifies a conversation message author.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is a provider-agnostic conversation message.
type Message struct {
	Role          Role            `json:"role"`
	Content       string          `json:"content,omitempty"`
	ToolCalls     []ToolCall      `json:"tool_calls,omitempty"`
	ToolResult    *ToolMessage    `json:"tool_result,omitempty"`
	RawModelParts json.RawMessage `json:"raw_model_parts,omitempty"`
}

// ToolCall represents a model-requested tool invocation.
type ToolCall struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Args             json.RawMessage `json:"args"`
	ThoughtSignature string          `json:"thought_signature,omitempty"`
	ProviderCallID   bool            `json:"provider_call_id,omitempty"`
}

// ToolMessage represents a tool output sent back to the model.
type ToolMessage struct {
	CallID  string `json:"call_id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	IsError bool   `json:"is_error,omitempty"`
}

// ToolSpec describes a tool exposed to the LLM provider.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// Usage tracks token consumption for a model call or turn.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// Add accumulates another Usage record.
func (u *Usage) Add(other Usage) {
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.TotalTokens += other.TotalTokens
}

// GenerateRequest is sent to a Provider implementation.
type GenerateRequest struct {
	SystemPrompt string     `json:"system_prompt"`
	Messages     []Message  `json:"messages"`
	Tools        []ToolSpec `json:"tools,omitempty"`
	MaxTokens    int        `json:"max_tokens,omitempty"`
	Temperature  *float64   `json:"temperature,omitempty"`
}

// GenerateResponse is returned by a Provider implementation.
type GenerateResponse struct {
	Text          string          `json:"text"`
	ToolCalls     []ToolCall      `json:"tool_calls,omitempty"`
	RawModelParts json.RawMessage `json:"raw_model_parts,omitempty"`
	Usage         Usage           `json:"usage"`
	CostUSD       float64         `json:"cost_usd"`
	Model         string          `json:"model"`
}

// Provider abstracts the LLM backend used by the ordering runtime.
type Provider interface {
	Generate(ctx context.Context, req GenerateRequest, onDelta func(text string)) (GenerateResponse, error)
}

// EstimateCostUSD returns a conservative USD estimate per 1M tokens.
func EstimateCostUSD(model string, u Usage) float64 {
	m := strings.ToLower(model)
	var inPerM, outPerM float64
	switch {
	case strings.Contains(m, "3.5-flash-lite"), strings.Contains(m, "flash-lite"):
		inPerM, outPerM = 0.30, 2.50
	case strings.Contains(m, "3.6-flash"), strings.Contains(m, "3.5-flash"):
		inPerM, outPerM = 1.50, 9.00
	case strings.Contains(m, "flash"):
		inPerM, outPerM = 0.30, 2.50
	case strings.Contains(m, "pro"):
		inPerM, outPerM = 1.25, 5.00
	case strings.Contains(m, "fake"):
		return 0
	default:
		inPerM, outPerM = 0.50, 2.50
	}
	return (float64(u.InputTokens)/1_000_000.0)*inPerM + (float64(u.OutputTokens)/1_000_000.0)*outPerM
}

// FakeStep defines one scripted response for FakeProvider.
type FakeStep struct {
	Response GenerateResponse
	Err      error
	Deltas   []string
}

// FakeProvider is a deterministic LLM provider for unit, integration, and security tests.
type FakeProvider struct {
	mu       sync.Mutex
	steps    []FakeStep
	idx      int
	handler  func(ctx context.Context, req GenerateRequest, callIndex int) (GenerateResponse, error)
	requests []GenerateRequest
}

// NewFakeProvider constructs a FakeProvider returning the scripted steps in order.
func NewFakeProvider(steps ...FakeStep) *FakeProvider {
	cp := make([]FakeStep, len(steps))
	copy(cp, steps)
	return &FakeProvider{steps: cp}
}

// NewFakeProviderFunc constructs a FakeProvider backed by a deterministic callback.
func NewFakeProviderFunc(fn func(ctx context.Context, req GenerateRequest, callIndex int) (GenerateResponse, error)) *FakeProvider {
	return &FakeProvider{handler: fn}
}

// Generate returns the next scripted response or invokes the handler.
func (f *FakeProvider) Generate(ctx context.Context, req GenerateRequest, onDelta func(text string)) (GenerateResponse, error) {
	if err := ctx.Err(); err != nil {
		return GenerateResponse{}, err
	}
	f.mu.Lock()
	f.requests = append(f.requests, cloneGenerateRequest(req))
	callIdx := f.idx
	f.idx++
	handler := f.handler
	var step FakeStep
	hasStep := false
	if callIdx < len(f.steps) {
		step = f.steps[callIdx]
		hasStep = true
	}
	f.mu.Unlock()

	if handler != nil {
		resp, err := handler(ctx, req, callIdx)
		if err != nil {
			return GenerateResponse{}, err
		}
		if resp.Model == "" {
			resp.Model = "fake-model"
		}
		if resp.Usage.TotalTokens == 0 {
			resp.Usage.TotalTokens = resp.Usage.InputTokens + resp.Usage.OutputTokens
		}
		if resp.CostUSD == 0 {
			resp.CostUSD = EstimateCostUSD(resp.Model, resp.Usage)
		}
		if onDelta != nil && resp.Text != "" {
			onDelta(resp.Text)
		}
		return resp, nil
	}

	if !hasStep {
		return GenerateResponse{}, errors.New("fake provider exhausted scripted responses")
	}
	if step.Err != nil {
		return GenerateResponse{}, step.Err
	}
	resp := step.Response
	if resp.Model == "" {
		resp.Model = "fake-model"
	}
	if resp.Usage.TotalTokens == 0 {
		resp.Usage.TotalTokens = resp.Usage.InputTokens + resp.Usage.OutputTokens
	}
	if resp.CostUSD == 0 {
		resp.CostUSD = EstimateCostUSD(resp.Model, resp.Usage)
	}
	if onDelta != nil {
		if len(step.Deltas) > 0 {
			for _, d := range step.Deltas {
				onDelta(d)
			}
		} else if resp.Text != "" {
			onDelta(resp.Text)
		}
	}
	return resp, nil
}

// Requests returns a snapshot of all GenerateRequests received by FakeProvider.
func (f *FakeProvider) Requests() []GenerateRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]GenerateRequest, len(f.requests))
	for i, r := range f.requests {
		out[i] = cloneGenerateRequest(r)
	}
	return out
}

// CallCount returns how many times Generate was invoked.
func (f *FakeProvider) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.idx
}

func cloneGenerateRequest(req GenerateRequest) GenerateRequest {
	cp := req
	cp.Messages = make([]Message, len(req.Messages))
	copy(cp.Messages, req.Messages)
	cp.Tools = make([]ToolSpec, len(req.Tools))
	copy(cp.Tools, req.Tools)
	return cp
}

// GeminiConfig configures the stdlib HTTP Gemini REST provider.
type GeminiConfig struct {
	APIKey     string
	Model      string
	BaseURL    string
	HTTPClient *http.Client
	MaxRetries int
	BaseDelay  time.Duration
	MaxDelay   time.Duration
	Sleep      func(ctx context.Context, d time.Duration) error
}

// GeminiProvider calls the Gemini REST API using only the Go standard library.
// API keys are passed via the x-goog-api-key header and never logged or placed in URLs.
type GeminiProvider struct {
	apiKey     string
	model      string
	baseURL    string
	httpClient *http.Client
	maxRetries int
	baseDelay  time.Duration
	maxDelay   time.Duration
	sleepFn    func(ctx context.Context, d time.Duration) error
}

// NewGeminiProviderFromEnv constructs a GeminiProvider from GEMINI_API_KEY and GEMINI_MODEL.
// Missing GEMINI_API_KEY returns an explicit error and never falls back to fake replies.
func NewGeminiProviderFromEnv() (*GeminiProvider, error) {
	key := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if key == "" {
		return nil, errors.New("gemini provider: GEMINI_API_KEY is not set; refusing to fall back to fake replies")
	}
	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if model == "" {
		return nil, errors.New("gemini provider: GEMINI_MODEL is not set")
	}
	return NewGeminiProvider(GeminiConfig{
		APIKey: key,
		Model:  model,
	})
}

// NewGeminiProvider validates configuration and constructs a GeminiProvider.
func NewGeminiProvider(cfg GeminiConfig) (*GeminiProvider, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("gemini provider: GEMINI_API_KEY is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("gemini provider: GEMINI_MODEL is required")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	maxRetries := cfg.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}
	baseDelay := cfg.BaseDelay
	if baseDelay <= 0 {
		baseDelay = 250 * time.Millisecond
	}
	maxDelay := cfg.MaxDelay
	if maxDelay <= 0 {
		maxDelay = 4 * time.Second
	}
	sleepFn := cfg.Sleep
	if sleepFn == nil {
		sleepFn = defaultContextSleep
	}
	return &GeminiProvider{
		apiKey:     cfg.APIKey,
		model:      cfg.Model,
		baseURL:    baseURL,
		httpClient: client,
		maxRetries: maxRetries,
		baseDelay:  baseDelay,
		maxDelay:   maxDelay,
		sleepFn:    sleepFn,
	}, nil
}

func defaultContextSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Generate sends a request to Gemini REST API with capped exponential backoff on 429/5xx.
// Zero PII or prompt contents are logged or embedded in returned error messages.
func (g *GeminiProvider) Generate(ctx context.Context, req GenerateRequest, onDelta func(text string)) (GenerateResponse, error) {
	payload, err := buildGeminiPayload(req)
	if err != nil {
		return GenerateResponse{}, err
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return GenerateResponse{}, fmt.Errorf("gemini provider: marshal request: %w", err)
	}

	streaming := onDelta != nil
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", g.baseURL, g.model)
	if streaming {
		endpoint = fmt.Sprintf("%s/v1beta/models/%s:streamGenerateContent?alt=sse", g.baseURL, g.model)
	}

	var lastErr error
	for attempt := 0; attempt <= g.maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return GenerateResponse{}, err
		}

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
		if err != nil {
			return GenerateResponse{}, fmt.Errorf("gemini provider: build request: %w", err)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("x-goog-api-key", g.apiKey)
		if streaming {
			httpReq.Header.Set("Accept", "text/event-stream")
		}

		resp, err := g.httpClient.Do(httpReq)
		if err != nil {
			if ctx.Err() != nil {
				return GenerateResponse{}, ctx.Err()
			}
			lastErr = errors.New("gemini provider: transport error")
			if attempt < g.maxRetries {
				if sleepErr := g.sleepFn(ctx, g.backoffDelay(attempt, "")); sleepErr != nil {
					return GenerateResponse{}, sleepErr
				}
				continue
			}
			return GenerateResponse{}, lastErr
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			retryAfter := resp.Header.Get("Retry-After")
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("gemini provider: upstream status %d", resp.StatusCode)
			if attempt < g.maxRetries {
				if sleepErr := g.sleepFn(ctx, g.backoffDelay(attempt, retryAfter)); sleepErr != nil {
					return GenerateResponse{}, sleepErr
				}
				continue
			}
			return GenerateResponse{}, lastErr
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return GenerateResponse{}, fmt.Errorf("gemini provider: non-retryable status %d", resp.StatusCode)
		}

		var out GenerateResponse
		if streaming && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
			out, err = parseGeminiSSE(ctx, resp.Body, g.model, onDelta)
		} else {
			out, err = parseGeminiJSON(resp.Body, g.model)
			if err == nil && onDelta != nil && out.Text != "" && ctx.Err() == nil {
				onDelta(out.Text)
			}
		}
		_ = resp.Body.Close()
		if err != nil {
			if ctx.Err() != nil {
				return GenerateResponse{}, ctx.Err()
			}
			return GenerateResponse{}, err
		}
		if err := validateGeminiToolCalls(out.ToolCalls); err != nil {
			return GenerateResponse{}, err
		}
		out.CostUSD = EstimateCostUSD(out.Model, out.Usage)
		return out, nil
	}

	if lastErr == nil {
		lastErr = errors.New("gemini provider: request failed")
	}
	return GenerateResponse{}, lastErr
}

func (g *GeminiProvider) backoffDelay(attempt int, retryAfter string) time.Duration {
	if ra := strings.TrimSpace(retryAfter); ra != "" {
		if secs, err := strconv.Atoi(ra); err == nil && secs > 0 {
			d := time.Duration(secs) * time.Second
			if d > g.maxDelay {
				return g.maxDelay
			}
			return d
		}
	}
	exp := float64(g.baseDelay) * math.Pow(2, float64(attempt))
	d := time.Duration(exp)
	if d > g.maxDelay || d <= 0 {
		d = g.maxDelay
	}
	// Small deterministic-safe jitter (0..20% of delay) to avoid thundering herds.
	jitter := time.Duration(rand.Int63n(int64(d/5) + 1))
	if d+jitter > g.maxDelay {
		return g.maxDelay
	}
	return d + jitter
}

// Gemini REST JSON DTOs (kept internal).
type geminiRawCandidate struct {
	Content struct {
		Parts []json.RawMessage `json:"parts"`
	} `json:"content"`
}

type geminiRawResponse struct {
	Candidates    []geminiRawCandidate `json:"candidates"`
	UsageMetadata *geminiUsageMetadata `json:"usageMetadata,omitempty"`
	ModelVersion  string               `json:"modelVersion,omitempty"`
}

func isValidReplayPart(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &m); err != nil || len(m) == 0 {
		return false
	}
	for _, k := range []string{"functionCall", "functionResponse", "inlineData", "fileData", "executableCode", "codeExecutionResult"} {
		if v, ok := m[k]; ok && len(bytes.TrimSpace(v)) > 0 && string(bytes.TrimSpace(v)) != "null" {
			return true
		}
	}
	if tv, ok := m["text"]; ok {
		var s string
		if json.Unmarshal(tv, &s) == nil && s != "" {
			return true
		}
	}
	return false
}

type geminiOutgoingContent struct {
	Role  string            `json:"role,omitempty"`
	Parts []json.RawMessage `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent          `json:"systemInstruction,omitempty"`
	Contents          []geminiOutgoingContent `json:"contents"`
	Tools             []geminiTool            `json:"tools,omitempty"`
	GenerationConfig  *geminiGenConfig        `json:"generationConfig,omitempty"`
}

type geminiGenConfig struct {
	MaxOutputTokens int      `json:"maxOutputTokens,omitempty"`
	Temperature     *float64 `json:"temperature,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text             string                  `json:"text,omitempty"`
	Thought          bool                    `json:"thought,omitempty"`
	ThoughtSignature string                  `json:"thoughtSignature,omitempty"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse,omitempty"`
}

type geminiFunctionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiFunctionResponse struct {
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFunctionDecl `json:"functionDeclarations,omitempty"`
}

type geminiFunctionDecl struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type geminiResponse struct {
	Candidates    []geminiCandidate    `json:"candidates"`
	UsageMetadata *geminiUsageMetadata `json:"usageMetadata,omitempty"`
	ModelVersion  string               `json:"modelVersion,omitempty"`
}

type geminiCandidate struct {
	Content geminiContent `json:"content"`
}

type geminiUsageMetadata struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
	TotalTokenCount      int `json:"totalTokenCount"`
}

func buildGeminiPayload(req GenerateRequest) (geminiRequest, error) {
	out := geminiRequest{
		Contents: make([]geminiOutgoingContent, 0, len(req.Messages)),
	}
	if strings.TrimSpace(req.SystemPrompt) != "" {
		out.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: req.SystemPrompt}},
		}
	}
	if req.MaxTokens > 0 || req.Temperature != nil {
		out.GenerationConfig = &geminiGenConfig{
			MaxOutputTokens: req.MaxTokens,
			Temperature:     req.Temperature,
		}
	}

	if len(req.Tools) > 0 {
		decls := make([]geminiFunctionDecl, 0, len(req.Tools))
		for _, t := range req.Tools {
			params := t.Parameters
			if len(bytes.TrimSpace(params)) == 0 {
				params = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			decls = append(decls, geminiFunctionDecl{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  params,
			})
		}
		out.Tools = []geminiTool{{FunctionDeclarations: decls}}
	}

	marshalPart := func(p geminiPart) json.RawMessage {
		b, _ := json.Marshal(p)
		return b
	}

	// Track tool names and provider-assigned call IDs so functionResponse matches strictly.
	callNames := make(map[string]string)
	providerCallIDs := make(map[string]string)
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			out.Contents = append(out.Contents, geminiOutgoingContent{
				Role:  "user",
				Parts: []json.RawMessage{marshalPart(geminiPart{Text: m.Content})},
			})
		case RoleAssistant:
			for _, tc := range m.ToolCalls {
				if tc.ID != "" && tc.Name != "" {
					callNames[tc.ID] = tc.Name
					if tc.ProviderCallID {
						providerCallIDs[tc.ID] = tc.ID
					}
				}
			}
			// Replay raw model parts verbatim when preserved (retains thought flags, thoughtSignature, and call IDs).
			if len(bytes.TrimSpace(m.RawModelParts)) > 0 {
				var rawParts []json.RawMessage
				if err := json.Unmarshal(m.RawModelParts, &rawParts); err == nil {
					filtered := make([]json.RawMessage, 0, len(rawParts))
					for _, rp := range rawParts {
						if isValidReplayPart(rp) {
							filtered = append(filtered, rp)
						}
					}
					if len(filtered) > 0 {
						out.Contents = append(out.Contents, geminiOutgoingContent{
							Role:  "model",
							Parts: filtered,
						})
						continue
					}
				}
			}
			parts := make([]json.RawMessage, 0, len(m.ToolCalls)+1)
			if m.Content != "" {
				parts = append(parts, marshalPart(geminiPart{Text: m.Content}))
			}
			for _, tc := range m.ToolCalls {
				args := bytes.TrimSpace(tc.Args)
				if len(args) == 0 {
					args = json.RawMessage(`{}`)
				}
				if !json.Valid(args) {
					return geminiRequest{}, fmt.Errorf("gemini provider: invalid JSON args for tool %s", tc.Name)
				}
				fc := &geminiFunctionCall{
					Name: tc.Name,
					Args: args,
				}
				if tc.ProviderCallID {
					fc.ID = tc.ID
				}
				parts = append(parts, marshalPart(geminiPart{
					ThoughtSignature: tc.ThoughtSignature,
					FunctionCall:     fc,
				}))
			}
			if len(parts) > 0 {
				out.Contents = append(out.Contents, geminiOutgoingContent{
					Role:  "model",
					Parts: parts,
				})
			}
		case RoleTool:
			if m.ToolResult == nil {
				continue
			}
			name := m.ToolResult.Name
			if name == "" {
				name = callNames[m.ToolResult.CallID]
			}
			if name == "" {
				return geminiRequest{}, errors.New("gemini provider: tool result missing function name")
			}
			respObj := map[string]any{
				"result":   m.ToolResult.Content,
				"is_error": m.ToolResult.IsError,
			}
			out.Contents = append(out.Contents, geminiOutgoingContent{
				Role: "user",
				Parts: []json.RawMessage{marshalPart(geminiPart{
					FunctionResponse: &geminiFunctionResponse{
						ID:       providerCallIDs[m.ToolResult.CallID],
						Name:     name,
						Response: respObj,
					},
				})},
			})
		case RoleSystem:
			if m.Content != "" {
				out.Contents = append(out.Contents, geminiOutgoingContent{
					Role:  "user",
					Parts: []json.RawMessage{marshalPart(geminiPart{Text: m.Content})},
				})
			}
		}
	}
	return out, nil
}

func validateGeminiToolCalls(calls []ToolCall) error {
	for _, tc := range calls {
		if strings.TrimSpace(tc.Name) == "" {
			return errors.New("gemini provider: tool call missing name")
		}
		if len(bytes.TrimSpace(tc.Args)) > MaxToolArgsBytes {
			return fmt.Errorf("gemini provider: tool call %s arguments exceed %d bytes", tc.Name, MaxToolArgsBytes)
		}
		args := bytes.TrimSpace(tc.Args)
		if len(args) > 0 && !json.Valid(args) {
			return fmt.Errorf("gemini provider: tool call %s returned invalid JSON arguments", tc.Name)
		}
		// Enforce AUD-001 strict schema validation for known MCP tools right at provider boundary.
		if IsAllowedTool(tc.Name) {
			if err := ValidateToolArgs(tc.Name, args); err != nil {
				return fmt.Errorf("gemini provider: %w", err)
			}
		}
	}
	return nil
}

func parseGeminiJSON(r io.Reader, defaultModel string) (GenerateResponse, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 2<<20))
	if err != nil {
		return GenerateResponse{}, errors.New("gemini provider: read response failed")
	}
	var gr geminiResponse
	if err := json.Unmarshal(raw, &gr); err != nil {
		return GenerateResponse{}, errors.New("gemini provider: decode response failed")
	}
	res := convertGeminiResponse(gr, defaultModel)
	var rawResp geminiRawResponse
	if json.Unmarshal(raw, &rawResp) == nil && len(rawResp.Candidates) > 0 {
		var kept []json.RawMessage
		for _, rp := range rawResp.Candidates[0].Content.Parts {
			if isValidReplayPart(rp) {
				kept = append(kept, rp)
			}
		}
		if len(kept) > 0 {
			res.RawModelParts, _ = json.Marshal(kept)
		}
	}
	return res, nil
}

func parseGeminiSSE(ctx context.Context, r io.Reader, defaultModel string, onDelta func(text string)) (GenerateResponse, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 2<<20)

	var textBuf strings.Builder
	var calls []ToolCall
	var rawParts []json.RawMessage
	var usage Usage
	model := defaultModel
	var dataLines []string

	processEvent := func() error {
		if len(dataLines) == 0 {
			return nil
		}
		data := strings.TrimSpace(strings.Join(dataLines, "\n"))
		dataLines = nil
		if data == "" || data == "[DONE]" {
			return nil
		}
		var chunk geminiResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return errors.New("gemini provider: malformed SSE JSON chunk")
		}
		var rawChunk geminiRawResponse
		_ = json.Unmarshal([]byte(data), &rawChunk)
		if chunk.ModelVersion != "" {
			model = chunk.ModelVersion
		}
		if chunk.UsageMetadata != nil {
			usage = Usage{
				InputTokens:  chunk.UsageMetadata.PromptTokenCount,
				OutputTokens: chunk.UsageMetadata.CandidatesTokenCount,
				TotalTokens:  chunk.UsageMetadata.TotalTokenCount,
			}
		}
		if len(chunk.Candidates) == 0 {
			return nil
		}
		for i, p := range chunk.Candidates[0].Content.Parts {
			if len(rawChunk.Candidates) > 0 && i < len(rawChunk.Candidates[0].Content.Parts) {
				if rp := rawChunk.Candidates[0].Content.Parts[i]; isValidReplayPart(rp) {
					rawParts = append(rawParts, rp)
				}
			}
			if p.Text != "" && !p.Thought {
				textBuf.WriteString(p.Text)
				if onDelta != nil {
					onDelta(p.Text)
				}
			}
			if p.FunctionCall != nil {
				args := bytes.TrimSpace(p.FunctionCall.Args)
				if len(args) == 0 {
					args = json.RawMessage(`{}`)
				}
				callID := strings.TrimSpace(p.FunctionCall.ID)
				hasProviderID := callID != ""
				if !hasProviderID {
					callID = fmt.Sprintf("call_%d", len(calls)+1)
				}
				calls = append(calls, ToolCall{
					ID:               callID,
					Name:             p.FunctionCall.Name,
					Args:             args,
					ThoughtSignature: p.ThoughtSignature,
					ProviderCallID:   hasProviderID,
				})
			}
		}
		return nil
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return GenerateResponse{}, err
		}
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if err := processEvent(); err != nil {
				return GenerateResponse{}, err
			}
			continue
		}
		if strings.HasPrefix(trimmed, ":") {
			continue
		}
		if strings.HasPrefix(trimmed, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(trimmed, "data:")))
		}
	}
	if err := ctx.Err(); err != nil {
		return GenerateResponse{}, err
	}
	if err := scanner.Err(); err != nil {
		return GenerateResponse{}, errors.New("gemini provider: stream read failed")
	}
	if err := processEvent(); err != nil {
		return GenerateResponse{}, err
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.InputTokens + usage.OutputTokens
	}
	var encodedParts json.RawMessage
	if len(rawParts) > 0 {
		encodedParts, _ = json.Marshal(rawParts)
	}
	return GenerateResponse{
		Text:          textBuf.String(),
		ToolCalls:     calls,
		RawModelParts: encodedParts,
		Usage:         usage,
		Model:         model,
	}, nil
}

func convertGeminiResponse(gr geminiResponse, defaultModel string) GenerateResponse {
	res := GenerateResponse{
		Model: defaultModel,
	}
	if gr.ModelVersion != "" {
		res.Model = gr.ModelVersion
	}
	if gr.UsageMetadata != nil {
		res.Usage = Usage{
			InputTokens:  gr.UsageMetadata.PromptTokenCount,
			OutputTokens: gr.UsageMetadata.CandidatesTokenCount,
			TotalTokens:  gr.UsageMetadata.TotalTokenCount,
		}
		if res.Usage.TotalTokens == 0 {
			res.Usage.TotalTokens = res.Usage.InputTokens + res.Usage.OutputTokens
		}
	}
	if len(gr.Candidates) == 0 {
		return res
	}
	parts := gr.Candidates[0].Content.Parts
	if len(parts) > 0 {
		res.RawModelParts, _ = json.Marshal(parts)
	}
	var textBuf strings.Builder
	for _, p := range parts {
		if p.Text != "" && !p.Thought {
			textBuf.WriteString(p.Text)
		}
		if p.FunctionCall != nil {
			args := p.FunctionCall.Args
			if len(bytes.TrimSpace(args)) == 0 {
				args = json.RawMessage(`{}`)
			}
			callID := strings.TrimSpace(p.FunctionCall.ID)
			hasProviderID := callID != ""
			if !hasProviderID {
				callID = fmt.Sprintf("call_%d", len(res.ToolCalls)+1)
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{
				ID:               callID,
				Name:             p.FunctionCall.Name,
				Args:             args,
				ThoughtSignature: p.ThoughtSignature,
				ProviderCallID:   hasProviderID,
			})
		}
	}
	res.Text = textBuf.String()
	return res
}
