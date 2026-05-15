package llm

import (
	"context"
	"fmt"

	"github.com/zhangzhen/ai-agent/internal/config"
)

type Provider interface {
	Chat(ctx context.Context, messages []Message, tools []ToolDef) (*Response, error)
}

type Factory func(cfg config.ProviderConfig) (Provider, error)

var registry = map[string]Factory{}

func Register(name string, factory Factory) {
	registry[name] = factory
}

func NewProvider(name string, cfg config.ProviderConfig) (Provider, error) {
	factory, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("unknown LLM provider: %s", name)
	}
	return factory(cfg)
}
