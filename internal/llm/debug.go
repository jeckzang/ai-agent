package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/fatih/color"
)

var debugColor = color.New(color.FgMagenta)
var debugDim = color.New(color.FgHiBlack)

// DebugProvider wraps a Provider and prints all LLM interactions to stderr.
type DebugProvider struct {
	inner    Provider
	truncate int // 截断长度，0 表示不截断
}

// NewDebugProvider wraps an existing provider with debug logging.
// truncate: 每段内容的最大字符数，0 表示不截断。
func NewDebugProvider(inner Provider, truncate int) Provider {
	return &DebugProvider{inner: inner, truncate: truncate}
}

func (d *DebugProvider) mayTruncate(s string) string {
	if d.truncate > 0 && len(s) > d.truncate {
		return s[:d.truncate] + "...[truncated]"
	}
	return s
}

func (d *DebugProvider) Chat(ctx context.Context, messages []Message, tools []ToolDef) (*Response, error) {
	// Print request
	debugColor.Fprintf(os.Stderr, "\n╔══ LLM Request ══════════════════════════════════\n")

	for i, msg := range messages {
		roleStr := string(msg.Role)
		debugColor.Fprintf(os.Stderr, "║ [%d] %s", i, roleStr)
		if msg.ToolCallID != "" {
			debugDim.Fprintf(os.Stderr, " (tool_call_id: %s)", msg.ToolCallID)
		}
		fmt.Fprintf(os.Stderr, "\n")

		content := d.mayTruncate(msg.Content)
		for _, line := range strings.Split(content, "\n") {
			debugDim.Fprintf(os.Stderr, "║   %s\n", line)
		}

		if len(msg.ToolCalls) > 0 {
			for _, tc := range msg.ToolCalls {
				debugColor.Fprintf(os.Stderr, "║   tool_call: %s(%s)\n", tc.Name, string(tc.Args))
			}
		}
	}

	if len(tools) > 0 {
		debugColor.Fprintf(os.Stderr, "║ Tools: ")
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			names = append(names, t.Name)
		}
		fmt.Fprintf(os.Stderr, "%s\n", strings.Join(names, ", "))
	}

	debugColor.Fprintf(os.Stderr, "╚═════════════════════════════════════════════════\n\n")

	// Call the actual provider
	resp, err := d.inner.Chat(ctx, messages, tools)

	// Print response
	if err != nil {
		debugColor.Fprintf(os.Stderr, "\n╔══ LLM Error ════════════════════════════════════\n")
		debugColor.Fprintf(os.Stderr, "║ %v\n", err)
		debugColor.Fprintf(os.Stderr, "╚═════════════════════════════════════════════════\n\n")
		return nil, err
	}

	debugColor.Fprintf(os.Stderr, "\n╔══ LLM Response ═════════════════════════════════\n")

	if resp.Content != "" {
		content := d.mayTruncate(resp.Content)
		for _, line := range strings.Split(content, "\n") {
			debugDim.Fprintf(os.Stderr, "║ %s\n", line)
		}
	}

	if len(resp.ToolCalls) > 0 {
		debugColor.Fprintf(os.Stderr, "║ Tool Calls:\n")
		for _, tc := range resp.ToolCalls {
			args := string(tc.Args)
			// Pretty print JSON args
			var prettyArgs json.RawMessage
			if json.Unmarshal(tc.Args, &prettyArgs) == nil {
				if pretty, err := json.MarshalIndent(prettyArgs, "║     ", "  "); err == nil {
					args = string(pretty)
				}
			}
			debugColor.Fprintf(os.Stderr, "║   → %s(id:%s)\n", tc.Name, tc.ID)
			debugDim.Fprintf(os.Stderr, "║     %s\n", args)
		}
	}

	if resp.Usage.TotalTokens > 0 {
		debugDim.Fprintf(os.Stderr, "║ Tokens: prompt=%d, completion=%d, total=%d\n",
			resp.Usage.PromptTokens, resp.Usage.CompletionTokens, resp.Usage.TotalTokens)
	}

	debugColor.Fprintf(os.Stderr, "╚═════════════════════════════════════════════════\n\n")

	return resp, nil
}
