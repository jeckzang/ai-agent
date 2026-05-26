# 多专家 Agent 协作系统设计规格

## 概述

为 ai-agent 新增多专家 Agent 协作能力。用户通过声明式配置文件定义多个专家 Agent（如编码、测试、运维），每个 Agent 有独立的 system prompt、LLM 配置和工具集。执行任务时，Router 组件在运行时动态决定每个步骤由哪个 Agent 执行，形成串行流水线。

## 动机

单一 Agent 使用统一的 LLM 和 prompt 处理所有步骤，无法针对不同类型的子任务使用最合适的模型和专家提示。多专家协作允许：
- 编码步骤使用高能力模型 + 编码专用 prompt
- 测试步骤使用专门的测试 Agent
- 运维步骤使用运维专家 Agent
- 不同 Agent 可用不同成本/速度的模型

## 核心设计原则

1. **渐进兼容**：没有 agents 目录时行为完全不变
2. **声明式配置**：Agent 通过目录 + AGENT.md 文件定义
3. **串行流水线**：步骤顺序执行，每步由 Router 动态选择 Agent
4. **共享容器**：所有 Agent 共享同一个 Docker 执行环境

## Agent 定义格式

### 目录结构

```
~/.ai-agent/agents/
├── coder/
│   └── AGENT.md
├── reviewer/
│   └── AGENT.md
└── devops/
    └── AGENT.md
```

路径通过配置项 `agents.dir` 指定，默认为 `~/.ai-agent/agents/`。

### AGENT.md 格式

使用 YAML frontmatter + Markdown 正文（与 SKILL.md 格式风格一致）：

```markdown
---
name: coder
description: "擅长编写代码、实现功能、修复 bug"
llm:
  provider: ollama
  model: qwen3:32b
  temperature: 0.3
tools:
  - shell
---

你是一名资深软件工程师。你的任务是根据步骤要求编写高质量的代码。

## 工作原则
- 先理解需求，再动手编码
- 代码简洁、可读、可测试
- 遵循项目现有代码风格
```

### 字段说明

| 字段 | 必需 | 说明 |
|------|------|------|
| `name` | 是 | Agent 唯一标识 |
| `description` | 是 | 能力描述（供 Router 判断使用） |
| `llm.provider` | 否 | LLM 提供者，缺省使用全局默认 |
| `llm.model` | 否 | 模型名，缺省使用全局默认 |
| `llm.temperature` | 否 | 温度参数，缺省 0.7 |
| `tools` | 否 | 可用工具列表，缺省使用全部工具 |
| 正文 | 是 | 作为该 Agent 的 system prompt |

## 架构组件

### 新增包：`internal/multi/`

```
internal/multi/
├── agent_def.go       — AgentDef 结构体 + AGENT.md 解析逻辑
├── manager.go         — AgentManager：加载/注册/查询 Agent
└── router.go          — Router：运行时路由决策
```

### AgentDef 结构体

```go
// AgentDef 表示一个专家 Agent 的完整定义
type AgentDef struct {
    Name        string    // 唯一标识
    Description string    // 能力描述（供 Router 使用）
    Prompt      string    // system prompt 正文
    LLM         LLMConfig // LLM 配置（可选覆盖）
    Tools       []string  // 可用工具列表
    Path        string    // 文件系统路径
}

// LLMConfig 表示 Agent 级别的 LLM 配置覆盖
type LLMConfig struct {
    Provider    string  // 为空时使用全局默认
    Model       string  // 为空时使用全局默认
    Temperature float64 // 0 表示使用全局默认
}

// HasCustomLLM 返回是否配置了自定义 LLM
func (c LLMConfig) HasCustomLLM() bool {
    return c.Provider != "" || c.Model != ""
}
```

### AgentManager

```go
// AgentManager 管理所有 Agent 的加载和查询
type AgentManager struct {
    agents   []*AgentDef
    agentDir string
}

// NewAgentManager 创建 AgentManager 并加载 agents 目录
func NewAgentManager(agentDir string) (*AgentManager, error)

// ListAgents 返回所有已加载的 Agent
func (m *AgentManager) ListAgents() []*AgentDef

// GetAgent 按名称查询 Agent
func (m *AgentManager) GetAgent(name string) *AgentDef

// GetCatalog 返回所有 Agent 的 name+description 列表（供 Router 使用）
func (m *AgentManager) GetCatalog() string
```

### Router

```go
// Router 负责为每个步骤选择最合适的 Agent
type Router struct {
    provider llm.Provider  // 用于路由决策的 LLM
    agents   []*AgentDef
}

// NewRouter 创建路由器
func NewRouter(provider llm.Provider, agents []*AgentDef) *Router

// Route 根据步骤描述选择 Agent
// 如果只有一个 Agent，直接返回（不调用 LLM）
// 如果没有 Agent，返回 nil（使用默认行为）
func (r *Router) Route(ctx context.Context, stepDescription string) (*AgentDef, error)
```

## 修改的现有组件

### `internal/config/config.go`

新增配置项：

```go
type AgentsCfg struct {
    Dir string `mapstructure:"dir"` // agents 目录路径，默认 ~/.ai-agent/agents/
}
```

在 `Config` 结构体中增加 `Agents AgentsCfg`。

### `internal/agent/agent.go`

Agent 结构体新增字段：

```go
type Agent struct {
    // ... 现有字段
    agentMgr *multi.AgentManager  // 多 Agent 管理器
    router   *multi.Router        // 路由器
}
```

在 `executePlan` 中，每个步骤执行前调用 Router：

```go
// 在获取 step 后、创建 executor 前
var agentDef *multi.AgentDef
if a.router != nil {
    agentDef, err = a.router.Route(ctx, step.Description)
    if err != nil {
        // 路由失败时使用默认 Agent
        agentDef = nil
    }
}
```

### `internal/executor/executor.go`

新增支持 AgentDef 配置的执行方式：

```go
// ExecuteStepWithAgent 使用指定 Agent 的配置执行步骤
// 当 agentDef 为 nil 时退化为默认行为
func (e *Executor) ExecuteStepWithAgent(ctx context.Context, state *memory.WorkingState, agentDef *multi.AgentDef) (string, bool, error)
```

该方法内部：
- 如果 agentDef 有自定义 LLM config → 创建对应的 Provider 实例
- 使用 agentDef.Prompt 作为 system prompt
- 使用 agentDef.Tools 过滤可用工具

### `cmd/agent/main.go`

初始化流程增加：

```go
// Init AgentManager
agentMgr, err := multi.NewAgentManager(cfg.Agents.Dir)
// err 时打印 warning 但不退出（兼容无 agents 目录的情况）

// 传入 Agent 创建
ag := agent.New(cfg, provider, runtime, store, skillMgr, agentMgr)
```

## Router 决策逻辑

### 决策 Prompt

```
你是一个任务路由器。根据当前步骤描述，从可用的 Agent 中选择最合适的一个来执行。

## 可用 Agent

{{range agents}}
- {{.Name}}: {{.Description}}
{{end}}

## 当前步骤

{{stepDescription}}

请返回最合适的 Agent 名称。严格按以下 JSON 格式返回：
{"agent":"<name>"}
```

### 路由优化规则

1. **零 Agent**：跳过 Router，使用全局默认配置（当前行为）
2. **单 Agent**：直接使用该 Agent，不调用 LLM（节省一次 API 调用）
3. **多 Agent**：调用 LLM 进行路由决策
4. **路由失败**（LLM 返回无效名称）：fallback 到第一个 Agent

## 执行流程详细

```
1. 用户输入 goal
2. Planner 生成计划（步骤列表）— 与现在一致
3. 进入 executePlan 循环：
   a. 获取当前步骤 (step)
   b. Router.Route(step.Description) → agentDef
   c. 如果 agentDef != nil:
      - 用 agentDef.LLM 创建/获取 Provider
      - 用 agentDef.Prompt 作为 system prompt
      - 用 agentDef.Tools 过滤工具
   d. Executor 执行步骤
   e. 处理结果（成功/失败/replan）
   f. 下一步骤
```

## 事件扩展

新增事件类型：

```go
EventAgentSelected EventType = iota // Router 选中了某个 Agent
```

UI 显示：
```
▶ 执行步骤 1: 编写 HTTP 服务器代码
  🤖 已选择 Agent: coder
  🔧 shell: ...
```

## 配置文件示例

`~/.ai-agent/config.yaml` 新增：

```yaml
agents:
  dir: ~/.ai-agent/agents
```

## 兼容性保证

| 场景 | 行为 |
|------|------|
| 无 agents 目录 | 行为完全不变 |
| agents 目录为空 | 行为完全不变 |
| 只有 1 个 Agent | 所有步骤使用该 Agent，不调用 Router LLM |
| 多个 Agent | 每步调用 Router 决策 |
| Agent LLM 配置缺省 | 使用全局默认 provider/model |
| Router 决策失败 | fallback 到第一个 Agent |

## 边界条件与错误处理

- AGENT.md 解析失败：打印 warning，跳过该 Agent，不影响其他
- Agent 指定的 provider 不存在：启动时 warning，运行时 fallback 到全局 provider
- Router LLM 调用超时/失败：fallback 到第一个 Agent，不中断任务
- Agent 的 tools 列表包含不存在的工具：忽略未知工具，使用已知工具子集

## 测试策略

- `internal/multi/agent_def_test.go`：测试 AGENT.md 解析（正常、缺省字段、格式错误）
- `internal/multi/manager_test.go`：测试加载目录（空目录、多 Agent、无效 Agent）
- `internal/multi/router_test.go`：测试路由逻辑（单 Agent 跳过、多 Agent 选择、fallback）
- 集成测试：验证 executePlan 中 Router 正确分派
