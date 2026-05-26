package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/tool"
)

const stepSystemPrompt = `你是一个任务执行助手。你正在执行一个多步骤计划中的某个步骤。

你可以使用 shell 工具来执行 Linux 命令。请根据步骤描述，执行必要的命令来完成这个步骤。

规则：
1. 一次只执行一条命令，观察结果后再决定下一步。
2. 如果命令失败（command not found），检查是否有已激活的技能提供了该命令。如果有，先安装该命令工具（npm install -g 或 pip install 或 apt-get install），然后重试。
3. 严格按照技能文档中描述的命令格式执行，不要自己发明替代方案（如不要用 chromium 替代技能中指定的工具）。
4. 完成步骤目标后，用普通文本回复步骤完成的总结（不调用工具）。
5. 如果确定无法完成步骤，回复以 "STEP_FAILED:" 开头，说明原因。`

type Executor struct {
	provider             llm.Provider
	tools                []tool.Tool
	maxIters             int
	maxConsecutiveErrors int
	conversation         *memory.Conversation
	skillPrompt          string
}

func New(provider llm.Provider, tools []tool.Tool, maxIters int, maxConsecutiveErrors int, skillPrompt string) *Executor {
	if maxConsecutiveErrors <= 0 {
		maxConsecutiveErrors = 5
	}
	return &Executor{
		provider:             provider,
		tools:                tools,
		maxIters:             maxIters,
		maxConsecutiveErrors: maxConsecutiveErrors,
		conversation:         memory.NewConversation(50),
		skillPrompt:          skillPrompt,
	}
}

func (e *Executor) ExecuteStep(ctx context.Context, state *memory.WorkingState) (string, bool, error) {
	step := state.GetCurrentStep()
	if step == nil {
		return "", false, fmt.Errorf("no current step to execute")
	}

	step.Status = "running"

	// Reset conversation and set up messages
	systemContent := stepSystemPrompt
	if e.skillPrompt != "" {
		systemContent = systemContent + "\n\n" + e.skillPrompt
	}

	e.conversation.Reset()
	e.conversation.Add(llm.Message{
		Role:    llm.RoleSystem,
		Content: systemContent,
	})
	e.conversation.Add(llm.Message{
		Role:    llm.RoleSystem,
		Content: state.Summary(),
	})
	e.conversation.Add(llm.Message{
		Role:    llm.RoleUser,
		Content: fmt.Sprintf("请执行当前步骤：%s", step.Description),
	})

	// Build tool definitions and tool map
	toolDefs := make([]llm.ToolDef, 0, len(e.tools))
	toolMap := make(map[string]tool.Tool, len(e.tools))
	for _, t := range e.tools {
		toolDefs = append(toolDefs, t.Definition())
		toolMap[t.Name()] = t
	}

	// ReAct loop
	consecutiveErrors := 0
	lastToolCall := ""     // 上一次的 tool call 参数
	repeatCount := 0       // 相同命令重复次数
	maxRepeat := 3         // 相同命令最多重复 3 次

	for i := 0; i < e.maxIters; i++ {
		resp, err := e.provider.Chat(ctx, e.conversation.GetMessages(), toolDefs)
		if err != nil {
			return "", false, fmt.Errorf("LLM chat error: %w", err)
		}

		// No tool calls — step is complete
		if len(resp.ToolCalls) == 0 {
			e.conversation.Add(llm.Message{
				Role:    llm.RoleAssistant,
				Content: resp.Content,
			})

			content := strings.TrimSpace(resp.Content)
			if strings.HasPrefix(content, "STEP_FAILED:") {
				reason := strings.TrimSpace(content[len("STEP_FAILED:"):])
				return reason, false, nil
			}
			return content, true, nil
		}

		// 检测重复命令
		currentToolCall := formatToolCalls(resp.ToolCalls)
		if currentToolCall == lastToolCall {
			repeatCount++
			if repeatCount >= maxRepeat {
				// 告知 LLM 重复执行无效，强制注入提示
				e.conversation.Add(llm.Message{
					Role:      llm.RoleAssistant,
					Content:   resp.Content,
					ToolCalls: resp.ToolCalls,
				})
				e.conversation.Add(llm.Message{
					Role:       llm.RoleTool,
					Content:    fmt.Sprintf("SYSTEM: 你已连续 %d 次执行相同的命令且都失败了。请换一种方法，或回复 STEP_FAILED: 说明无法完成的原因。不要再重复相同的命令。", repeatCount),
					ToolCallID: resp.ToolCalls[0].ID,
				})
				consecutiveErrors++
				if consecutiveErrors >= e.maxConsecutiveErrors {
					return fmt.Sprintf("连续 %d 次执行失败（包含重复命令），提前终止步骤。\n最后执行的命令: %s", consecutiveErrors, lastToolCall), false, nil
				}
				continue
			}
		} else {
			lastToolCall = currentToolCall
			repeatCount = 1
		}

		// Tool calls present
		e.conversation.Add(llm.Message{
			Role:      llm.RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})

		hasError := false
		for _, tc := range resp.ToolCalls {
			t, ok := toolMap[tc.Name]
			if !ok {
				e.conversation.Add(llm.Message{
					Role:       llm.RoleTool,
					Content:    fmt.Sprintf("error: unknown tool '%s'. 你只能使用 shell 工具。", tc.Name),
					ToolCallID: tc.ID,
				})
				hasError = true
				continue
			}

			result, execErr := t.Execute(ctx, tc.Args)
			if execErr != nil {
				e.conversation.Add(llm.Message{
					Role:       llm.RoleTool,
					Content:    fmt.Sprintf("error executing tool: %s", execErr.Error()),
					ToolCallID: tc.ID,
				})
				hasError = true
				continue
			}

			e.conversation.Add(llm.Message{
				Role:       llm.RoleTool,
				Content:    formatToolResult(result),
				ToolCallID: tc.ID,
			})

			// 非零退出码视为失败
			if result.ExitCode != 0 {
				hasError = true
			} else {
				consecutiveErrors = 0 // 重置连续失败计数
			}
		}

		if hasError {
			consecutiveErrors++
		} else {
			consecutiveErrors = 0
		}

		// 连续多次失败，提前终止
		if consecutiveErrors >= e.maxConsecutiveErrors {
			lastErr := e.getLastToolError()
			return fmt.Sprintf("连续 %d 次执行失败，提前终止步骤。\n最后的错误: %s", e.maxConsecutiveErrors, lastErr), false, nil
		}
	}

	return "步骤执行超过最大迭代次数", false, nil
}

// ExecuteStepWithAgent executes a step using the specified agent's prompt as system context.
// When agentPrompt is non-empty, it replaces the default skill prompt.
// When provider is non-nil, it overrides the executor's default provider for this step.
func (e *Executor) ExecuteStepWithAgent(ctx context.Context, state *memory.WorkingState, agentPrompt string, provider llm.Provider) (string, bool, error) {
	// Swap provider temporarily if agent specifies one
	origProvider := e.provider
	if provider != nil {
		e.provider = provider
	}
	defer func() { e.provider = origProvider }()

	// Swap skill prompt temporarily
	origSkillPrompt := e.skillPrompt
	if agentPrompt != "" {
		e.skillPrompt = agentPrompt
	}
	defer func() { e.skillPrompt = origSkillPrompt }()

	return e.ExecuteStep(ctx, state)
}

func (e *Executor) GetConversation() *memory.Conversation {
	return e.conversation
}

func formatToolResult(result *tool.Result) string {
	if result.Output == "" && result.Error == "" {
		return fmt.Sprintf("(no output)\n[exit code: %d]", result.ExitCode)
	}
	return fmt.Sprintf("stdout:\n%s\nstderr:\n%s\n[exit code: %d]", result.Output, result.Error, result.ExitCode)
}

func (e *Executor) FormatStepCommands() string {
	var commands []string
	messages := e.conversation.GetMessages()

	for _, msg := range messages {
		if msg.Role != llm.RoleAssistant || len(msg.ToolCalls) == 0 {
			continue
		}
		for _, tc := range msg.ToolCalls {
			if tc.Name != "shell" {
				continue
			}
			var args struct {
				Command string `json:"command"`
			}
			if err := json.Unmarshal(tc.Args, &args); err == nil && args.Command != "" {
				commands = append(commands, args.Command)
			}
		}
	}

	data, _ := json.Marshal(commands)
	return string(data)
}

// formatToolCalls 将 tool calls 序列化为字符串，用于重复检测
func formatToolCalls(calls []llm.ToolCall) string {
	var parts []string
	for _, tc := range calls {
		parts = append(parts, tc.Name+":"+string(tc.Args))
	}
	return strings.Join(parts, "|")
}

// getLastToolError 从对话历史中提取最近一次 tool 返回的错误信息
func (e *Executor) getLastToolError() string {
	messages := e.conversation.GetMessages()
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg.Role == llm.RoleTool && msg.Content != "" {
			// 截取前 300 字符避免过长
			content := msg.Content
			if len(content) > 300 {
				content = content[:300] + "..."
			}
			return content
		}
	}
	return "未知错误"
}
