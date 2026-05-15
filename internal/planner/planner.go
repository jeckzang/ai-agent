package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
)

const planSystemPrompt = `你是一个任务规划助手。你的职责是将用户的任务分解为清晰、可执行的步骤计划。

要求：
1. 每个步骤必须是具体、可操作的，描述清楚要做什么。
2. 步骤之间应该有逻辑顺序。
3. 每个步骤应该可以通过执行 shell 命令来完成。
4. 步骤数量应合理，不要过于细碎也不要过于笼统。

请以 JSON 格式返回计划，格式如下：
{"steps": [{"description": "步骤1的描述"}, {"description": "步骤2的描述"}]}

只返回 JSON，不要包含其他内容。`

const replanSystemPrompt = `你是一个任务规划助手。之前的计划执行中遇到了问题，你需要根据已完成的步骤和失败原因，重新规划剩余的步骤。

要求：
1. 参考已完成步骤的结果，不要重复已经完成的工作。
2. 根据失败原因调整策略。
3. 每个步骤必须是具体、可操作的。

请以 JSON 格式返回新计划，格式如下：
{"steps": [{"description": "步骤1的描述"}, {"description": "步骤2的描述"}]}

只返回 JSON，不要包含其他内容。`

type Planner struct {
	provider llm.Provider
}

func New(provider llm.Provider) *Planner {
	return &Planner{provider: provider}
}

func (p *Planner) CreatePlan(ctx context.Context, goal string) (*memory.Plan, error) {
	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: planSystemPrompt},
		{Role: llm.RoleUser, Content: "请为以下任务制定执行计划：\n\n" + goal},
	}

	resp, err := p.provider.Chat(ctx, messages, nil)
	if err != nil {
		return nil, fmt.Errorf("LLM call failed: %w", err)
	}

	return parsePlanResponse(resp.Content)
}

func (p *Planner) Replan(ctx context.Context, state *memory.WorkingState, failReason string) (*memory.Plan, error) {
	var sb strings.Builder
	sb.WriteString("## 任务目标\n")
	sb.WriteString(state.TaskGoal)
	sb.WriteString("\n\n")
	sb.WriteString("## 当前状态\n")
	sb.WriteString(state.Summary())
	sb.WriteString("\n\n")
	sb.WriteString("## 失败原因\n")
	sb.WriteString(failReason)

	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: replanSystemPrompt},
		{Role: llm.RoleUser, Content: sb.String()},
	}

	resp, err := p.provider.Chat(ctx, messages, nil)
	if err != nil {
		return nil, fmt.Errorf("LLM call failed: %w", err)
	}

	plan, err := parsePlanResponse(resp.Content)
	if err != nil {
		return nil, err
	}

	plan.Revision = state.Plan.Revision + 1
	return plan, nil
}

type planResponse struct {
	Steps []struct {
		Description string `json:"description"`
	} `json:"steps"`
}

func parsePlanResponse(content string) (*memory.Plan, error) {
	content = strings.TrimSpace(content)

	// Strip markdown code block wrappers
	if strings.HasPrefix(content, "```json") {
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)
	} else if strings.HasPrefix(content, "```") {
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)
	}

	var pr planResponse
	if err := json.Unmarshal([]byte(content), &pr); err != nil {
		return nil, fmt.Errorf("failed to parse plan response: %w", err)
	}

	if len(pr.Steps) == 0 {
		return nil, fmt.Errorf("plan must have at least 1 step")
	}

	plan := &memory.Plan{
		Steps: make([]memory.PlanStep, len(pr.Steps)),
	}

	for i, s := range pr.Steps {
		plan.Steps[i] = memory.PlanStep{
			Index:       i,
			Description: s.Description,
			Status:      "pending",
		}
	}

	return plan, nil
}
