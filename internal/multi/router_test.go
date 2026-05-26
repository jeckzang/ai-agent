package multi

import (
	"context"
	"testing"

	"github.com/zhangzhen/ai-agent/internal/llm"
)

// mockProvider returns a fixed response for testing.
type mockProvider struct {
	response string
}

func (m *mockProvider) Chat(ctx context.Context, messages []llm.Message, tools []llm.ToolDef) (*llm.Response, error) {
	return &llm.Response{Content: m.response}, nil
}

func TestRouter_NoAgents(t *testing.T) {
	router := NewRouter(nil, nil)
	agent, err := router.Route(context.Background(), "编写代码")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if agent != nil {
		t.Errorf("expected nil agent when no agents available")
	}
}

func TestRouter_SingleAgent_SkipsLLM(t *testing.T) {
	agents := []*AgentDef{{Name: "coder", Description: "编写代码"}}
	router := NewRouter(nil, agents) // nil provider — panics if called
	agent, err := router.Route(context.Background(), "任何步骤")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if agent == nil || agent.Name != "coder" {
		t.Errorf("expected 'coder', got %v", agent)
	}
}

func TestRouter_MultipleAgents_SelectsByLLM(t *testing.T) {
	agents := []*AgentDef{
		{Name: "coder", Description: "编写代码"},
		{Name: "reviewer", Description: "代码审查"},
	}
	provider := &mockProvider{response: `{"agent":"reviewer"}`}
	router := NewRouter(provider, agents)
	agent, err := router.Route(context.Background(), "审查代码质量")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if agent == nil || agent.Name != "reviewer" {
		t.Errorf("expected 'reviewer', got %v", agent)
	}
}

func TestRouter_InvalidLLMResponse_FallbackToFirst(t *testing.T) {
	agents := []*AgentDef{
		{Name: "coder", Description: "编写代码"},
		{Name: "reviewer", Description: "代码审查"},
	}
	provider := &mockProvider{response: `{"agent":"nonexistent"}`}
	router := NewRouter(provider, agents)
	agent, err := router.Route(context.Background(), "做点什么")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if agent == nil || agent.Name != "coder" {
		t.Errorf("expected fallback to 'coder', got %v", agent)
	}
}

func TestRouter_MalformedJSON_FallbackToFirst(t *testing.T) {
	agents := []*AgentDef{
		{Name: "coder", Description: "编写代码"},
		{Name: "reviewer", Description: "代码审查"},
	}
	provider := &mockProvider{response: `not json at all`}
	router := NewRouter(provider, agents)
	agent, err := router.Route(context.Background(), "做点什么")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if agent == nil || agent.Name != "coder" {
		t.Errorf("expected fallback to 'coder', got %v", agent)
	}
}
