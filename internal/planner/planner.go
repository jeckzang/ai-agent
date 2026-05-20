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
1. 每个步骤必须是具体、可操作的，用一句话描述。
2. 步骤之间应该有逻辑顺序。
3. 每个步骤应该可以通过执行 shell 命令来完成。
4. 步骤数量控制在 3-8 步，保持精简。
5. 步骤描述要简短，不要超过 30 个字。

严格按以下 JSON 格式返回，不要包含任何其他内容：
{"skills":["需要使用的技能名称"],"steps":[{"description":"步骤描述"}]}

如果不需要任何技能，skills 为空数组：
{"skills":[],"steps":[{"description":"步骤描述"}]}`

const replanSystemPrompt = `你是一个任务规划助手。之前的计划执行中遇到了问题，你需要根据已完成的步骤和失败原因，重新规划剩余步骤。

要求：
1. 不要重复已经完成的工作。
2. 根据失败原因调整策略。
3. 步骤数量控制在 3-8 步，保持精简。
4. 步骤描述简短，不超过 30 个字。

严格按以下 JSON 格式返回，不要包含任何其他内容：
{"steps":[{"description":"步骤描述"}]}`

type Planner struct {
	provider llm.Provider
}

func New(provider llm.Provider) *Planner {
	return &Planner{provider: provider}
}

// PlanResult 包含计划和 LLM 选择的 skill 列表
type PlanResult struct {
	Plan   *memory.Plan
	Skills []string // LLM 选择要使用的 skill 名称
}

func (p *Planner) CreatePlan(ctx context.Context, goal string, skillCatalog string) (*PlanResult, error) {
	systemContent := planSystemPrompt
	if skillCatalog != "" {
		systemContent = systemContent + "\n\n" + skillCatalog
	}
	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: systemContent},
		{Role: llm.RoleUser, Content: "请为以下任务制定执行计划：\n\n" + goal},
	}

	resp, err := p.provider.Chat(ctx, messages, nil)
	if err != nil {
		return nil, fmt.Errorf("LLM call failed: %w", err)
	}

	result, err := parsePlanWithSkills(resp.Content)
	if err != nil {
		// 检测是否因为 token 截断导致 JSON 不完整
		if resp.Usage.CompletionTokens > 0 && resp.Usage.CompletionTokens >= resp.Usage.TotalTokens-resp.Usage.PromptTokens {
			plan, fixErr := tryFixTruncatedPlan(resp.Content)
			if fixErr == nil {
				return &PlanResult{Plan: plan, Skills: nil}, nil
			}
		}
		return nil, fmt.Errorf("解析计划失败（可能是模型输出被截断，当前 max_tokens=%d）: %w", resp.Usage.CompletionTokens, err)
	}

	return result, nil
}

func (p *Planner) Replan(ctx context.Context, state *memory.WorkingState, failReason string, skillPrompt string) (*memory.Plan, error) {
	var sb strings.Builder
	sb.WriteString("## 任务目标\n")
	sb.WriteString(state.TaskGoal)
	sb.WriteString("\n\n")
	sb.WriteString("## 当前状态\n")
	sb.WriteString(state.Summary())
	sb.WriteString("\n\n")
	sb.WriteString("## 失败原因\n")
	sb.WriteString(failReason)

	systemContent := replanSystemPrompt
	if skillPrompt != "" {
		systemContent = systemContent + "\n\n" + skillPrompt
	}
	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: systemContent},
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

// parsePlanWithSkills 解析包含 skills 字段的计划响应
func parsePlanWithSkills(content string) (*PlanResult, error) {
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

	// 尝试带 skills 字段的完整格式
	var fullResp struct {
		Skills []string `json:"skills"`
		Steps  []struct {
			Description string `json:"description"`
		} `json:"steps"`
	}
	if err := json.Unmarshal([]byte(content), &fullResp); err == nil && len(fullResp.Steps) > 0 {
		plan := &memory.Plan{
			Steps: make([]memory.PlanStep, len(fullResp.Steps)),
		}
		for i, s := range fullResp.Steps {
			plan.Steps[i] = memory.PlanStep{
				Index:       i,
				Description: s.Description,
				Status:      "pending",
			}
		}
		return &PlanResult{Plan: plan, Skills: fullResp.Skills}, nil
	}

	// 尝试带 skills + 字符串数组步骤
	var altResp struct {
		Skills []string `json:"skills"`
		Steps  []string `json:"steps"`
	}
	if err := json.Unmarshal([]byte(content), &altResp); err == nil && len(altResp.Steps) > 0 {
		plan := &memory.Plan{
			Steps: make([]memory.PlanStep, len(altResp.Steps)),
		}
		for i, s := range altResp.Steps {
			plan.Steps[i] = memory.PlanStep{
				Index:       i,
				Description: s,
				Status:      "pending",
			}
		}
		return &PlanResult{Plan: plan, Skills: altResp.Skills}, nil
	}

	// 兜底：尝试不带 skills 的旧格式
	plan, err := parsePlanResponse(content)
	if err != nil {
		return nil, err
	}
	return &PlanResult{Plan: plan, Skills: nil}, nil
}

type planResponse struct {
	Steps []struct {
		Description string `json:"description"`
	} `json:"steps"`
}

// planResponseAlt 兼容模型返回字符串数组的情况：{"steps": ["步骤1", "步骤2"]}
type planResponseAlt struct {
	Steps []string `json:"steps"`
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

	// 尝试标准格式：{"steps": [{"description": "..."}]}
	var pr planResponse
	if err := json.Unmarshal([]byte(content), &pr); err == nil && len(pr.Steps) > 0 {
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

	// 尝试字符串数组格式：{"steps": ["步骤1", "步骤2"]}
	var alt planResponseAlt
	if err := json.Unmarshal([]byte(content), &alt); err == nil && len(alt.Steps) > 0 {
		plan := &memory.Plan{
			Steps: make([]memory.PlanStep, len(alt.Steps)),
		}
		for i, s := range alt.Steps {
			plan.Steps[i] = memory.PlanStep{
				Index:       i,
				Description: s,
				Status:      "pending",
			}
		}
		return plan, nil
	}

	// 兜底：处理 malformed JSON（重复 description key 的情况）
	// 如 {"steps":[{"description":"A","description":"B","description":"C"}]}
	// 用正则提取所有 "description":"..." 的值
	plan := extractDescriptionsFromRaw(content)
	if plan != nil {
		return plan, nil
	}

	return nil, fmt.Errorf("failed to parse plan response: unrecognized format")
}

// extractDescriptionsFromRaw 从可能 malformed 的 JSON 中提取所有 description 值
func extractDescriptionsFromRaw(content string) *memory.Plan {
	// 匹配所有 "description":"..." 或 "description": "..."
	var descriptions []string
	remaining := content
	for {
		idx := strings.Index(remaining, `"description"`)
		if idx == -1 {
			break
		}
		remaining = remaining[idx+len(`"description"`):]

		// 跳过 : 和空格
		remaining = strings.TrimLeft(remaining, ": \t")

		// 找引号包裹的值
		if len(remaining) == 0 || remaining[0] != '"' {
			continue
		}
		remaining = remaining[1:] // skip opening quote

		// 找闭合引号（跳过转义）
		valueEnd := -1
		for i := 0; i < len(remaining); i++ {
			if remaining[i] == '\\' {
				i++
				continue
			}
			if remaining[i] == '"' {
				valueEnd = i
				break
			}
		}
		if valueEnd == -1 {
			break
		}

		desc := remaining[:valueEnd]
		if desc != "" {
			descriptions = append(descriptions, desc)
		}
		remaining = remaining[valueEnd+1:]
	}

	if len(descriptions) <= 1 {
		return nil // 只有 0 或 1 个，不算 malformed
	}

	plan := &memory.Plan{
		Steps: make([]memory.PlanStep, len(descriptions)),
	}
	for i, d := range descriptions {
		plan.Steps[i] = memory.PlanStep{
			Index:       i,
			Description: d,
			Status:      "pending",
		}
	}
	return plan
}

// tryFixTruncatedPlan 尝试修复被截断的 JSON 计划
// 策略：找到最后一个完整的 {"description":"..."} 对象，补全 JSON 结构
func tryFixTruncatedPlan(content string) (*memory.Plan, error) {
	content = strings.TrimSpace(content)

	// Strip markdown code block wrappers
	if strings.HasPrefix(content, "```json") {
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimSpace(content)
	} else if strings.HasPrefix(content, "```") {
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSpace(content)
	}

	// 找到最后一个完整的 description 闭合引号 + }
	// 逐步尝试补全尾部
	suffixes := []string{
		"}]}",     // 截断在最后一个 description 值之后
		"\"}]}",   // 截断在 description 值中间
		"\"}}]}", // 不太可能但试试
	}

	// 先找到最后一个 "}," 或 "}" 来确定最后一个完整对象的位置
	lastComplete := strings.LastIndex(content, `"}`)
	if lastComplete == -1 {
		return nil, fmt.Errorf("no complete step found in truncated content")
	}

	// 截取到最后一个完整的 "} 位置
	truncated := content[:lastComplete+2]

	// 尝试不同的补全方式
	for _, suffix := range suffixes {
		candidate := truncated + suffix
		var pr planResponse
		if err := json.Unmarshal([]byte(candidate), &pr); err == nil && len(pr.Steps) > 0 {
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
	}

	// 如果上面都失败了，尝试更激进的修复：找所有完整的 description 字段
	var steps []struct {
		Description string `json:"description"`
	}

	// 用正则思路：找所有 "description":"..." 的匹配
	remaining := content
	for {
		idx := strings.Index(remaining, `"description"`)
		if idx == -1 {
			break
		}
		remaining = remaining[idx:]

		// 找 "description":"<value>"
		colonIdx := strings.Index(remaining, ":")
		if colonIdx == -1 {
			break
		}
		afterColon := strings.TrimSpace(remaining[colonIdx+1:])
		if len(afterColon) == 0 || afterColon[0] != '"' {
			remaining = remaining[colonIdx+1:]
			continue
		}

		// 找闭合引号（跳过转义）
		valueStart := 1 // skip opening quote
		valueEnd := -1
		for i := valueStart; i < len(afterColon); i++ {
			if afterColon[i] == '\\' {
				i++ // skip escaped char
				continue
			}
			if afterColon[i] == '"' {
				valueEnd = i
				break
			}
		}

		if valueEnd == -1 {
			break // 没有闭合引号，截断在这个值中间
		}

		value := afterColon[valueStart:valueEnd]
		steps = append(steps, struct {
			Description string `json:"description"`
		}{Description: value})

		remaining = afterColon[valueEnd+1:]
	}

	if len(steps) == 0 {
		return nil, fmt.Errorf("could not extract any steps from truncated response")
	}

	plan := &memory.Plan{
		Steps: make([]memory.PlanStep, len(steps)),
	}
	for i, s := range steps {
		plan.Steps[i] = memory.PlanStep{
			Index:       i,
			Description: s.Description,
			Status:      "pending",
		}
	}
	return plan, nil
}
