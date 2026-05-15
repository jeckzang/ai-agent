# AI Agent 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 构建一个基于 Go 的 CLI AI Agent，采用 Plan-and-Execute 模式，通过 Ollama 调用 LLM，在 Docker 容器中执行 Linux 命令完成任务。

**Architecture:** 单进程分层架构。CLI 层接收用户输入，Agent 引擎编排 Plan-and-Execute 循环，通过统一 LLM 接口调用模型，通过 Tool 接口在 Docker 容器内执行命令，三层记忆系统管理上下文和持久化。

**Tech Stack:** Go 1.22+, Ollama API, Docker Engine API, SQLite, Cobra CLI, Viper config

---

## 文件结构

```
ai-agent/
├── cmd/
│   └── agent/
│       └── main.go                  # 入口，CLI 初始化与启动
├── internal/
│   ├── config/
│   │   └── config.go               # 配置结构定义与加载
│   ├── llm/
│   │   ├── types.go                # 消息、响应等公共类型定义
│   │   ├── provider.go             # LLMProvider 接口与注册表
│   │   └── ollama/
│   │       └── ollama.go           # Ollama 适配器实现
│   ├── tool/
│   │   ├── tool.go                 # Tool 接口定义
│   │   └── shell/
│   │       └── shell.go            # Shell 工具实现
│   ├── docker/
│   │   └── runtime.go              # Docker 容器生命周期管理
│   ├── memory/
│   │   ├── types.go                # 记忆系统公共类型
│   │   ├── conversation.go         # 短期记忆：对话历史
│   │   ├── working.go              # 工作记忆：任务状态
│   │   └── store.go                # 持久化：SQLite 存储
│   ├── planner/
│   │   └── planner.go              # 规划器：调用 LLM 生成计划
│   ├── executor/
│   │   └── executor.go             # 执行器：执行单个步骤的 ReAct 循环
│   └── agent/
│       └── agent.go                # Agent 引擎：核心编排
├── configs/
│   └── default.yaml                # 默认配置文件
├── go.mod
└── go.sum
```

---

## Task 1: 项目初始化与配置系统

**Files:**
- Create: `go.mod`
- Create: `internal/config/config.go`
- Create: `configs/default.yaml`
- Create: `cmd/agent/main.go`（骨架）

- [ ] **Step 1: 初始化 Go module**

```bash
cd /Users/zhangzhen/sources/open-source/ai-agent
go mod init github.com/zhangzhen/ai-agent
```

- [ ] **Step 2: 创建配置结构定义**

创建 `internal/config/config.go`：

```go
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/viper"
)

type Config struct {
	LLM     LLMConfig     `mapstructure:"llm"`
	Docker  DockerConfig  `mapstructure:"docker"`
	Agent   AgentConfig   `mapstructure:"agent"`
	Storage StorageConfig `mapstructure:"storage"`
}

type LLMConfig struct {
	DefaultProvider string                    `mapstructure:"default_provider"`
	Providers       map[string]ProviderConfig `mapstructure:"providers"`
}

type ProviderConfig struct {
	BaseURL     string  `mapstructure:"base_url"`
	Model       string  `mapstructure:"model"`
	Temperature float64 `mapstructure:"temperature"`
	MaxTokens   int     `mapstructure:"max_tokens"`
	APIKey      string  `mapstructure:"api_key"`
}

type DockerConfig struct {
	Image          string `mapstructure:"image"`
	Workdir        string `mapstructure:"workdir"`
	HostMount      string `mapstructure:"host_mount"`
	Network        string `mapstructure:"network"`
	Memory         string `mapstructure:"memory"`
	CPU            string `mapstructure:"cpu"`
	CommandTimeout int    `mapstructure:"command_timeout"`
	OutputMaxSize  int    `mapstructure:"output_max_size"`
}

type AgentConfig struct {
	MaxSteps     int `mapstructure:"max_steps"`
	MaxStepIters int `mapstructure:"max_step_iters"`
	MaxReplans   int `mapstructure:"max_replans"`
}

type StorageConfig struct {
	DBPath string `mapstructure:"db_path"`
}

func Load() (*Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("get home dir: %w", err)
	}

	configDir := filepath.Join(home, ".ai-agent")
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return nil, fmt.Errorf("create config dir: %w", err)
	}

	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(configDir)
	viper.AddConfigPath("./configs")

	setDefaults()

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("read config: %w", err)
		}
	}

	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	// 展开 ~ 路径
	if cfg.Storage.DBPath == "~/.ai-agent/data.db" {
		cfg.Storage.DBPath = filepath.Join(home, ".ai-agent", "data.db")
	}

	return &cfg, nil
}

func setDefaults() {
	viper.SetDefault("llm.default_provider", "ollama")
	viper.SetDefault("llm.providers.ollama.base_url", "http://localhost:11434")
	viper.SetDefault("llm.providers.ollama.model", "qwen2.5:14b")
	viper.SetDefault("llm.providers.ollama.temperature", 0.7)
	viper.SetDefault("llm.providers.ollama.max_tokens", 4096)

	viper.SetDefault("docker.image", "ubuntu:22.04")
	viper.SetDefault("docker.workdir", "/workspace")
	viper.SetDefault("docker.host_mount", "")
	viper.SetDefault("docker.network", "none")
	viper.SetDefault("docker.memory", "512m")
	viper.SetDefault("docker.cpu", "1.0")
	viper.SetDefault("docker.command_timeout", 60)
	viper.SetDefault("docker.output_max_size", 10240)

	viper.SetDefault("agent.max_steps", 20)
	viper.SetDefault("agent.max_step_iters", 10)
	viper.SetDefault("agent.max_replans", 3)

	viper.SetDefault("storage.db_path", "~/.ai-agent/data.db")
}
```

- [ ] **Step 3: 创建默认配置文件**

创建 `configs/default.yaml`：

```yaml
llm:
  default_provider: ollama
  providers:
    ollama:
      base_url: "http://localhost:11434"
      model: "qwen2.5:14b"
      temperature: 0.7
      max_tokens: 4096

docker:
  image: "ubuntu:22.04"
  workdir: "/workspace"
  host_mount: ""
  network: "none"
  memory: "512m"
  cpu: "1.0"
  command_timeout: 60
  output_max_size: 10240

agent:
  max_steps: 20
  max_step_iters: 10
  max_replans: 3

storage:
  db_path: "~/.ai-agent/data.db"
```

- [ ] **Step 4: 创建 main.go 骨架**

创建 `cmd/agent/main.go`：

```go
package main

import (
	"fmt"
	"os"

	"github.com/zhangzhen/ai-agent/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("AI Agent v0.1.0\n")
	fmt.Printf("Model: %s/%s | Docker: %s\n",
		cfg.LLM.DefaultProvider,
		cfg.LLM.Providers[cfg.LLM.DefaultProvider].Model,
		cfg.Docker.Image,
	)
}
```

- [ ] **Step 5: 安装依赖并验证编译**

```bash
cd /Users/zhangzhen/sources/open-source/ai-agent
go get github.com/spf13/viper
go mod tidy
go build ./cmd/agent/
```

预期：编译成功，无报错。

- [ ] **Step 6: 提交**

```bash
git add go.mod go.sum cmd/ internal/config/ configs/
git commit -m "feat: 初始化项目结构与配置系统"
```

---

## Task 2: LLM 类型定义与 Provider 接口

**Files:**
- Create: `internal/llm/types.go`
- Create: `internal/llm/provider.go`

- [ ] **Step 1: 创建公共类型定义**

创建 `internal/llm/types.go`：

```go
package llm

import "encoding/json"

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type ToolDef struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Parameters  JSONSchema `json:"parameters"`
}

type JSONSchema struct {
	Type       string                `json:"type"`
	Properties map[string]SchemaItem `json:"properties,omitempty"`
	Required   []string              `json:"required,omitempty"`
}

type SchemaItem struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

type Response struct {
	Content   string     `json:"content"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	Usage     TokenUsage `json:"usage"`
}

type TokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}
```

- [ ] **Step 2: 创建 Provider 接口与注册表**

创建 `internal/llm/provider.go`：

```go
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
```

- [ ] **Step 3: 验证编译**

```bash
go build ./internal/llm/
```

预期：编译成功。

- [ ] **Step 4: 提交**

```bash
git add internal/llm/
git commit -m "feat: 定义 LLM 类型与 Provider 接口"
```

---

## Task 3: Ollama 适配器

**Files:**
- Create: `internal/llm/ollama/ollama.go`

- [ ] **Step 1: 实现 Ollama Provider**

创建 `internal/llm/ollama/ollama.go`：

```go
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/llm"
)

func init() {
	llm.Register("ollama", NewProvider)
}

type Provider struct {
	baseURL     string
	model       string
	temperature float64
	maxTokens   int
	client      *http.Client
}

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

// Ollama API 请求/响应结构
type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Tools       []chatTool    `json:"tools,omitempty"`
	Stream      bool          `json:"stream"`
	Options     chatOptions   `json:"options,omitempty"`
}

type chatOptions struct {
	Temperature float64 `json:"temperature,omitempty"`
	NumPredict  int     `json:"num_predict,omitempty"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type chatTool struct {
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

type chatFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  llm.JSONSchema `json:"parameters"`
}

type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatFunctionCall `json:"function"`
}

type chatFunctionCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type chatResponse struct {
	Message chatMessage `json:"message"`
	Done    bool        `json:"done"`
	Metrics struct {
		PromptEvalCount int `json:"prompt_eval_count"`
		EvalCount       int `json:"eval_count"`
	} `json:"metrics"`
}

func (p *Provider) Chat(ctx context.Context, messages []llm.Message, tools []llm.ToolDef) (*llm.Response, error) {
	reqBody := chatRequest{
		Model:    p.model,
		Messages: convertMessages(messages),
		Tools:    convertTools(tools),
		Stream:   false,
		Options: chatOptions{
			Temperature: p.temperature,
			NumPredict:  p.maxTokens,
		},
	}

	jsonData, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	url := fmt.Sprintf("%s/api/chat", p.baseURL)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(jsonData))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama API error (status %d): %s", resp.StatusCode, string(body))
	}

	var chatResp chatResponse
	if err := json.NewDecoder(resp.Body).Decode(&chatResp); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return convertResponse(&chatResp), nil
}

func convertMessages(msgs []llm.Message) []chatMessage {
	result := make([]chatMessage, 0, len(msgs))
	for _, msg := range msgs {
		cm := chatMessage{
			Role:    string(msg.Role),
			Content: msg.Content,
		}
		if msg.ToolCallID != "" {
			cm.ToolCallID = msg.ToolCallID
		}
		if len(msg.ToolCalls) > 0 {
			for _, tc := range msg.ToolCalls {
				cm.ToolCalls = append(cm.ToolCalls, chatToolCall{
					ID:   tc.ID,
					Type: "function",
					Function: chatFunctionCall{
						Name:      tc.Name,
						Arguments: tc.Args,
					},
				})
			}
		}
		result = append(result, cm)
	}
	return result
}

func convertTools(tools []llm.ToolDef) []chatTool {
	result := make([]chatTool, 0, len(tools))
	for _, t := range tools {
		result = append(result, chatTool{
			Type: "function",
			Function: chatFunction{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}
	return result
}

func convertResponse(resp *chatResponse) *llm.Response {
	result := &llm.Response{
		Content: resp.Message.Content,
		Usage: llm.TokenUsage{
			PromptTokens:     resp.Metrics.PromptEvalCount,
			CompletionTokens: resp.Metrics.EvalCount,
			TotalTokens:      resp.Metrics.PromptEvalCount + resp.Metrics.EvalCount,
		},
	}

	for _, tc := range resp.Message.ToolCalls {
		result.ToolCalls = append(result.ToolCalls, llm.ToolCall{
			ID:   tc.ID,
			Name: tc.Function.Name,
			Args: tc.Function.Arguments,
		})
	}

	return result
}
```

- [ ] **Step 2: 验证编译**

```bash
go build ./internal/llm/ollama/
```

预期：编译成功。

- [ ] **Step 3: 提交**

```bash
git add internal/llm/ollama/
git commit -m "feat: 实现 Ollama LLM 适配器"
```

---

## Task 4: Docker 运行时

**Files:**
- Create: `internal/docker/runtime.go`

- [ ] **Step 1: 实现 Docker 运行时**

创建 `internal/docker/runtime.go`：

```go
package docker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"

	"github.com/zhangzhen/ai-agent/internal/config"
)

type Runtime struct {
	client         *client.Client
	cfg            config.DockerConfig
	commandTimeout time.Duration
}

type ExecResult struct {
	Output   string
	Error    string
	ExitCode int
}

func NewRuntime(cfg config.DockerConfig) (*Runtime, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, fmt.Errorf("create docker client: %w", err)
	}

	return &Runtime{
		client:         cli,
		cfg:            cfg,
		commandTimeout: time.Duration(cfg.CommandTimeout) * time.Second,
	}, nil
}

func (r *Runtime) CreateContainer(ctx context.Context) (string, error) {
	containerCfg := &container.Config{
		Image:      r.cfg.Image,
		Cmd:        []string{"sleep", "infinity"},
		WorkingDir: r.cfg.Workdir,
	}

	hostCfg := &container.HostConfig{}

	// 资源限制
	if r.cfg.Memory != "" {
		memBytes, err := parseMemory(r.cfg.Memory)
		if err == nil {
			hostCfg.Resources.Memory = memBytes
		}
	}

	// 网络模式
	if r.cfg.Network != "" {
		hostCfg.NetworkMode = container.NetworkMode(r.cfg.Network)
	}

	// 挂载宿主机目录
	if r.cfg.HostMount != "" {
		hostCfg.Binds = []string{
			fmt.Sprintf("%s:%s", r.cfg.HostMount, r.cfg.Workdir),
		}
	}

	resp, err := r.client.ContainerCreate(ctx, containerCfg, hostCfg, nil, nil, "")
	if err != nil {
		return "", fmt.Errorf("create container: %w", err)
	}

	if err := r.client.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		return "", fmt.Errorf("start container: %w", err)
	}

	return resp.ID, nil
}

func (r *Runtime) Exec(ctx context.Context, containerID string, command string, workdir string) (*ExecResult, error) {
	if workdir == "" {
		workdir = r.cfg.Workdir
	}

	execCfg := container.ExecOptions{
		Cmd:          []string{"sh", "-c", command},
		WorkingDir:   workdir,
		AttachStdout: true,
		AttachStderr: true,
	}

	execResp, err := r.client.ContainerExecCreate(ctx, containerID, execCfg)
	if err != nil {
		return nil, fmt.Errorf("create exec: %w", err)
	}

	// 带超时的上下文
	execCtx, cancel := context.WithTimeout(ctx, r.commandTimeout)
	defer cancel()

	attachResp, err := r.client.ContainerExecAttach(execCtx, execResp.ID, container.ExecAttachOptions{})
	if err != nil {
		return nil, fmt.Errorf("attach exec: %w", err)
	}
	defer attachResp.Close()

	// 读取 stdout 和 stderr
	var stdout, stderr bytes.Buffer
	_, err = stdcopy.StdCopy(&stdout, &stderr, attachResp.Reader)
	if err != nil {
		return nil, fmt.Errorf("read exec output: %w", err)
	}

	// 获取退出码
	inspectResp, err := r.client.ContainerExecInspect(ctx, execResp.ID)
	if err != nil {
		return nil, fmt.Errorf("inspect exec: %w", err)
	}

	result := &ExecResult{
		Output:   truncateOutput(stdout.String(), r.cfg.OutputMaxSize),
		Error:    truncateOutput(stderr.String(), r.cfg.OutputMaxSize),
		ExitCode: inspectResp.ExitCode,
	}

	return result, nil
}

func (r *Runtime) DestroyContainer(ctx context.Context, containerID string) error {
	return r.client.ContainerRemove(ctx, containerID, container.RemoveOptions{Force: true})
}

func (r *Runtime) Close() error {
	return r.client.Close()
}

func truncateOutput(s string, maxSize int) string {
	if maxSize <= 0 || len(s) <= maxSize {
		return s
	}
	return s[:maxSize] + "\n...[output truncated]"
}

func parseMemory(s string) (int64, error) {
	if len(s) < 2 {
		return 0, fmt.Errorf("invalid memory format: %s", s)
	}

	unit := s[len(s)-1]
	numStr := s[:len(s)-1]

	var multiplier int64
	switch unit {
	case 'm', 'M':
		multiplier = 1024 * 1024
	case 'g', 'G':
		multiplier = 1024 * 1024 * 1024
	default:
		return 0, fmt.Errorf("unknown memory unit: %c", unit)
	}

	var num int64
	_, err := fmt.Sscanf(numStr, "%d", &num)
	if err != nil {
		return 0, err
	}

	return num * multiplier, nil
}
```

- [ ] **Step 2: 安装 Docker 依赖并验证编译**

```bash
go get github.com/docker/docker/client
go get github.com/docker/docker/api/types/container
go mod tidy
go build ./internal/docker/
```

预期：编译成功。

- [ ] **Step 3: 提交**

```bash
git add internal/docker/ go.mod go.sum
git commit -m "feat: 实现 Docker 容器运行时管理"
```

---

## Task 5: Tool 接口与 Shell 工具

**Files:**
- Create: `internal/tool/tool.go`
- Create: `internal/tool/shell/shell.go`

- [ ] **Step 1: 定义 Tool 接口**

创建 `internal/tool/tool.go`：

```go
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
```

- [ ] **Step 2: 实现 Shell 工具**

创建 `internal/tool/shell/shell.go`：

```go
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
		return nil, fmt.Errorf("parse shell args: %w", err)
	}

	if shellArgs.Command == "" {
		return &tool.Result{
			Error:    "command is required",
			ExitCode: 1,
		}, nil
	}

	execResult, err := s.runtime.Exec(ctx, s.containerID, shellArgs.Command, shellArgs.Workdir)
	if err != nil {
		return nil, fmt.Errorf("execute command: %w", err)
	}

	return &tool.Result{
		Output:   execResult.Output,
		Error:    execResult.Error,
		ExitCode: execResult.ExitCode,
	}, nil
}
```

- [ ] **Step 3: 验证编译**

```bash
go build ./internal/tool/...
```

预期：编译成功。

- [ ] **Step 4: 提交**

```bash
git add internal/tool/
git commit -m "feat: 实现 Tool 接口与 Shell 工具"
```

---

## Task 6: 记忆系统

**Files:**
- Create: `internal/memory/types.go`
- Create: `internal/memory/conversation.go`
- Create: `internal/memory/working.go`
- Create: `internal/memory/store.go`

- [ ] **Step 1: 定义记忆系统类型**

创建 `internal/memory/types.go`：

```go
package memory

import "time"

type TaskRecord struct {
	ID         string    `json:"id"`
	Goal       string    `json:"goal"`
	Status     string    `json:"status"` // running / completed / failed
	Plan       string    `json:"plan"`   // JSON
	Result     string    `json:"result"`
	CreatedAt  time.Time `json:"created_at"`
	FinishedAt time.Time `json:"finished_at"`
}

type StepRecord struct {
	ID          string    `json:"id"`
	TaskID      string    `json:"task_id"`
	StepIndex   int       `json:"step_index"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Result      string    `json:"result"`
	Commands    string    `json:"commands"` // JSON
	CreatedAt   time.Time `json:"created_at"`
	FinishedAt  time.Time `json:"finished_at"`
}
```

- [ ] **Step 2: 实现短期记忆（对话历史）**

创建 `internal/memory/conversation.go`：

```go
package memory

import "github.com/zhangzhen/ai-agent/internal/llm"

type Conversation struct {
	messages []llm.Message
	maxLen   int
}

func NewConversation(maxLen int) *Conversation {
	if maxLen <= 0 {
		maxLen = 50
	}
	return &Conversation{
		messages: make([]llm.Message, 0),
		maxLen:   maxLen,
	}
}

func (c *Conversation) Add(msg llm.Message) {
	c.messages = append(c.messages, msg)
}

func (c *Conversation) GetMessages() []llm.Message {
	return c.messages
}

func (c *Conversation) Reset() {
	c.messages = c.messages[:0]
}

func (c *Conversation) Len() int {
	return len(c.messages)
}

// NeedsSummary 判断是否需要对早期消息进行压缩
func (c *Conversation) NeedsSummary() bool {
	return len(c.messages) > c.maxLen
}

// GetEarlyMessages 返回前半部分消息（用于摘要）
func (c *Conversation) GetEarlyMessages(count int) []llm.Message {
	if count > len(c.messages) {
		count = len(c.messages)
	}
	return c.messages[:count]
}

// CompactWithSummary 用摘要消息替换早期消息
func (c *Conversation) CompactWithSummary(summary string, keepRecent int) {
	if keepRecent >= len(c.messages) {
		return
	}
	recent := c.messages[len(c.messages)-keepRecent:]
	c.messages = make([]llm.Message, 0, keepRecent+1)
	c.messages = append(c.messages, llm.Message{
		Role:    llm.RoleSystem,
		Content: "[对话历史摘要] " + summary,
	})
	c.messages = append(c.messages, recent...)
}
```

- [ ] **Step 3: 实现工作记忆**

创建 `internal/memory/working.go`：

```go
package memory

import "time"

type WorkingState struct {
	TaskGoal    string
	Plan        *Plan
	CurrentStep int
	StepResults []StepResult
	Variables   map[string]string
}

type Plan struct {
	Steps    []PlanStep
	Created  time.Time
	Revision int
}

type PlanStep struct {
	Index       int
	Description string
	Status      string // pending / running / done / failed
	Result      string
}

type StepResult struct {
	StepIndex   int
	Description string
	Result      string
	Success     bool
}

func NewWorkingState(goal string) *WorkingState {
	return &WorkingState{
		TaskGoal:    goal,
		StepResults: make([]StepResult, 0),
		Variables:   make(map[string]string),
	}
}

func (w *WorkingState) SetPlan(plan *Plan) {
	w.Plan = plan
	w.CurrentStep = 0
}

func (w *WorkingState) CompleteStep(result string, success bool) {
	if w.Plan == nil || w.CurrentStep >= len(w.Plan.Steps) {
		return
	}

	step := &w.Plan.Steps[w.CurrentStep]
	if success {
		step.Status = "done"
	} else {
		step.Status = "failed"
	}
	step.Result = result

	w.StepResults = append(w.StepResults, StepResult{
		StepIndex:   w.CurrentStep,
		Description: step.Description,
		Result:      result,
		Success:     success,
	})

	w.CurrentStep++
}

func (w *WorkingState) GetCurrentStep() *PlanStep {
	if w.Plan == nil || w.CurrentStep >= len(w.Plan.Steps) {
		return nil
	}
	return &w.Plan.Steps[w.CurrentStep]
}

func (w *WorkingState) SetVariable(key, value string) {
	w.Variables[key] = value
}

func (w *WorkingState) GetVariable(key string) string {
	return w.Variables[key]
}

// Summary 生成工作记忆的文本摘要，用于注入到 prompt 中
func (w *WorkingState) Summary() string {
	s := "## 任务目标\n" + w.TaskGoal + "\n\n"

	if w.Plan != nil {
		s += "## 当前计划\n"
		for i, step := range w.Plan.Steps {
			status := step.Status
			if status == "" {
				status = "pending"
			}
			s += "  " + itoa(i+1) + ". [" + status + "] " + step.Description + "\n"
		}
		s += "\n"
	}

	if len(w.StepResults) > 0 {
		s += "## 已完成步骤结果\n"
		for _, r := range w.StepResults {
			s += "  Step " + itoa(r.StepIndex+1) + ": " + r.Result + "\n"
		}
		s += "\n"
	}

	return s
}

func itoa(i int) string {
	return fmt.Sprintf("%d", i)
}
```

注意：需要在文件顶部加入 `import "fmt"`。完整的 import 块为：

```go
import (
	"fmt"
	"time"
)
```

- [ ] **Step 4: 实现持久化存储**

创建 `internal/memory/store.go`：

```go
package memory

import (
	"database/sql"
	"fmt"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	db *sql.DB
}

func NewStore(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}

	return store, nil
}

func (s *Store) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS tasks (
		id          TEXT PRIMARY KEY,
		goal        TEXT NOT NULL,
		status      TEXT NOT NULL,
		plan        TEXT,
		result      TEXT,
		created_at  DATETIME,
		finished_at DATETIME
	);

	CREATE TABLE IF NOT EXISTS task_steps (
		id          TEXT PRIMARY KEY,
		task_id     TEXT REFERENCES tasks(id),
		step_index  INTEGER,
		description TEXT,
		status      TEXT,
		result      TEXT,
		commands    TEXT,
		created_at  DATETIME,
		finished_at DATETIME
	);

	CREATE TABLE IF NOT EXISTS conversations (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		task_id    TEXT REFERENCES tasks(id),
		step_index INTEGER,
		role       TEXT,
		content    TEXT,
		created_at DATETIME
	);`

	_, err := s.db.Exec(schema)
	return err
}

func (s *Store) SaveTask(task *TaskRecord) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO tasks (id, goal, status, plan, result, created_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.Goal, task.Status, task.Plan, task.Result, task.CreatedAt, task.FinishedAt,
	)
	return err
}

func (s *Store) SaveStep(step *StepRecord) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO task_steps (id, task_id, step_index, description, status, result, commands, created_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		step.ID, step.TaskID, step.StepIndex, step.Description, step.Status, step.Result, step.Commands, step.CreatedAt, step.FinishedAt,
	)
	return err
}

func (s *Store) SaveConversation(taskID string, stepIndex int, role string, content string) error {
	_, err := s.db.Exec(
		`INSERT INTO conversations (task_id, step_index, role, content, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		taskID, stepIndex, role, content, time.Now(),
	)
	return err
}

func (s *Store) GetTask(id string) (*TaskRecord, error) {
	row := s.db.QueryRow(`SELECT id, goal, status, plan, result, created_at, finished_at FROM tasks WHERE id = ?`, id)

	var task TaskRecord
	err := row.Scan(&task.ID, &task.Goal, &task.Status, &task.Plan, &task.Result, &task.CreatedAt, &task.FinishedAt)
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (s *Store) ListTasks(limit int) ([]TaskRecord, error) {
	rows, err := s.db.Query(`SELECT id, goal, status, plan, result, created_at, finished_at FROM tasks ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tasks []TaskRecord
	for rows.Next() {
		var task TaskRecord
		if err := rows.Scan(&task.ID, &task.Goal, &task.Status, &task.Plan, &task.Result, &task.CreatedAt, &task.FinishedAt); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}
```

- [ ] **Step 5: 安装 SQLite 依赖并验证编译**

```bash
go get github.com/mattn/go-sqlite3
go mod tidy
go build ./internal/memory/
```

预期：编译成功。

- [ ] **Step 6: 提交**

```bash
git add internal/memory/ go.mod go.sum
git commit -m "feat: 实现三层记忆系统（对话、工作记忆、SQLite 持久化）"
```

---

## Task 7: 规划器

**Files:**
- Create: `internal/planner/planner.go`

- [ ] **Step 1: 实现规划器**

创建 `internal/planner/planner.go`：

```go
package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
)

type Planner struct {
	provider llm.Provider
}

func New(provider llm.Provider) *Planner {
	return &Planner{provider: provider}
}

const planSystemPrompt = `你是一个任务规划助手。你的职责是将用户的任务分解为清晰、可执行的步骤计划。

要求：
1. 每个步骤必须是具体、可操作的，描述清楚要做什么。
2. 步骤之间应该有逻辑顺序。
3. 每个步骤应该可以通过执行 shell 命令来完成。
4. 步骤数量应合理，不要过于细碎也不要过于笼统。

请以 JSON 格式返回计划，格式如下：
{
  "steps": [
    {"description": "步骤1的描述"},
    {"description": "步骤2的描述"}
  ]
}

只返回 JSON，不要包含其他内容。`

const replanSystemPrompt = `你是一个任务规划助手。之前的计划执行中遇到了问题，你需要根据已完成的步骤和失败原因，重新规划剩余的步骤。

要求：
1. 参考已完成步骤的结果，不要重复已经完成的工作。
2. 根据失败原因调整策略。
3. 每个步骤必须是具体、可操作的。

请以 JSON 格式返回新计划，格式如下：
{
  "steps": [
    {"description": "步骤1的描述"},
    {"description": "步骤2的描述"}
  ]
}

只返回 JSON，不要包含其他内容。`

type planResponse struct {
	Steps []struct {
		Description string `json:"description"`
	} `json:"steps"`
}

func (p *Planner) CreatePlan(ctx context.Context, goal string) (*memory.Plan, error) {
	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: planSystemPrompt},
		{Role: llm.RoleUser, Content: "请为以下任务制定执行计划：\n\n" + goal},
	}

	resp, err := p.provider.Chat(ctx, messages, nil)
	if err != nil {
		return nil, fmt.Errorf("call LLM for plan: %w", err)
	}

	return parsePlanResponse(resp.Content)
}

func (p *Planner) Replan(ctx context.Context, state *memory.WorkingState, failReason string) (*memory.Plan, error) {
	context := "## 原始任务\n" + state.TaskGoal + "\n\n"
	context += state.Summary()
	context += "## 失败原因\n" + failReason + "\n"

	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: replanSystemPrompt},
		{Role: llm.RoleUser, Content: context + "\n请重新规划剩余步骤。"},
	}

	resp, err := p.provider.Chat(ctx, messages, nil)
	if err != nil {
		return nil, fmt.Errorf("call LLM for replan: %w", err)
	}

	plan, err := parsePlanResponse(resp.Content)
	if err != nil {
		return nil, err
	}
	plan.Revision = state.Plan.Revision + 1

	return plan, nil
}

func parsePlanResponse(content string) (*memory.Plan, error) {
	// 尝试从 LLM 响应中提取 JSON
	content = strings.TrimSpace(content)

	// 如果被 markdown 代码块包裹，去掉
	if strings.HasPrefix(content, "```json") {
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)
	} else if strings.HasPrefix(content, "```") {
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)
	}

	var planResp planResponse
	if err := json.Unmarshal([]byte(content), &planResp); err != nil {
		return nil, fmt.Errorf("parse plan JSON: %w (content: %s)", err, content)
	}

	if len(planResp.Steps) == 0 {
		return nil, fmt.Errorf("plan has no steps")
	}

	plan := &memory.Plan{
		Steps: make([]memory.PlanStep, 0, len(planResp.Steps)),
	}

	for i, s := range planResp.Steps {
		plan.Steps = append(plan.Steps, memory.PlanStep{
			Index:       i,
			Description: s.Description,
			Status:      "pending",
		})
	}

	return plan, nil
}
```

- [ ] **Step 2: 验证编译**

```bash
go build ./internal/planner/
```

预期：编译成功。

- [ ] **Step 3: 提交**

```bash
git add internal/planner/
git commit -m "feat: 实现任务规划器（支持规划与重规划）"
```

---

## Task 8: 执行器

**Files:**
- Create: `internal/executor/executor.go`

- [ ] **Step 1: 实现执行器**

创建 `internal/executor/executor.go`：

```go
package executor

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/tool"
)

type Executor struct {
	provider     llm.Provider
	tools        []tool.Tool
	maxIters     int
	conversation *memory.Conversation
}

func New(provider llm.Provider, tools []tool.Tool, maxIters int) *Executor {
	return &Executor{
		provider:     provider,
		tools:        tools,
		maxIters:     maxIters,
		conversation: memory.NewConversation(50),
	}
}

const stepSystemPrompt = `你是一个任务执行助手。你正在执行一个多步骤计划中的某个步骤。

你可以使用 shell 工具来执行 Linux 命令。请根据步骤描述，执行必要的命令来完成这个步骤。

规则：
1. 一次只执行一条命令，观察结果后再决定下一步。
2. 如果命令失败，分析原因并尝试修复。
3. 完成步骤目标后，用普通文本回复步骤完成的总结（不调用工具）。
4. 如果确定无法完成步骤，回复以 "STEP_FAILED:" 开头，说明原因。`

func (e *Executor) ExecuteStep(ctx context.Context, state *memory.WorkingState) (string, bool, error) {
	step := state.GetCurrentStep()
	if step == nil {
		return "", false, fmt.Errorf("no current step to execute")
	}

	step.Status = "running"

	// 重置对话，注入上下文
	e.conversation.Reset()
	e.conversation.Add(llm.Message{
		Role:    llm.RoleSystem,
		Content: stepSystemPrompt,
	})
	e.conversation.Add(llm.Message{
		Role:    llm.RoleSystem,
		Content: state.Summary(),
	})
	e.conversation.Add(llm.Message{
		Role:    llm.RoleUser,
		Content: fmt.Sprintf("请执行当前步骤：%s", step.Description),
	})

	// 构建工具定义
	toolDefs := make([]llm.ToolDef, 0, len(e.tools))
	toolMap := make(map[string]tool.Tool)
	for _, t := range e.tools {
		toolDefs = append(toolDefs, t.Definition())
		toolMap[t.Name()] = t
	}

	// ReAct 循环
	for iter := 0; iter < e.maxIters; iter++ {
		resp, err := e.provider.Chat(ctx, e.conversation.GetMessages(), toolDefs)
		if err != nil {
			return "", false, fmt.Errorf("LLM call failed at iter %d: %w", iter, err)
		}

		// 如果没有工具调用，说明 LLM 认为步骤完成（或失败）
		if len(resp.ToolCalls) == 0 {
			e.conversation.Add(llm.Message{
				Role:    llm.RoleAssistant,
				Content: resp.Content,
			})

			// 检查是否是失败
			if len(resp.Content) > 12 && resp.Content[:12] == "STEP_FAILED:" {
				return resp.Content[12:], false, nil
			}

			return resp.Content, true, nil
		}

		// 有工具调用，执行工具
		e.conversation.Add(llm.Message{
			Role:      llm.RoleAssistant,
			Content:   resp.Content,
			ToolCalls: resp.ToolCalls,
		})

		for _, tc := range resp.ToolCalls {
			t, ok := toolMap[tc.Name]
			if !ok {
				e.conversation.Add(llm.Message{
					Role:       llm.RoleTool,
					Content:    fmt.Sprintf("错误：未知工具 '%s'", tc.Name),
					ToolCallID: tc.ID,
				})
				continue
			}

			result, err := t.Execute(ctx, tc.Args)
			if err != nil {
				e.conversation.Add(llm.Message{
					Role:       llm.RoleTool,
					Content:    fmt.Sprintf("工具执行错误：%v", err),
					ToolCallID: tc.ID,
				})
				continue
			}

			// 格式化工具结果
			resultContent := formatToolResult(result)
			e.conversation.Add(llm.Message{
				Role:       llm.RoleTool,
				Content:    resultContent,
				ToolCallID: tc.ID,
			})
		}
	}

	return "步骤执行超过最大迭代次数", false, nil
}

func (e *Executor) GetConversation() *memory.Conversation {
	return e.conversation
}

func formatToolResult(result *tool.Result) string {
	output := ""
	if result.Output != "" {
		output += "stdout:\n" + result.Output
	}
	if result.Error != "" {
		if output != "" {
			output += "\n"
		}
		output += "stderr:\n" + result.Error
	}
	if output == "" {
		output = "(no output)"
	}

	exitInfo := fmt.Sprintf("\n[exit code: %d]", result.ExitCode)
	return output + exitInfo
}

// FormatStepCommands 从对话历史中提取已执行的命令列表（JSON 格式）
func (e *Executor) FormatStepCommands() string {
	var commands []string
	for _, msg := range e.conversation.GetMessages() {
		for _, tc := range msg.ToolCalls {
			if tc.Name == "shell" {
				var args struct {
					Command string `json:"command"`
				}
				if err := json.Unmarshal(tc.Args, &args); err == nil {
					commands = append(commands, args.Command)
				}
			}
		}
	}
	data, _ := json.Marshal(commands)
	return string(data)
}
```

- [ ] **Step 2: 验证编译**

```bash
go build ./internal/executor/
```

预期：编译成功。

- [ ] **Step 3: 提交**

```bash
git add internal/executor/
git commit -m "feat: 实现步骤执行器（ReAct 循环）"
```

---

## Task 9: Agent 引擎

**Files:**
- Create: `internal/agent/agent.go`

- [ ] **Step 1: 实现 Agent 引擎**

创建 `internal/agent/agent.go`：

```go
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/docker"
	"github.com/zhangzhen/ai-agent/internal/executor"
	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/planner"
	"github.com/zhangzhen/ai-agent/internal/tool"
	"github.com/zhangzhen/ai-agent/internal/tool/shell"
)

// EventType 定义事件类型，用于向 CLI 层报告进度
type EventType int

const (
	EventPlanCreated EventType = iota
	EventStepStart
	EventStepToolCall
	EventStepToolResult
	EventStepDone
	EventStepFailed
	EventReplan
	EventTaskDone
	EventTaskFailed
)

type Event struct {
	Type    EventType
	Message string
	Data    interface{}
}

type EventHandler func(event Event)

type Agent struct {
	cfg      *config.Config
	provider llm.Provider
	runtime  *docker.Runtime
	store    *memory.Store
	planner  *planner.Planner
	onEvent  EventHandler
}

func New(cfg *config.Config, provider llm.Provider, runtime *docker.Runtime, store *memory.Store) *Agent {
	return &Agent{
		cfg:      cfg,
		provider: provider,
		runtime:  runtime,
		store:    store,
		planner:  planner.New(provider),
		onEvent:  func(e Event) {}, // 默认空处理
	}
}

func (a *Agent) SetEventHandler(handler EventHandler) {
	a.onEvent = handler
}

func (a *Agent) Run(ctx context.Context, goal string) (string, error) {
	taskID := uuid.New().String()
	now := time.Now()

	// 记录任务开始
	taskRecord := &memory.TaskRecord{
		ID:        taskID,
		Goal:      goal,
		Status:    "running",
		CreatedAt: now,
	}
	if err := a.store.SaveTask(taskRecord); err != nil {
		return "", fmt.Errorf("save task: %w", err)
	}

	// 创建 Docker 容器
	containerID, err := a.runtime.CreateContainer(ctx)
	if err != nil {
		a.failTask(taskRecord, fmt.Sprintf("创建容器失败: %v", err))
		return "", fmt.Errorf("create container: %w", err)
	}
	defer a.runtime.DestroyContainer(context.Background(), containerID)

	// 创建工具
	shellTool := shell.New(a.runtime, containerID)
	tools := []tool.Tool{shellTool}

	// 初始化工作记忆
	state := memory.NewWorkingState(goal)

	// 生成计划
	plan, err := a.planner.CreatePlan(ctx, goal)
	if err != nil {
		a.failTask(taskRecord, fmt.Sprintf("生成计划失败: %v", err))
		return "", fmt.Errorf("create plan: %w", err)
	}
	plan.Created = now
	state.SetPlan(plan)

	a.onEvent(Event{Type: EventPlanCreated, Message: "计划已生成", Data: plan})

	// 保存计划到任务记录
	planJSON, _ := json.Marshal(plan)
	taskRecord.Plan = string(planJSON)
	a.store.SaveTask(taskRecord)

	// 执行计划
	result, err := a.executePlan(ctx, state, tools)
	if err != nil {
		a.failTask(taskRecord, fmt.Sprintf("执行失败: %v", err))
		return "", err
	}

	// 标记任务完成
	taskRecord.Status = "completed"
	taskRecord.Result = result
	taskRecord.FinishedAt = time.Now()
	a.store.SaveTask(taskRecord)

	a.onEvent(Event{Type: EventTaskDone, Message: result})
	return result, nil
}

func (a *Agent) executePlan(ctx context.Context, state *memory.WorkingState, tools []tool.Tool) (string, error) {
	replanCount := 0

	for state.CurrentStep < len(state.Plan.Steps) {
		step := state.GetCurrentStep()
		a.onEvent(Event{
			Type:    EventStepStart,
			Message: fmt.Sprintf("Step %d: %s", step.Index+1, step.Description),
		})

		exec := executor.New(a.provider, tools, a.cfg.Agent.MaxStepIters)
		result, success, err := exec.ExecuteStep(ctx, state)
		if err != nil {
			return "", fmt.Errorf("execute step %d: %w", step.Index+1, err)
		}

		if success {
			state.CompleteStep(result, true)
			a.onEvent(Event{
				Type:    EventStepDone,
				Message: fmt.Sprintf("Step %d 完成: %s", step.Index+1, result),
			})
		} else {
			// 步骤失败，尝试重规划
			state.CompleteStep(result, false)
			a.onEvent(Event{
				Type:    EventStepFailed,
				Message: fmt.Sprintf("Step %d 失败: %s", step.Index+1, result),
			})

			replanCount++
			if replanCount > a.cfg.Agent.MaxReplans {
				return "", fmt.Errorf("超过最大重规划次数 (%d)", a.cfg.Agent.MaxReplans)
			}

			a.onEvent(Event{Type: EventReplan, Message: "正在重新规划..."})

			newPlan, err := a.planner.Replan(ctx, state, result)
			if err != nil {
				return "", fmt.Errorf("replan failed: %w", err)
			}
			newPlan.Created = time.Now()
			state.SetPlan(newPlan)

			a.onEvent(Event{Type: EventPlanCreated, Message: "新计划已生成", Data: newPlan})
		}

		// 安全检查：总步骤数
		if len(state.StepResults) >= a.cfg.Agent.MaxSteps {
			return "", fmt.Errorf("超过最大步骤数 (%d)", a.cfg.Agent.MaxSteps)
		}
	}

	// 生成最终总结
	return a.generateSummary(ctx, state)
}

func (a *Agent) generateSummary(ctx context.Context, state *memory.WorkingState) (string, error) {
	prompt := "请总结以下任务的执行结果：\n\n" + state.Summary() + "\n请用简洁的语言总结任务完成情况和关键结果。"

	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: "你是一个任务总结助手，请简洁地总结任务执行结果。"},
		{Role: llm.RoleUser, Content: prompt},
	}

	resp, err := a.provider.Chat(ctx, messages, nil)
	if err != nil {
		// 如果总结失败，返回简单的结果
		return fmt.Sprintf("任务完成。共执行 %d 个步骤。", len(state.StepResults)), nil
	}

	return resp.Content, nil
}

func (a *Agent) failTask(task *memory.TaskRecord, reason string) {
	task.Status = "failed"
	task.Result = reason
	task.FinishedAt = time.Now()
	a.store.SaveTask(task)
	a.onEvent(Event{Type: EventTaskFailed, Message: reason})
}
```

- [ ] **Step 2: 安装 uuid 依赖并验证编译**

```bash
go get github.com/google/uuid
go mod tidy
go build ./internal/agent/
```

预期：编译成功。

- [ ] **Step 3: 提交**

```bash
git add internal/agent/ go.mod go.sum
git commit -m "feat: 实现 Agent 引擎（Plan-and-Execute 核心循环）"
```

---

## Task 10: CLI 交互层

**Files:**
- Modify: `cmd/agent/main.go`

- [ ] **Step 1: 实现完整的 CLI 交互**

重写 `cmd/agent/main.go`：

```go
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/chzyer/readline"
	"github.com/fatih/color"

	"github.com/zhangzhen/ai-agent/internal/agent"
	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/docker"
	"github.com/zhangzhen/ai-agent/internal/llm"
	_ "github.com/zhangzhen/ai-agent/internal/llm/ollama"
	"github.com/zhangzhen/ai-agent/internal/memory"
)

var (
	titleColor   = color.New(color.FgCyan, color.Bold)
	infoColor    = color.New(color.FgHiBlack)
	stepColor    = color.New(color.FgGreen)
	toolColor    = color.New(color.FgYellow)
	errorColor   = color.New(color.FgRed)
	resultColor  = color.New(color.FgWhite, color.Bold)
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		errorColor.Fprintf(os.Stderr, "加载配置失败: %v\n", err)
		os.Exit(1)
	}

	// 初始化 LLM Provider
	providerName := cfg.LLM.DefaultProvider
	providerCfg, ok := cfg.LLM.Providers[providerName]
	if !ok {
		errorColor.Fprintf(os.Stderr, "未找到 LLM provider 配置: %s\n", providerName)
		os.Exit(1)
	}

	provider, err := llm.NewProvider(providerName, providerCfg)
	if err != nil {
		errorColor.Fprintf(os.Stderr, "初始化 LLM provider 失败: %v\n", err)
		os.Exit(1)
	}

	// 初始化 Docker Runtime
	runtime, err := docker.NewRuntime(cfg.Docker)
	if err != nil {
		errorColor.Fprintf(os.Stderr, "初始化 Docker 运行时失败: %v\n", err)
		os.Exit(1)
	}
	defer runtime.Close()

	// 初始化存储
	store, err := memory.NewStore(cfg.Storage.DBPath)
	if err != nil {
		errorColor.Fprintf(os.Stderr, "初始化存储失败: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	// 创建 Agent
	ag := agent.New(cfg, provider, runtime, store)
	ag.SetEventHandler(createEventHandler())

	// 打印欢迎信息
	titleColor.Println("AI Agent v0.1.0")
	infoColor.Printf("Model: %s/%s | Docker: %s\n\n",
		providerName, providerCfg.Model, cfg.Docker.Image)

	// 设置中断信号处理
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println("\n再见！")
		cancel()
		os.Exit(0)
	}()

	// 交互式输入
	rl, err := readline.NewEx(&readline.Config{
		Prompt:          "> ",
		HistoryFile:     os.ExpandEnv("$HOME/.ai-agent/history"),
		InterruptPrompt: "^C",
	})
	if err != nil {
		errorColor.Fprintf(os.Stderr, "初始化 readline 失败: %v\n", err)
		os.Exit(1)
	}
	defer rl.Close()

	for {
		line, err := rl.Readline()
		if err != nil {
			break
		}

		input := strings.TrimSpace(line)
		if input == "" {
			continue
		}

		if input == "exit" || input == "quit" {
			fmt.Println("再见！")
			break
		}

		fmt.Println()
		result, err := ag.Run(ctx, input)
		if err != nil {
			errorColor.Printf("\n任务执行失败: %v\n\n", err)
			continue
		}

		resultColor.Printf("\n📝 最终结果:\n")
		fmt.Printf("  %s\n\n", result)
	}
}

func createEventHandler() agent.EventHandler {
	return func(event agent.Event) {
		switch event.Type {
		case agent.EventPlanCreated:
			plan, ok := event.Data.(*memory.Plan)
			if ok {
				stepColor.Println("📋 生成计划：")
				for _, s := range plan.Steps {
					fmt.Printf("  Step %d: %s\n", s.Index+1, s.Description)
				}
				fmt.Println()
			}
		case agent.EventStepStart:
			stepColor.Printf("▶ 执行 %s\n", event.Message)
		case agent.EventStepToolCall:
			toolColor.Printf("  🔧 %s\n", event.Message)
		case agent.EventStepToolResult:
			infoColor.Printf("  %s\n", event.Message)
		case agent.EventStepDone:
			stepColor.Printf("  ✅ 完成\n")
		case agent.EventStepFailed:
			errorColor.Printf("  ❌ %s\n", event.Message)
		case agent.EventReplan:
			toolColor.Printf("🔄 %s\n", event.Message)
		case agent.EventTaskDone:
			// 由主循环处理
		case agent.EventTaskFailed:
			errorColor.Printf("❌ %s\n", event.Message)
		}
	}
}
```

- [ ] **Step 2: 安装 CLI 依赖并验证编译**

```bash
go get github.com/chzyer/readline
go get github.com/fatih/color
go get github.com/google/uuid
go mod tidy
go build ./cmd/agent/
```

预期：编译成功，生成 `agent` 可执行文件。

- [ ] **Step 3: 提交**

```bash
git add cmd/agent/ go.mod go.sum
git commit -m "feat: 实现 CLI 交互层"
```

---

## Task 11: 集成测试与修复

**Files:**
- 可能修复各模块中的编译问题

- [ ] **Step 1: 完整编译验证**

```bash
cd /Users/zhangzhen/sources/open-source/ai-agent
go build ./...
```

如果有编译错误，逐一修复。

- [ ] **Step 2: 构建可执行文件**

```bash
go build -o ai-agent ./cmd/agent/
```

预期：生成 `ai-agent` 可执行文件。

- [ ] **Step 3: 验证配置加载（无 Ollama 环境也应能启动到 prompt）**

```bash
./ai-agent
```

预期：打印版本信息，显示 `>` 提示符（如果 Docker 或 Ollama 不可用会在执行任务时报错，但启动不应崩溃）。

- [ ] **Step 4: 添加 .gitignore**

创建 `.gitignore`：

```
# 编译产物
ai-agent
*.exe

# IDE
.idea/
.vscode/
*.swp

# OS
.DS_Store
Thumbs.db
```

- [ ] **Step 5: 提交**

```bash
git add .gitignore
git commit -m "chore: 添加 .gitignore，完成集成验证"
```

---

## Task 12: 更新项目文档

**Files:**
- Modify: `README.md`
- Modify: `CLAUDE.md`

- [ ] **Step 1: 更新 README.md**

```markdown
# AI Agent

基于 Go 语言的 CLI AI Agent，采用 Plan-and-Execute 模式。

## 功能

- 接收用户任务，自动规划执行步骤
- 在 Docker 容器中安全执行 Linux 命令
- 三层记忆系统（对话、工作记忆、持久化）
- 支持多 LLM Provider（当前支持 Ollama）
- 失败自动重规划

## 前置要求

- Go 1.22+
- Docker Engine
- Ollama（运行中，且已下载模型）

## 安装

```bash
go build -o ai-agent ./cmd/agent/
```

## 使用

```bash
./ai-agent
```

启动后输入任务描述即可，Agent 会自动规划并执行。

## 配置

配置文件位于 `~/.ai-agent/config.yaml`，首次运行会使用默认配置。

详见 `configs/default.yaml` 了解所有可配置项。
```

- [ ] **Step 2: 更新 CLAUDE.md**

```markdown
# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

ai-agent — 基于 Go 的 CLI AI Agent，采用 Plan-and-Execute 模式，在 Docker 容器中执行任务。

## Build & Development Commands

- 构建: `go build -o ai-agent ./cmd/agent/`
- 编译检查: `go build ./...`
- 运行: `./ai-agent`
- 依赖整理: `go mod tidy`

## Architecture

单进程分层架构：

- `cmd/agent/` — CLI 入口
- `internal/agent/` — Agent 引擎，核心 Plan-and-Execute 循环
- `internal/planner/` — 规划器，调用 LLM 生成步骤计划
- `internal/executor/` — 执行器，单步骤内的 ReAct 循环
- `internal/llm/` — LLM Provider 统一接口与适配器
- `internal/tool/` — Tool 接口与实现（Shell 工具）
- `internal/docker/` — Docker 容器运行时管理
- `internal/memory/` — 三层记忆系统（对话、工作记忆、SQLite）
- `internal/config/` — 配置加载

## Key Design Decisions

- LLM 通过 interface + factory 注册机制实现多 Provider 支持
- 工具在 Docker 容器内执行，每个任务独立容器
- 步骤失败时自动触发 replan 机制
- 对话历史超长时自动摘要压缩
```

- [ ] **Step 3: 提交**

```bash
git add README.md CLAUDE.md
git commit -m "docs: 更新 README 和 CLAUDE.md"
```
