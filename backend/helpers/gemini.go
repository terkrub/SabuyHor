// Package helpers — Gemini API client used by the LINE AI assistant.
//
// Why hand-rolled instead of an SDK: the official Go genai client pulls
// a large dependency tree (gRPC + auth) for what is, fundamentally, three
// JSON HTTP calls. A 200-line wrapper keeps the build slim and the wire
// shape obvious for debugging.
//
// Free tier: with an API key from aistudio.google.com (no GCP project
// required), Gemini 2.5 Flash gives ~1500 requests/day at zero cost. The
// model parameter is configurable so we can swap to flash-lite or pro
// later without touching the agent loop.
package helpers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ─── Wire types (Gemini REST API) ───────────────────────────────────────────

type geminiPart struct {
	Text             string                 `json:"text,omitempty"`
	FunctionCall     *geminiFunctionCall    `json:"functionCall,omitempty"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse,omitempty"`
}

type geminiFunctionCall struct {
	Name string                 `json:"name"`
	Args map[string]interface{} `json:"args,omitempty"`
}

type geminiFunctionResponse struct {
	Name     string                 `json:"name"`
	Response map[string]interface{} `json:"response"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"` // "user" | "model"
	Parts []geminiPart `json:"parts"`
}

type geminiTool struct {
	FunctionDeclarations []GeminiFunctionDeclaration `json:"functionDeclarations"`
}

// GeminiFunctionDeclaration describes one tool the model can invoke. Schema
// follows OpenAPI 3.0 — Gemini accepts the standard JSON-schema-ish shape
// used by every other LLM tool spec.
type GeminiFunctionDeclaration struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters,omitempty"`
}

type geminiSystemInstruction struct {
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	Contents          []geminiContent          `json:"contents"`
	Tools             []geminiTool             `json:"tools,omitempty"`
	SystemInstruction *geminiSystemInstruction `json:"systemInstruction,omitempty"`
	GenerationConfig  *geminiGenerationConfig  `json:"generationConfig,omitempty"`
}

type geminiGenerationConfig struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	MaxOutputTokens *int     `json:"maxOutputTokens,omitempty"`
}

type geminiCandidate struct {
	Content      geminiContent `json:"content"`
	FinishReason string        `json:"finishReason,omitempty"`
}

type geminiResponse struct {
	Candidates []geminiCandidate `json:"candidates"`
	Error      *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ─── Public API ─────────────────────────────────────────────────────────────

// GeminiToolHandler executes a tool call. The args map mirrors what the
// model produced; the handler is responsible for validating it. Return any
// JSON-serialisable value to feed back to the model.
type GeminiToolHandler func(ctx context.Context, args map[string]interface{}) (interface{}, error)

// GeminiClient is configured once and reused.
type GeminiClient struct {
	APIKey string
	Model  string // e.g. "gemini-2.5-flash"
	HTTP   *http.Client
}

// NewGeminiClient — pass the model name (defaults to "gemini-2.5-flash"
// when empty) and the API key from aistudio.google.com.
func NewGeminiClient(apiKey, model string) *GeminiClient {
	if model == "" {
		model = "gemini-2.5-flash"
	}
	return &GeminiClient{
		APIKey: apiKey,
		Model:  model,
		HTTP:   &http.Client{Timeout: 30 * time.Second},
	}
}

// RunAgent runs a tool-using conversation: system prompt + initial user
// message + a list of tools the model can call. The function loops on
// tool calls until the model produces a final text reply (or hits maxIter).
//
// Privacy: the tool handlers in `tools` should NEVER accept caller-controlled
// IDs (apartmentId, roomId, userId). Bind those server-side via the closure
// and ignore anything the model passes for them.
func (c *GeminiClient) RunAgent(
	ctx context.Context,
	systemPrompt, userMessage string,
	declarations []GeminiFunctionDeclaration,
	handlers map[string]GeminiToolHandler,
	maxIter int,
) (string, error) {
	if maxIter <= 0 {
		maxIter = 4
	}

	contents := []geminiContent{
		{Role: "user", Parts: []geminiPart{{Text: userMessage}}},
	}

	for iter := 0; iter < maxIter; iter++ {
		resp, err := c.generate(ctx, systemPrompt, contents, declarations)
		if err != nil {
			return "", err
		}
		if len(resp.Candidates) == 0 {
			return "", errors.New("gemini: empty response")
		}
		cand := resp.Candidates[0]

		// Look for tool calls in this turn.
		var toolCalls []geminiPart
		var textParts []string
		for _, p := range cand.Content.Parts {
			if p.FunctionCall != nil {
				toolCalls = append(toolCalls, p)
			}
			if p.Text != "" {
				textParts = append(textParts, p.Text)
			}
		}

		// No tool calls → final answer.
		if len(toolCalls) == 0 {
			final := joinText(textParts)
			if final == "" {
				return "", errors.New("gemini: model returned no text and no tool calls")
			}
			return final, nil
		}

		// Append the model's turn (so the conversation has the function call
		// in history before we add the function response).
		contents = append(contents, cand.Content)

		// Execute tools, build response parts.
		responseParts := make([]geminiPart, 0, len(toolCalls))
		for _, tc := range toolCalls {
			fc := tc.FunctionCall
			handler, ok := handlers[fc.Name]
			var result map[string]interface{}
			if !ok {
				result = map[string]interface{}{"error": "unknown_tool"}
			} else {
				out, err := handler(ctx, fc.Args)
				if err != nil {
					result = map[string]interface{}{"error": err.Error()}
				} else {
					// Wrap non-map results in a `result` key so Gemini sees a
					// proper object payload.
					switch v := out.(type) {
					case map[string]interface{}:
						result = v
					default:
						result = map[string]interface{}{"result": v}
					}
				}
			}
			responseParts = append(responseParts, geminiPart{
				FunctionResponse: &geminiFunctionResponse{
					Name:     fc.Name,
					Response: result,
				},
			})
		}

		contents = append(contents, geminiContent{
			Role:  "user", // Gemini convention — function responses go in a "user" turn.
			Parts: responseParts,
		})
	}

	return "", fmt.Errorf("gemini: max iterations (%d) reached without final reply", maxIter)
}

// ─── Internals ──────────────────────────────────────────────────────────────

func (c *GeminiClient) generate(
	ctx context.Context,
	systemPrompt string,
	contents []geminiContent,
	declarations []GeminiFunctionDeclaration,
) (*geminiResponse, error) {
	temp := 0.4
	maxTok := 1024
	body := geminiRequest{
		Contents:         contents,
		GenerationConfig: &geminiGenerationConfig{Temperature: &temp, MaxOutputTokens: &maxTok},
	}
	if systemPrompt != "" {
		body.SystemInstruction = &geminiSystemInstruction{
			Parts: []geminiPart{{Text: systemPrompt}},
		}
	}
	if len(declarations) > 0 {
		body.Tools = []geminiTool{{FunctionDeclarations: declarations}}
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf(
		"https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s",
		c.Model, c.APIKey,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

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
		return nil, fmt.Errorf("gemini http %d: %s", resp.StatusCode, string(respBody))
	}
	var parsed geminiResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("gemini decode: %w (body: %s)", err, string(respBody))
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("gemini api: %s", parsed.Error.Message)
	}
	return &parsed, nil
}

func joinText(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	if len(parts) == 1 {
		return parts[0]
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += "\n" + p
	}
	return out
}
