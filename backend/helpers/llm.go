// Package helpers — provider-agnostic LLM client used by the LINE AI
// assistant. Speaks the OpenAI Chat Completions wire format, which is the
// de facto industry standard. Tested against:
//
//   - Typhoon (Thai-tuned, free tier)  — https://api.opentyphoon.ai/v1
//   - Groq (free, fast)                 — https://api.groq.com/openai/v1
//   - OpenAI                            — https://api.openai.com/v1
//   - Anthropic Claude (compat layer)   — https://api.anthropic.com/v1
//   - Self-hosted Ollama                — http://host:11434/v1
//
// Switching providers is a base-URL + model-name change. Code stays the same.
//
// Why hand-rolled instead of an SDK: every official Go SDK pulls a heavy
// transport stack (gRPC, auth, retry middleware) for what is, at heart,
// one HTTP POST with a JSON body. ~250 lines keeps the wire shape obvious
// when debugging tool-use weirdness across providers.
package helpers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── Public API ─────────────────────────────────────────────────────────────

// LLMToolHandler executes a tool call. The args map mirrors what the model
// produced; the handler is responsible for validating it. Return any
// JSON-serialisable value to feed back to the model — non-map values are
// auto-wrapped in `{"result": ...}` so the model always sees an object.
type LLMToolHandler func(ctx context.Context, args map[string]interface{}) (interface{}, error)

// LLMFunctionDeclaration describes one tool the model can invoke.
// `Parameters` follows the JSON-schema-ish shape used by every OpenAI-
// compatible provider (`{"type": "object", "properties": {...}}`).
type LLMFunctionDeclaration struct {
	Name        string
	Description string
	Parameters  map[string]interface{}
}

// LLMHistoryMessage is a single past turn fed to RunAgent as conversation
// memory. Role must be "user" or "assistant" (the values that survive
// across agent invocations — tool calls/results are intermediate-only).
type LLMHistoryMessage struct {
	Role    string // "user" | "assistant"
	Content string
}

// LLMClient — configured once and reused. The limiter is shared across every
// goroutine that uses this client, so concurrent LINE replies are paced
// together (not each in isolation) and bursts queue instead of getting 429s.
type LLMClient struct {
	APIKey  string
	BaseURL string // e.g. "https://api.opentyphoon.ai/v1" — no trailing slash
	Model   string
	HTTP    *http.Client
	limiter *tokenBucket
}

// NewLLMClient builds a client for any OpenAI-compatible chat-completions
// endpoint. `baseURL` should NOT include the trailing `/chat/completions`
// — that's appended internally.
func NewLLMClient(apiKey, baseURL, model string) *LLMClient {
	baseURL = strings.TrimRight(baseURL, "/")
	return &LLMClient{
		APIKey:  apiKey,
		BaseURL: baseURL,
		Model:   model,
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		// ~190 requests/min sustained, burst 5 — comfortably under Typhoon's
		// 200 RPM / 5 RPS. Headroom left so we never ride the exact ceiling.
		limiter: newTokenBucket(190, 5),
	}
}

// RunAgent runs a tool-using conversation: system prompt + optional past
// turns (conversation memory) + initial user message + a list of tools the
// model can call. Loops on tool calls until the model produces a final
// text reply (or hits maxIter).
//
// `history` is in chronological order (oldest first). Pass nil for no
// memory. Tool calls and tool results from past invocations are NOT
// included — they're intermediate state that should not bleed across
// turns. Only past user/assistant text exchanges.
//
// Privacy: tool handlers in `handlers` should NEVER read room/apartment
// IDs from the args map. Bind those server-side via the closure, ignoring
// anything the model passes for them.
func (c *LLMClient) RunAgent(
	ctx context.Context,
	systemPrompt string,
	history []LLMHistoryMessage,
	userMessage string,
	declarations []LLMFunctionDeclaration,
	handlers map[string]LLMToolHandler,
	maxIter int,
) (string, []string, error) {
	if maxIter <= 0 {
		maxIter = 4
	}
	// calledTools records every tool name invoked across the loop so the
	// caller can tell whether a write actually happened (vs the model just
	// claiming "saved" in text without calling the function).
	var calledTools []string

	messages := []llmMessage{}
	if strings.TrimSpace(systemPrompt) != "" {
		messages = append(messages, llmMessage{Role: "system", Content: systemPrompt})
	}
	for _, h := range history {
		if h.Role != "user" && h.Role != "assistant" {
			continue // defensive — only valid roles cross turn boundaries
		}
		if strings.TrimSpace(h.Content) == "" {
			continue
		}
		messages = append(messages, llmMessage{Role: h.Role, Content: h.Content})
	}
	messages = append(messages, llmMessage{Role: "user", Content: userMessage})

	tools := make([]llmToolDef, 0, len(declarations))
	for _, d := range declarations {
		tools = append(tools, llmToolDef{
			Type: "function",
			Function: llmToolFunctionDef{
				Name:        d.Name,
				Description: d.Description,
				Parameters:  d.Parameters,
			},
		})
	}

	for iter := 0; iter < maxIter; iter++ {
		resp, err := c.complete(ctx, messages, tools)
		if err != nil {
			return "", calledTools, err
		}
		if len(resp.Choices) == 0 {
			return "", calledTools, errors.New("llm: empty response (no choices)")
		}
		assistant := resp.Choices[0].Message

		// No tool calls → assistant gave a final text answer.
		if len(assistant.ToolCalls) == 0 {
			final := strings.TrimSpace(assistant.Content)
			if final == "" {
				return "", calledTools, errors.New("llm: model returned no text and no tool calls")
			}
			return final, calledTools, nil
		}

		// Append the assistant turn (with the tool_calls array) so the
		// follow-up tool messages have something to reference.
		messages = append(messages, assistant)

		// Execute each tool call; each result becomes one role:"tool"
		// message with the matching tool_call_id. Log every call (name +
		// args + first 200 chars of result) so production has visibility
		// into what the AI is actually doing — invaluable when debugging
		// "the bot said it saved but nothing's in the DB".
		for _, tc := range assistant.ToolCalls {
			calledTools = append(calledTools, tc.Function.Name)
			result := executeTool(ctx, tc, handlers)
			payload, err := json.Marshal(result)
			if err != nil {
				payload = []byte(`{"error":"marshal_failed"}`)
			}
			snippet := string(payload)
			if len(snippet) > 200 {
				snippet = snippet[:200] + "..."
			}
			log.Printf("llm tool call: name=%s args=%s result=%s",
				tc.Function.Name, tc.Function.Arguments, snippet)
			messages = append(messages, llmMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    string(payload),
			})
		}
	}

	return "", calledTools, fmt.Errorf("llm: max iterations (%d) reached without final reply", maxIter)
}

// executeTool runs a single tool call and returns a value safe to JSON-
// encode for the follow-up turn. Errors and unknown tools are surfaced as
// `{"error": "..."}` so the model can apologise / try a different path.
func executeTool(
	ctx context.Context,
	tc llmToolCall,
	handlers map[string]LLMToolHandler,
) interface{} {
	handler, ok := handlers[tc.Function.Name]
	if !ok {
		return map[string]interface{}{"error": "unknown_tool"}
	}
	var args map[string]interface{}
	if strings.TrimSpace(tc.Function.Arguments) != "" {
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
			return map[string]interface{}{"error": "invalid_arguments_json"}
		}
	}
	if args == nil {
		args = map[string]interface{}{}
	}
	out, err := handler(ctx, args)
	if err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	if out == nil {
		return map[string]interface{}{"ok": true}
	}
	// Caller already returned a map → use as-is. Otherwise wrap so the
	// model always sees an object payload.
	if m, ok := out.(map[string]interface{}); ok {
		return m
	}
	return map[string]interface{}{"result": out}
}

// ─── Internals ──────────────────────────────────────────────────────────────

func (c *LLMClient) complete(
	ctx context.Context,
	messages []llmMessage,
	tools []llmToolDef,
) (*llmResponse, error) {
	if c.APIKey == "" {
		return nil, errors.New("llm: API key not configured")
	}
	// Low temperature: this is a tool-following assistant that must obey a
	// 2-step confirm protocol + structured formatting. 0.1 keeps it as
	// consistent as possible (reliably fires functions on "ยืนยัน", stable
	// formatting) while staying natural enough for short Thai replies.
	temp := 0.1
	maxTok := 1024
	body := llmRequest{
		Model:       c.Model,
		Messages:    messages,
		Tools:       tools,
		Temperature: &temp,
		MaxTokens:   &maxTok,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := c.BaseURL + "/chat/completions"

	// Up to 3 attempts. 429 (rate limited) and 5xx (provider hiccup) are
	// retried SILENTLY with backoff — the tenant never sees an error or a
	// "please wait", they just get the normal answer a moment later. Only if
	// every attempt fails does the caller fall back to the apology message.
	const maxAttempts = 3
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		// Shared rate limiter: returns immediately when there's capacity,
		// otherwise waits its turn (respecting ctx) so we stay under the
		// provider's RPS/RPM instead of firing a burst that 429s.
		if c.limiter != nil {
			if err := c.limiter.wait(ctx); err != nil {
				return nil, err // ctx cancelled/deadline — give up
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.APIKey)

		resp, err := c.HTTP.Do(req)
		if err != nil {
			// Transient transport error (reset, timeout) — retry.
			lastErr = err
			if attempt < maxAttempts-1 && waitBackoff(ctx, attempt, "") {
				continue
			}
			return nil, lastErr
		}
		respBody, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt < maxAttempts-1 && waitBackoff(ctx, attempt, "") {
				continue
			}
			return nil, lastErr
		}

		// Retryable: 429 (rate limit) or any 5xx. Honor Retry-After if sent.
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("llm http %d: %s", resp.StatusCode, string(respBody))
			if attempt < maxAttempts-1 && waitBackoff(ctx, attempt, resp.Header.Get("Retry-After")) {
				log.Printf("llm retry: http %d (attempt %d/%d)", resp.StatusCode, attempt+1, maxAttempts)
				continue
			}
			return nil, lastErr
		}
		// Other 4xx (bad request, auth) — not retryable, surface immediately.
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("llm http %d: %s", resp.StatusCode, string(respBody))
		}

		var parsed llmResponse
		if err := json.Unmarshal(respBody, &parsed); err != nil {
			return nil, fmt.Errorf("llm decode: %w (body: %s)", err, string(respBody))
		}
		if parsed.Error != nil {
			return nil, fmt.Errorf("llm api: %s", parsed.Error.Message)
		}
		return &parsed, nil
	}
	return nil, lastErr
}

// waitBackoff sleeps before a retry. Honors a Retry-After header (whole
// seconds) when the provider sends one, otherwise exponential backoff with
// jitter (~0.5s, ~1s), capped at 4s. Returns false if ctx ends during the
// wait, so the caller stops retrying.
func waitBackoff(ctx context.Context, attempt int, retryAfter string) bool {
	var d time.Duration
	if s := strings.TrimSpace(retryAfter); s != "" {
		if secs, err := strconv.Atoi(s); err == nil && secs >= 0 {
			d = time.Duration(secs) * time.Second
		}
	}
	if d == 0 {
		d = time.Duration(500*(1<<attempt))*time.Millisecond +
			time.Duration(rand.Intn(250))*time.Millisecond
	}
	if d > 4*time.Second {
		d = 4 * time.Second
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// tokenBucket is a minimal shared rate limiter (same idea as
// golang.org/x/time/rate, hand-rolled to avoid the dependency). Tokens refill
// at a steady rate up to `burst`; each call to wait() consumes one. When the
// bucket runs dry, tokens go negative to "reserve" future capacity and wait()
// blocks for exactly that long — so N concurrent callers are serialised to the
// configured rate rather than all firing at once.
type tokenBucket struct {
	mu     sync.Mutex
	tokens float64 // current tokens; negative = reserved against future refill
	burst  float64 // max tokens / max instantaneous burst
	rate   float64 // tokens added per second
	last   time.Time
}

func newTokenBucket(perMinute, burst float64) *tokenBucket {
	return &tokenBucket{tokens: burst, burst: burst, rate: perMinute / 60, last: time.Now()}
}

// wait blocks until a token is available, or ctx ends. No wait when capacity is
// free. Safe for concurrent use — this is the coordination point across all
// goroutines sharing the client.
func (b *tokenBucket) wait(ctx context.Context) error {
	b.mu.Lock()
	now := time.Now()
	b.tokens += now.Sub(b.last).Seconds() * b.rate
	b.last = now
	if b.tokens > b.burst {
		b.tokens = b.burst
	}
	b.tokens-- // consume one (may go negative)
	var d time.Duration
	if b.tokens < 0 {
		d = time.Duration(-b.tokens / b.rate * float64(time.Second))
	}
	b.mu.Unlock()

	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ─── Wire types (OpenAI Chat Completions) ───────────────────────────────────

type llmMessage struct {
	Role       string        `json:"role"`
	Content    string        `json:"content,omitempty"`
	ToolCalls  []llmToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
}

type llmToolCall struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"` // always "function"
	Function llmFunctionCall `json:"function"`
}

type llmFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON-encoded string per OpenAI spec
}

type llmToolDef struct {
	Type     string             `json:"type"` // always "function"
	Function llmToolFunctionDef `json:"function"`
}

type llmToolFunctionDef struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

type llmRequest struct {
	Model       string       `json:"model"`
	Messages    []llmMessage `json:"messages"`
	Tools       []llmToolDef `json:"tools,omitempty"`
	Temperature *float64     `json:"temperature,omitempty"`
	MaxTokens   *int         `json:"max_tokens,omitempty"`
}

type llmChoice struct {
	Message      llmMessage `json:"message"`
	FinishReason string     `json:"finish_reason"`
}

type llmResponse struct {
	Choices []llmChoice `json:"choices"`
	Error   *struct {
		Message string `json:"message"`
		Type    string `json:"type,omitempty"`
		Code    string `json:"code,omitempty"`
	} `json:"error,omitempty"`
}
