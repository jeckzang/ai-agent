package multi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zhangzhen/ai-agent/internal/llm"
)

const routerPrompt = `你是一个任务路由器。根据当前步骤描述，从可用的 Agent 中选择最合适的一个来执行。

## 可用 Agent

%s

## 当前步骤

%s

请返回最合适的 Agent 名称。严格按以下 JSON 格式返回，不要包含其他内容：
{"agent":"<name>"}`

// Router selects the best agent for each step at runtime.
type Router struct {
	provider llm.Provider
	agents   []*AgentDef
}

// NewRouter creates a new Router.
func NewRouter(provider llm.Provider, agents []*AgentDef) *Router {
	return &Router{
		provider: provider,
		agents:   agents,
	}
}

// Route selects the best agent for the given step description.
// Returns nil if no agents are available.
// Returns the single agent directly if only one is available (no LLM call).
func (r *Router) Route(ctx context.Context, stepDescription string) (*AgentDef, error) {
	if len(r.agents) == 0 {
		return nil, nil
	}
	if len(r.agents) == 1 {
		return r.agents[0], nil
	}

	var catalog strings.Builder
	for _, a := range r.agents {
		catalog.WriteString(fmt.Sprintf("- %s: %s\n", a.Name, a.Description))
	}

	prompt := fmt.Sprintf(routerPrompt, catalog.String(), stepDescription)
	messages := []llm.Message{
		{Role: llm.RoleUser, Content: prompt},
	}

	resp, err := r.provider.Chat(ctx, messages, nil)
	if err != nil {
		return r.agents[0], nil
	}

	agentName := r.parseResponse(resp.Content)
	if agent := r.findAgent(agentName); agent != nil {
		return agent, nil
	}

	return r.agents[0], nil
}

func (r *Router) parseResponse(content string) string {
	content = strings.TrimSpace(content)

	if strings.HasPrefix(content, "```") {
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)
	}

	var result struct {
		Agent string `json:"agent"`
	}
	if err := json.Unmarshal([]byte(content), &result); err == nil && result.Agent != "" {
		return result.Agent
	}

	for _, a := range r.agents {
		if strings.Contains(content, a.Name) {
			return a.Name
		}
	}

	return ""
}

func (r *Router) findAgent(name string) *AgentDef {
	for _, a := range r.agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}
