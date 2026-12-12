package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/razad/razad/internal/safeurl"
)

// Transport is the HTTP client used to reach providers. Tests replace it.
var Transport http.RoundTripper = http.DefaultTransport

// Step is one entry in the conversation the orchestrator keeps. It is
// provider-neutral; each wire format converts it.
type Step struct {
	Role       string // user, assistant, tool
	Text       string
	ToolCalls  []ToolCall
	ToolCallID string
}

// ToolCall is a model-requested function call.
type ToolCall struct {
	ID   string
	Name string
	Args string // raw JSON
}

// ToolSpec describes one callable tool to the model.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema,omitempty"`
}

// ChatResponse is the provider's answer for one round.
type ChatResponse struct {
	Text      string
	ToolCalls []ToolCall
	Usage     int
}

// client talks to one provider configuration.
type client struct {
	kind    string
	baseURL string
	model   string
	key     string
}

func newClient(kind, baseURL, model, key string) *client {
	return &client{kind: kind, baseURL: strings.TrimRight(baseURL, "/"), model: model, key: key}
}

// Chat sends the conversation and returns the model's next step.
func (c *client) Chat(ctx context.Context, system string, steps []Step, tools []ToolSpec) (*ChatResponse, error) {
	if c.kind == "anthropic" {
		return c.chatAnthropic(ctx, system, steps, tools)
	}
	return c.chatOpenAI(ctx, system, steps, tools)
}

func (c *client) do(ctx context.Context, path string, body any, headers map[string]string) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("ai: encode request: %w", err)
	}

	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("ai: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if c.key != "" && c.kind != "anthropic" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	if c.kind == "anthropic" {
		req.Header.Set("x-api-key", c.key)
		req.Header.Set("anthropic-version", "2023-06-01")
	}

	httpClient := safeurl.NewClient(120 * time.Second)
	if Transport != http.DefaultTransport {
		httpClient.Transport = Transport
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ai: request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("ai: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ai: provider answered %d: %s", resp.StatusCode, potong(raw, 400))
	}
	return raw, nil
}

// --- OpenAI-compatible wire format (OpenAI, Gemini, DeepSeek, OpenRouter,
// Groq, Mistral, Ollama, custom) ---

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    string           `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

type openAIToolCall struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Function openAIFunctionCall `json:"function"`
}

type openAIFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

func (c *client) chatOpenAI(ctx context.Context, system string, steps []Step, tools []ToolSpec) (*ChatResponse, error) {
	pesan := make([]openAIMessage, 0, len(steps)+1)
	if system != "" {
		pesan = append(pesan, openAIMessage{Role: "system", Content: system})
	}
	for _, s := range steps {
		m := openAIMessage{Role: s.Role, Content: s.Text, ToolCallID: s.ToolCallID}
		for _, tc := range s.ToolCalls {
			m.ToolCalls = append(m.ToolCalls, openAIToolCall{
				ID: tc.ID, Type: "function",
				Function: openAIFunctionCall{Name: tc.Name, Arguments: tc.Args},
			})
		}
		pesan = append(pesan, m)
	}

	body := map[string]any{
		"model":       c.model,
		"messages":    pesan,
		"temperature": 0.2,
	}
	if len(tools) > 0 {
		daftar := make([]openAITool, 0, len(tools))
		for _, t := range tools {
			var item openAITool
			item.Type = "function"
			item.Function.Name = t.Name
			item.Function.Description = t.Description
			item.Function.Parameters = t.Schema
			daftar = append(daftar, item)
		}
		body["tools"] = daftar
		body["tool_choice"] = "auto"
	}

	raw, err := c.do(ctx, "/chat/completions", body, nil)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content   string           `json:"content"`
				ToolCalls []openAIToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("ai: decode response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("ai: provider returned no choices")
	}

	keluar := &ChatResponse{Text: parsed.Choices[0].Message.Content, Usage: parsed.Usage.TotalTokens}
	for _, tc := range parsed.Choices[0].Message.ToolCalls {
		keluar.ToolCalls = append(keluar.ToolCalls, ToolCall{
			ID: tc.ID, Name: tc.Function.Name, Args: tc.Function.Arguments,
		})
	}
	return keluar, nil
}

// --- Anthropic Messages wire format ---

type anthropicBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []anthropicBlock `json:"content"`
}

func (c *client) chatAnthropic(ctx context.Context, system string, steps []Step, tools []ToolSpec) (*ChatResponse, error) {
	pesan := make([]anthropicMessage, 0, len(steps))
	for _, s := range steps {
		if s.Role == "tool" {
			pesan = append(pesan, anthropicMessage{Role: "user", Content: []anthropicBlock{{
				Type: "tool_result", ToolUseID: s.ToolCallID, Content: s.Text,
			}}})
			continue
		}
		blok := make([]anthropicBlock, 0, 1+len(s.ToolCalls))
		if s.Text != "" {
			blok = append(blok, anthropicBlock{Type: "text", Text: s.Text})
		}
		for _, tc := range s.ToolCalls {
			input := json.RawMessage(tc.Args)
			if len(input) == 0 {
				input = json.RawMessage("{}")
			}
			blok = append(blok, anthropicBlock{Type: "tool_use", ID: tc.ID, Name: tc.Name, Input: input})
		}
		peran := s.Role
		if peran == "" {
			peran = "user"
		}
		pesan = append(pesan, anthropicMessage{Role: peran, Content: blok})
	}

	body := map[string]any{
		"model":      c.model,
		"max_tokens": 1024,
		"messages":   pesan,
	}
	if system != "" {
		body["system"] = system
	}
	if len(tools) > 0 {
		daftar := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			daftar = append(daftar, map[string]any{
				"name": t.Name, "description": t.Description, "input_schema": t.Schema,
			})
		}
		body["tools"] = daftar
	}

	raw, err := c.do(ctx, "/v1/messages", body, nil)
	if err != nil {
		return nil, err
	}

	var parsed struct {
		Content []anthropicBlock `json:"content"`
		Usage   struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("ai: decode response: %w", err)
	}

	keluar := &ChatResponse{Usage: parsed.Usage.InputTokens + parsed.Usage.OutputTokens}
	for _, b := range parsed.Content {
		switch b.Type {
		case "text":
			keluar.Text += b.Text
		case "tool_use":
			keluar.ToolCalls = append(keluar.ToolCalls, ToolCall{
				ID: b.ID, Name: b.Name, Args: string(b.Input),
			})
		}
	}
	return keluar, nil
}

func potong(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
