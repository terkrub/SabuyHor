// Package helpers — provider-agnostic LLM client used by the LINE AI
// assistant. Speaks the OpenAI Chat Completions wire format, which is the
// de facto industry standard. Tested against:
//
//   • Typhoon (Thai-tuned, free tier)  — https://api.opentyphoon.ai/v1
//   • Groq (free, fast)                 — https://api.groq.com/openai/v1
//   • OpenAI                            — https://api.openai.com/v1
//   • Anthropic Claude (compat layer)   — https://api.anthropic.com/v1
//   • Self-hosted Ollama                — http://host:11434/v1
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
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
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

// LLMClient — configured once and reused.
type LLMClient struct {
	APIKey  string
	BaseURL string // e.g. "https://api.opentyphoon.ai/v1" — no trailing slash
	Model   string
	HTTP    *http.Client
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
) (string, error) {
	if maxIter <= 0 {
		maxIter = 4
	}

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
			return "", err
		}
		if len(resp.Choices) == 0 {
			return "", errors.New("llm: empty response (no choices)")
		}
		assistant := resp.Choices[0].Message

		// No tool calls → assistant gave a final text answer.
		if len(assistant.ToolCalls) == 0 {
			final := strings.TrimSpace(stringContent(assistant.Content))
			if final == "" {
				return "", errors.New("llm: model returned no text and no tool calls")
			}
			return final, nil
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

	return "", fmt.Errorf("llm: max iterations (%d) reached without final reply", maxIter)
}

// stringContent coerces the polymorphic message content (string OR a
// multimodal parts array we never produce on assistant turns) into a plain
// string. Anything non-string is treated as empty — assistants in our flow
// always reply with text content even when the prompt was multimodal.
func stringContent(c interface{}) string {
	if s, ok := c.(string); ok {
		return s
	}
	return ""
}

// ClassifyImage runs a single (no tool-loop) multimodal completion: text
// prompt + one image. Returns the model's plain-text reply. `model`
// overrides c.Model — vision endpoints typically need a different model
// name than the text-only chat default. `mimeType` should be the LINE
// content-type (e.g. "image/jpeg").
//
// Use this for cheap classifier prompts ("is this a payment slip?") so
// we don't call paid downstream APIs (EasySlip etc.) on garbage uploads.
func (c *LLMClient) ClassifyImage(
	ctx context.Context,
	model, systemPrompt, userPrompt string,
	imageData []byte,
	mimeType string,
) (string, error) {
	if c.APIKey == "" {
		return "", errors.New("llm: API key not configured")
	}
	if model == "" {
		model = c.Model
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(imageData)

	parts := []map[string]interface{}{
		{"type": "text", "text": userPrompt},
		{"type": "image_url", "image_url": map[string]interface{}{"url": dataURL}},
	}
	messages := []llmMessage{}
	if strings.TrimSpace(systemPrompt) != "" {
		messages = append(messages, llmMessage{Role: "system", Content: systemPrompt})
	}
	messages = append(messages, llmMessage{Role: "user", Content: parts})

	temp := 0.0 // classifier — deterministic
	maxTok := 256
	body := llmRequest{
		Model:       model,
		Messages:    messages,
		Temperature: &temp,
		MaxTokens:   &maxTok,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	url := c.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("llm vision http %d: %s", resp.StatusCode, string(respBody))
	}
	var parsed llmResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("llm vision decode: %w (body: %s)", err, string(respBody))
	}
	if parsed.Error != nil {
		return "", fmt.Errorf("llm vision api: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("llm vision: empty response")
	}
	return strings.TrimSpace(stringContent(parsed.Choices[0].Message.Content)), nil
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
	temp := 0.4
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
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

// ─── Wire types (OpenAI Chat Completions) ───────────────────────────────────

// llmMessage uses interface{} for Content so it can be either a plain
// string (text-only turns) or a multimodal array of `{type, text|image_url}`
// parts (vision turns). Same wire format the OpenAI Chat Completions API
// uses.
type llmMessage struct {
	Role       string        `json:"role"`
	Content    interface{}   `json:"content,omitempty"`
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
