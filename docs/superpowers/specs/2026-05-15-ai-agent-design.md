# AI Agent 设计规格

## 概述

一个基于 Go 语言的 CLI AI Agent，采用 Plan-and-Execute（先规划再执行）模式。Agent 接收用户任务，调用 LLM 生成分步计划，然后逐步执行每个步骤——在 Docker 容器内执行 Linux 命令，将结果反馈给 LLM，直至任务完成。

## 需求

| 维度 | 决定 |
|------|------|
| 语言 | Go |
| LLM | 多模型统一接口，Ollama 优先 |
| 工具 | Linux 命令，在 Docker 容器内执行 |
| 规划 | Plan-and-Execute 模式 |
| 记忆 | 短期（对话历史）+ 工作记忆（任务状态）+ 持久化（SQLite） |
| 交互 | CLI 交互式 |
| 安全 | 全自动执行，Docker 容器隔离 |
| 容器生命周期 | 与 CLI 会话一致：启动时创建，退出时销毁，多任务复用 |
| 调试 | `--debug` 参数打印与大模型的交互过程 |

## 架构

单进程分层架构，各层职责清晰：

```
┌─────────────────────────────────┐
│           CLI 层                │  用户交互、输入输出
├─────────────────────────────────┤
│         Agent 引擎              │  核心循环：规划 → 执行 → 观察
├──────────┬──────────┬───────────┤
│ 规划器    │ 执行器   │  记忆     │  三个核心组件
├──────────┴──────────┴───────────┤
│        LLM Provider             │  统一接口，适配 Ollama/OpenAI/Claude
├─────────────────────────────────┤
│      工具运行时（Docker）         │  容器管理，命令执行
├─────────────────────────────────┤
│        存储层（SQLite）          │  持久化
└─────────────────────────────────┘
```

各层通过 Go interface 通信，组件可独立测试和替换。

## 项目结构

```
ai-agent/
├── cmd/
│   └── agent/
│       └── main.go              # 入口，CLI 初始化
├── internal/
│   ├── agent/
│   │   └── agent.go            # Agent 引擎：核心循环编排
│   ├── planner/
│   │   └── planner.go          # 规划器：调用 LLM 生成计划
│   ├── executor/
│   │   └── executor.go         # 执行器：逐步执行计划中的每个步骤
│   ├── llm/
│   │   ├── provider.go         # LLM 统一接口定义
│   │   ├── debug.go            # Debug 装饰器，打印 LLM 交互过程
│   │   └── ollama/
│   │       └── ollama.go       # Ollama 适配实现
│   ├── tool/
│   │   ├── tool.go             # Tool 接口定义
│   │   └── shell/
│   │       └── shell.go        # Shell 命令工具（Docker 内执行）
│   ├── memory/
│   │   ├── memory.go           # Memory 接口定义
│   │   ├── types.go            # 记录类型（TaskRecord, StepRecord）
│   │   ├── conversation.go     # 短期记忆：对话历史
│   │   ├── working.go          # 工作记忆：任务状态
│   │   └── store.go            # 持久化：SQLite 存储
│   ├── docker/
│   │   ├── runtime.go          # Docker 容器生命周期管理
│   │   └── stdcopy.go          # Docker 流复用协议解析
│   └── config/
│       └── config.go           # 配置加载（YAML）
├── configs/
│   └── config.yaml             # 默认配置文件
├── go.mod
└── go.sum
```

## 核心接口

### LLM Provider

```go
type Role string
const (
    RoleSystem    Role = "system"
    RoleUser      Role = "user"
    RoleAssistant Role = "assistant"
    RoleTool      Role = "tool"
)

type Message struct {
    Role       Role
    Content    string
    ToolCalls  []ToolCall
    ToolCallID string
}

type ToolCall struct {
    ID   string
    Name string
    Args json.RawMessage
}

type Response struct {
    Content   string
    ToolCalls []ToolCall
    Usage     TokenUsage
}

type LLMProvider interface {
    Chat(ctx context.Context, messages []Message, tools []ToolDef) (*Response, error)
}
```

### Tool

```go
type Tool interface {
    Name() string
    Description() string
    Parameters() JSONSchema
    Execute(ctx context.Context, args json.RawMessage) (*ToolResult, error)
}

type ToolResult struct {
    Output   string
    Error    string
    ExitCode int
}
```

### Memory

```go
type Memory interface {
    AddMessage(msg Message)
    GetMessages() []Message
    GetWorkingState() *WorkingState
    SaveTask(task *TaskRecord) error
}
```

## Agent 引擎：核心循环

Agent 引擎编排整个 Plan-and-Execute 流程。容器生命周期与 CLI 会话一致：

**会话级（启动/退出）：**
- `Start()`：CLI 启动时创建 Docker 容器，整个会话期间复用。
- `Stop()`：CLI 退出时（正常退出或 Ctrl+C）销毁容器。

**任务级（每次 Run）：**
1. 调用规划器，根据用户目标生成计划（步骤列表）。
2. 对计划中的每个步骤，运行 ExecuteStep 循环（步骤内的 ReAct）：
   a. 组装 prompt：步骤目标 + 工作记忆上下文。
   b. 调用 LLM。
   c. 如果 LLM 返回 tool_call：在容器内执行工具，将结果追加到上下文，回到 (b)。
   d. 如果 LLM 返回步骤完成：将结果记录到工作记忆，break。
3. 所有步骤完成后，生成最终总结。
4. 将任务记录持久化到 SQLite。

### 安全边界

| 参数 | 默认值 | 用途 |
|------|--------|------|
| max_steps | 20 | 单任务最大步骤数 |
| max_step_iters | 10 | 单步骤内最大 LLM 迭代次数 |
| max_replans | 3 | 最大重规划次数 |

### 重规划机制

当某个步骤执行失败（命令报错、LLM 判断无法完成）时：

1. 汇总失败原因和所有已完成步骤。
2. 重新调用规划器，生成新的剩余计划。
3. 继续执行（受 `max_replans` 约束）。

### 规划器容错

规划器解析 LLM 返回的计划时，支持以下容错：

- **多格式兼容**：同时支持 `{"steps":[{"description":"..."}]}` 和 `{"steps":["...","..."]}` 两种格式。
- **截断修复**：当 LLM 输出被 `max_tokens` 截断导致 JSON 不完整时，尝试从已有内容中提取完整的步骤。
- **Markdown 剥离**：自动去除 ` ```json ` 代码块包裹。

### 步骤间上下文传递

每个步骤的结果摘要写入 `WorkingState.StepResults`。下一个步骤开始时，此上下文包含在 prompt 中，让 LLM 知道已完成的工作和可用数据。

## LLM Provider 层

### Ollama 适配器

Ollama 提供兼容 OpenAI 的 `/api/chat` 接口，支持 function calling。适配器职责：

1. 将统一 `Message` 类型转换为 Ollama 请求格式。
2. 将 `[]ToolDef` 转换为 Ollama 的 tools 字段。
3. 解析 Ollama 响应，提取 tool_calls 或文本内容。
4. 处理非流式响应（流式响应推迟到后续版本）。
5. 禁用 thinking 模式（`think: false`），防止思考内容占用 token。
6. 剥离 `<think>...</think>` 标签（兜底，防止模型不支持 think 参数时思考内容泄漏到输出）。

### Provider 注册机制

```go
var providers = map[string]func(cfg ProviderConfig) (LLMProvider, error){
    "ollama": NewOllamaProvider,
}

func NewProvider(name string, cfg ProviderConfig) (LLMProvider, error) {
    factory, ok := providers[name]
    if !ok {
        return nil, fmt.Errorf("unknown provider: %s", name)
    }
    return factory(cfg)
}
```

新增 Provider 只需实现 `LLMProvider` 接口 + 注册工厂函数，无需修改已有代码。

## 工具系统：Shell + Docker 运行时

### Shell 工具定义

初版唯一的工具：

- **名称**：`shell`
- **描述**：在 Linux 环境中执行 shell 命令
- **参数**：`command`（string，必填），`workdir`（string，可选）
- **返回**：`ToolResult`，包含 stdout、stderr 和退出码

### Docker 运行时

使用 Docker Engine API（`github.com/moby/moby/client`）管理容器生命周期：

- **CreateContainer**：启动容器，执行 `sleep infinity`，挂载工作目录，应用资源限制。
- **Exec**：通过 `docker exec` 执行命令，带超时控制，捕获 stdout/stderr/退出码。
- **DestroyContainer**：强制删除容器。

**Docker socket 检测优先级：**
1. 配置文件 `docker.host` 显式指定
2. `DOCKER_HOST` 环境变量
3. 自动检测（扫描 Docker Desktop、Colima、Rancher Desktop、Podman 常见路径）

### Docker 配置

| 参数 | 默认值 | 用途 |
|------|--------|------|
| host | （空，自动检测） | Docker daemon socket 地址 |
| image | `ubuntu:22.04` | 容器基础镜像 |
| workdir | `/workspace` | 容器内工作目录 |
| host_mount | （空） | 宿主机挂载目录（空则不挂载） |
| network | `bridge` | 容器网络模式 |
| memory | `512m` | 内存限制 |
| cpu | `1.0` | CPU 限制 |
| command_timeout | 60s | 单条命令超时 |
| output_max_size | 10240 字节 | stdout/stderr 超出此大小截断 |

## 记忆系统

### 短期记忆：Conversation

- 维护当前步骤的 LLM 对话历史 `[]Message`。
- 消息数超过 `maxLen`（默认 50 条）时，对早期消息调用 LLM 生成摘要，保留近期消息。
- 每个步骤开始时重置对话，只携带工作记忆中的上下文。

### 工作记忆：WorkingState

```go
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
    Status      string  // pending / running / done / failed
    Result      string
}
```

- 贯穿整个任务生命周期。
- 每个步骤完成后更新结果和发现的数据。
- 传递给后续步骤，让 LLM 拥有完整的进度上下文。

### 持久化：SQLite

```sql
CREATE TABLE tasks (
    id          TEXT PRIMARY KEY,
    goal        TEXT NOT NULL,
    status      TEXT NOT NULL,    -- running / completed / failed
    plan        TEXT,             -- JSON
    result      TEXT,
    created_at  DATETIME,
    finished_at DATETIME
);

CREATE TABLE task_steps (
    id          TEXT PRIMARY KEY,
    task_id     TEXT REFERENCES tasks(id),
    step_index  INTEGER,
    description TEXT,
    status      TEXT,
    result      TEXT,
    commands    TEXT,             -- JSON：执行过的命令列表
    created_at  DATETIME,
    finished_at DATETIME
);

CREATE TABLE conversations (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id    TEXT REFERENCES tasks(id),
    step_index INTEGER,
    role       TEXT,
    content    TEXT,
    created_at DATETIME
);
```

- 使用 `github.com/mattn/go-sqlite3`。
- 数据库文件默认存储在 `~/.ai-agent/data.db`。
- 用途：浏览历史任务、调试分析、后续可扩展为长期记忆检索。

## CLI 层

### 交互流程

```
$ ai-agent [--debug]

AI Agent v0.1.0
Model: ollama/qwen2.5:14b | Docker: ubuntu:22.04
🐛 调试模式已启用，将打印与大模型的交互过程  (仅 --debug 时显示)
正在启动执行环境... ✓

> [用户输入任务]

📋 生成计划：
  Step 1: ...
  Step 2: ...
  Step 3: ...

▶ 执行 Step 1: ...
  🔧 shell: [命令]
  ✅ 完成

▶ 执行 Step 2: ...
  🔧 shell: [命令]
  ✅ 完成

...

📝 最终结果：
  [结果摘要]

> [等待下一个任务，Ctrl+C 退出]
正在清理执行环境...
```

### 启动参数

| 参数 | 用途 |
|------|------|
| `--debug` | 启用调试模式，打印发送给 LLM 的完整 messages 和返回的 response |

### 斜杠命令

交互模式下支持 `/<命令>` 格式的内置命令：

| 命令 | 用途 |
|------|------|
| `/记忆` 或 `/memory` | 查看当前记忆状态（工作记忆 + 最近历史任务） |
| `/帮助` 或 `/help` | 显示可用命令列表 |
| `/退出` 或 `/quit` 或 `/exit` | 退出程序 |

### 子命令

| 命令 | 用途 |
|------|------|
| `ai-agent` | 默认：交互模式 |
| `ai-agent run "任务"` | 单次执行模式（预留） |
| `ai-agent history` | 查看历史任务（预留） |
| `ai-agent config` | 查看/修改配置（预留） |

### 依赖库

| 依赖 | 用途 |
|------|------|
| `github.com/spf13/viper` | 配置加载（YAML） |
| `github.com/chzyer/readline` | 交互式输入，支持行编辑和历史记录 |
| `github.com/fatih/color` | 终端彩色输出 |
| `github.com/moby/moby` | Docker Engine API |
| `github.com/mattn/go-sqlite3` | SQLite 驱动 |
| `github.com/google/uuid` | 任务 ID 生成 |

## 配置

完整配置文件位于 `~/.ai-agent/config.yaml`：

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
  host: ""                # 留空则自动检测（支持 Colima/Rancher/Podman）
  image: "ubuntu:24.04"
  workdir: "/workspace"
  host_mount: ""
  network: "bridge"
  memory: "512m"
  cpu: 1.0
  command_timeout: 60
  output_max_size: 10240

agent:
  max_steps: 20
  max_step_iters: 10
  max_replans: 3

storage:
  db_path: "~/.ai-agent/data.db"
```

## 后续扩展

以下内容明确不在初版范围内，但架构已为其预留支持：

- **更多 LLM Provider**：OpenAI、Anthropic（实现 `LLMProvider` + 注册工厂函数）
- **MCP 协议支持**：动态工具发现与集成
- **Skills 系统**：基于工具组合的高级可复用能力
- **流式响应**：LLM 和工具执行的实时输出
- **多 Agent**：编排器模式，委派给专业 Agent
- **Web UI**：在 Agent 引擎之上的 HTTP API 层
