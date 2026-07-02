package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/llm"
)

func init() {
	llm.Register("openai", NewProvider)
}

// Provider implements llm.Provider for any OpenAI Chat Completions compatible
// endpoint (OpenAI, cc-switch, LiteLLM, vLLM, ...).
//
// Always requests server-sent-events (stream=true) and reassembles the full
// message on the client. cc-switch on 127.0.0.1:15721 ignores stream=false
// and only emits SSE, so streaming is the common denominator.
type Provider struct {
	baseURL     string
	model       string
	temperature float64
	maxTokens   int
	apiKey      string
	client      *http.Client
}

func NewProvider(cfg config.ProviderConfig) (llm.Provider, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.openai.com/v1"
	}
	if cfg.Model == "" {
		return nil, fmt.Errorf("openai: model is required")
	}
	return &Provider{
		baseURL:     strings.TrimRight(cfg.BaseURL, "/"),
		model:       cfg.Model,
		temperature: cfg.Temperature,
		maxTokens:   cfg.MaxTokens,
		apiKey:      cfg.APIKey,
		client:      &http.Client{},
	}, nil
}

// --- OpenAI Chat Completions request/response structures ---

type chatRequest struct {
	Model         string        `json:"model"`
	Messages      []chatMessage `json:"messages"`
	Tools         []chatTool    `json:"tools,omitempty"`
	Temperature   float64       `json:"temperature,omitempty"`
	MaxTokens     int           `json:"max_tokens,omitempty"`
	Stream        bool          `json:"stream"`
	StreamOptions *streamOpts   `json:"stream_options,omitempty"`
}

type streamOpts struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatToolFunction `json:"function"`
}

type chatToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // OpenAI wire format: JSON-encoded string
}

type chatTool struct {
	Type     string             `json:"type"`
	Function chatToolDefinition `json:"function"`
}

type chatToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  llm.JSONSchema `json:"parameters"`
}

// Streaming chunk shape.
type streamChunk struct {
	Choices []struct {
		Index int              `json:"index"`
		Delta chatMessageDelta `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage,omitempty"`
}

type chatMessageDelta struct {
	Role      string          `json:"role,omitempty"`
	Content   string          `json:"content,omitempty"`
	ToolCalls []toolCallDelta `json:"tool_calls,omitempty"`
}

type toolCallDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

func (p *Provider) Chat(ctx context.Context, messages []llm.Message, tools []llm.ToolDef) (*llm.Response, error) {
	// Convert messages to OpenAI wire format.
	oaiMessages := make([]chatMessage, 0, len(messages))
	for _, msg := range messages {
		cm := chatMessage{
			Role:       string(msg.Role),
			Content:    msg.Content,
			ToolCallID: msg.ToolCallID,
		}
		for _, tc := range msg.ToolCalls {
			argStr := string(tc.Args)
			if argStr == "" {
				argStr = "{}"
			}
			cm.ToolCalls = append(cm.ToolCalls, chatToolCall{
				ID:   tc.ID,
				Type: "function",
				Function: chatToolFunction{
					Name:      tc.Name,
					Arguments: argStr,
				},
			})
		}
		oaiMessages = append(oaiMessages, cm)
	}

	var oaiTools []chatTool
	for _, t := range tools {
		oaiTools = append(oaiTools, chatTool{
			Type: "function",
			Function: chatToolDefinition{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}

	reqBody := chatRequest{
		Model:         p.model,
		Messages:      oaiMessages,
		Tools:         oaiTools,
		Temperature:   p.temperature,
		MaxTokens:     p.maxTokens,
		Stream:        true,
		StreamOptions: &streamOpts{IncludeUsage: true},
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("openai: marshal request: %w", err)
	}

	url := p.baseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("openai: create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openai: send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("openai: API error (status %d): %s", resp.StatusCode, string(errBody))
	}

	return parseSSE(resp.Body)
}

// parseSSE consumes an OpenAI-style SSE stream and reassembles the full
// assistant message (content + tool_calls + usage).
func parseSSE(body io.Reader) (*llm.Response, error) {
	var contentBuilder strings.Builder
	// tool_calls are streamed by index; keep a slice growable to that index.
	var toolCalls []chatToolCall
	var argsBuilders []strings.Builder
	var usage llm.TokenUsage

	scanner := bufio.NewScanner(body)
	// Increase buffer: individual SSE lines can be large (e.g. long tool args).
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			// Skip malformed chunks rather than failing the whole request.
			continue
		}

		if chunk.Usage != nil {
			usage = llm.TokenUsage{
				PromptTokens:     chunk.Usage.PromptTokens,
				CompletionTokens: chunk.Usage.CompletionTokens,
				TotalTokens:      chunk.Usage.TotalTokens,
			}
		}

		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				contentBuilder.WriteString(ch.Delta.Content)
			}
			for _, tcd := range ch.Delta.ToolCalls {
				// Grow slices to cover tcd.Index.
				for len(toolCalls) <= tcd.Index {
					toolCalls = append(toolCalls, chatToolCall{Type: "function"})
					argsBuilders = append(argsBuilders, strings.Builder{})
				}
				if tcd.ID != "" {
					toolCalls[tcd.Index].ID = tcd.ID
				}
				if tcd.Type != "" {
					toolCalls[tcd.Index].Type = tcd.Type
				}
				if tcd.Function.Name != "" {
					toolCalls[tcd.Index].Function.Name = tcd.Function.Name
				}
				if tcd.Function.Arguments != "" {
					argsBuilders[tcd.Index].WriteString(tcd.Function.Arguments)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("openai: read SSE: %w", err)
	}

	result := &llm.Response{
		Content: contentBuilder.String(),
		Usage:   usage,
	}
	for i, tc := range toolCalls {
		if tc.Function.Name == "" && argsBuilders[i].Len() == 0 && tc.ID == "" {
			continue
		}
		args := argsBuilders[i].String()
		if args == "" {
			args = "{}"
		}
		result.ToolCalls = append(result.ToolCalls, llm.ToolCall{
			ID:   tc.ID,
			Name: tc.Function.Name,
			Args: json.RawMessage(args),
		})
	}
	return result, nil
}
