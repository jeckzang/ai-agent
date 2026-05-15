package shell

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zhangzhen/ai-agent/internal/docker"
	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/tool"
)

type ShellTool struct {
	runtime     *docker.Runtime
	containerID string
}

type ShellArgs struct {
	Command string `json:"command"`
	Workdir string `json:"workdir,omitempty"`
}

func New(runtime *docker.Runtime, containerID string) *ShellTool {
	return &ShellTool{
		runtime:     runtime,
		containerID: containerID,
	}
}

func (s *ShellTool) Name() string {
	return "shell"
}

func (s *ShellTool) Description() string {
	return "在 Linux 环境中执行 shell 命令。可以运行任何有效的 shell 命令，用于文件操作、程序执行、系统管理等任务。"
}

func (s *ShellTool) Definition() llm.ToolDef {
	return llm.ToolDef{
		Name:        s.Name(),
		Description: s.Description(),
		Parameters: llm.JSONSchema{
			Type: "object",
			Properties: map[string]llm.SchemaItem{
				"command": {
					Type:        "string",
					Description: "要执行的 shell 命令",
				},
				"workdir": {
					Type:        "string",
					Description: "命令执行的工作目录（可选，默认为 /workspace）",
				},
			},
			Required: []string{"command"},
		},
	}
}

func (s *ShellTool) Execute(ctx context.Context, args json.RawMessage) (*tool.Result, error) {
	var shellArgs ShellArgs
	if err := json.Unmarshal(args, &shellArgs); err != nil {
		return nil, fmt.Errorf("parsing shell args: %w", err)
	}

	if shellArgs.Command == "" {
		return nil, fmt.Errorf("command must not be empty")
	}

	execResult, err := s.runtime.Exec(ctx, s.containerID, shellArgs.Command, shellArgs.Workdir)
	if err != nil {
		return nil, fmt.Errorf("executing command: %w", err)
	}

	return &tool.Result{
		Output:   execResult.Output,
		Error:    execResult.Error,
		ExitCode: execResult.ExitCode,
	}, nil
}
