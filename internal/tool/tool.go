package tool

import (
	"context"
	"encoding/json"

	"github.com/zhangzhen/ai-agent/internal/llm"
)

type Result struct {
	Output   string `json:"output"`
	Error    string `json:"error,omitempty"`
	ExitCode int    `json:"exit_code"`
}

type Tool interface {
	Name() string
	Description() string
	Definition() llm.ToolDef
	Execute(ctx context.Context, args json.RawMessage) (*Result, error)
}
