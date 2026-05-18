package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/llm"
)

func init() {
	llm.Register("ollama", NewProvider)
}

// Provider implements llm.Provider for Ollama.
type Provider struct {
	baseURL     string
	model       string
	temperature float64
	maxTokens   int
	client      *http.Client
}

// NewProvider creates a new Ollama provider from the given configuration.
func NewProvider(cfg config.ProviderConfig) (llm.Provider, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://localhost:11434"
	}
	return &Provider{
		baseURL:     cfg.BaseURL,
		model:       cfg.Model,
		temperature: cfg.Temperature,
		maxTokens:   cfg.MaxTokens,
		client:      &http.Client{},
	}, nil
}

// --- Ollama API request/response structures ---

type chatRequest struct {
	Model    string           `json:"model"`
	Messages []chatMessage    `json:"messages"`
	Tools    []chatTool       `json:"tools,omitempty"`
	Stream   bool             `json:"stream"`
	Think    *bool            `json:"think,omitempty"` // 禁用 thinking 模式（qwen3 等模型）
	Options  chatOptions      `json:"options,omitempty"`
}

type chatOptions struct {
	Temperature float64 `json:"temperature,omitempty"`
	NumPredict  int     `json:"num_predict,omitempty"`
}

type chatMessage struct {
	Role      string         `json:"role"`
	Content   string         `json:"content"`
	ToolCalls []chatToolCall `json:"tool_calls,omitempty"`
}

type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatToolFunction `json:"function"`
}

type chatToolFunction struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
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

type chatResponse struct {
	Message chatMessage   `json:"message"`
	Done    bool          `json:"done"`
	Metrics chatMetrics   `json:"metrics,omitempty"`
	// Ollama may return metrics at top level
	PromptEvalCount int `json:"prompt_eval_count,omitempty"`
	EvalCount       int `json:"eval_count,omitempty"`
}

type chatMetrics struct {
	PromptEvalCount int `json:"prompt_eval_count,omitempty"`
	EvalCount       int `json:"eval_count,omitempty"`
}

// Chat sends a chat completion request to the Ollama API.
func (p *Provider) Chat(ctx context.Context, messages []llm.Message, tools []llm.ToolDef) (*llm.Response, error) {
	// Convert messages
	ollamaMessages := make([]chatMessage, 0, len(messages))
	for _, msg := range messages {
		cm := chatMessage{
			Role:    string(msg.Role),
			Content: msg.Content,
		}
		if len(msg.ToolCalls) > 0 {
			for _, tc := range msg.ToolCalls {
				cm.ToolCalls = append(cm.ToolCalls, chatToolCall{
					ID:   tc.ID,
					Type: "function",
					Function: chatToolFunction{
						Name:      tc.Name,
						Arguments: tc.Args,
					},
				})
			}
		}
		ollamaMessages = append(ollamaMessages, cm)
	}

	// Convert tools
	var ollamaTools []chatTool
	if len(tools) > 0 {
		ollamaTools = make([]chatTool, 0, len(tools))
		for _, t := range tools {
			ollamaTools = append(ollamaTools, chatTool{
				Type: "function",
				Function: chatToolDefinition{
					Name:        t.Name,
					Description: t.Description,
					Parameters:  t.Parameters,
				},
			})
		}
	}

	// Build request
	thinkFalse := false
	reqBody := chatRequest{
		Model:    p.model,
		Messages: ollamaMessages,
		Tools:    ollamaTools,
		Stream:   false,
		Think:    &thinkFalse, // 禁用 thinking，避免思考内容占用 token
		Options: chatOptions{
			Temperature: p.temperature,
			NumPredict:  p.maxTokens,
		},
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("ollama: marshal request: %w", err)
	}

	// Create HTTP request
	url := p.baseURL + "/api/chat"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("ollama: create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	// Execute request
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: send request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("ollama: read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama: API error (status %d): %s", resp.StatusCode, string(respBody))
	}

	// Parse response
	var chatResp chatResponse
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return nil, fmt.Errorf("ollama: unmarshal response: %w", err)
	}

	// Build llm.Response
	result := &llm.Response{
		Content: stripThinkTags(chatResp.Message.Content),
	}

	// Extract tool calls
	if len(chatResp.Message.ToolCalls) > 0 {
		for _, tc := range chatResp.Message.ToolCalls {
			result.ToolCalls = append(result.ToolCalls, llm.ToolCall{
				ID:   tc.ID,
				Name: tc.Function.Name,
				Args: tc.Function.Arguments,
			})
		}
	}

	// Extract usage (Ollama returns metrics at top level or in metrics field)
	promptTokens := chatResp.PromptEvalCount
	completionTokens := chatResp.EvalCount
	if promptTokens == 0 && chatResp.Metrics.PromptEvalCount > 0 {
		promptTokens = chatResp.Metrics.PromptEvalCount
	}
	if completionTokens == 0 && chatResp.Metrics.EvalCount > 0 {
		completionTokens = chatResp.Metrics.EvalCount
	}
	result.Usage = llm.TokenUsage{
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      promptTokens + completionTokens,
	}

	return result, nil
}

// thinkTagRe matches <think>...</think> blocks (including multiline)
var thinkTagRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// stripThinkTags removes <think>...</think> blocks from model output.
// Some models (qwen3, etc.) include thinking/reasoning in their response
// even when think=false is not supported. This ensures only the actual
// content is passed through.
func stripThinkTags(content string) string {
	// Remove complete <think>...</think> blocks
	result := thinkTagRe.ReplaceAllString(content, "")

	// Handle case where <think> was opened but never closed (truncated thinking)
	if idx := strings.Index(result, "<think>"); idx != -1 {
		result = result[:idx]
	}

	return strings.TrimSpace(result)
}
