# AI Agent 设计规格

## 概述

一个基于 Go 语言的 CLI AI Agent，采用 Plan-and-Execute（先规划再执行）模式。Agent 接收用户任务，调用 LLM 生成分步计划，然后逐步执行每个步骤——在 Docker 容器内执行 Linux 命令，将结果反馈给 LLM，直至任务完成。支持 Skill 系统实现领域知识封装与复用。

## 需求

| 维度 | 决定 |
|------|------|
| 语言 | Go |
| LLM | 多模型统一接口，Ollama 优先，支持 thinking 模式配置 |
| 工具 | Linux 命令，在 Docker 容器内执行 |
| 规划 | Plan-and-Execute 模式，LLM 同时选择需要的 Skill |
| 记忆 | 短期（对话历史）+ 工作记忆（任务状态）+ 持久化（SQLite） |
| 交互 | CLI 交互式，支持 Ctrl+C 中断任务并继续/切换 |
| 安全 | 全自动执行，Docker 容器隔离 |
| 容器生命周期 | 与 CLI 会话一致：启动时创建，退出时销毁，多任务复用 |
| 调试 | `--debug` 参数打印与大模型的交互过程，截断长度可配置 |
| Skill | LLM 语义匹配选择 skill，body 注入 Executor prompt |
| 环境变量 | 独立 .env 文件管理（~/.ai-agent/.env），路径可配置 |

## 架构

单进程分层架构，各层职责清晰：

```
┌─────────────────────────────────┐
│           CLI 层                │  用户交互、斜杠命令、Ctrl+C 中断
├─────────────────────────────────┤
│         Agent 引擎              │  核心循环：规划 → 执行 → 观察 → 中断/继续
├──────────┬──────────┬───────────┤
│ 规划器    │ 执行器   │  记忆     │  三个核心组件
├──────────┴──────────┴───────────┤
│    LLM Provider  │  Skill Mgr  │  统一接口 + 技能管理
├─────────────────────────────────┤
│      工具运行时（Docker）         │  容器管理，命令执行，环境变量注入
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
│   │   └── agent.go            # Agent 引擎：核心循环编排 + 中断/继续
│   ├── planner/
│   │   └── planner.go          # 规划器：调用 LLM 生成计划 + 选择 skill
│   ├── executor/
│   │   └── executor.go         # 执行器：ReAct 循环 + 重复检测 + 失败终止
│   ├── llm/
│   │   ├── provider.go         # LLM 统一接口定义
│   │   ├── debug.go            # Debug 装饰器，打印 LLM 交互过程
│   │   └── ollama/
│   │       └── ollama.go       # Ollama 适配（支持 think 配置）
│   ├── skill/
│   │   ├── skill.go            # Skill 结构体 + SKILL.md 解析器
│   │   └── manager.go          # SkillManager：加载、LLM 匹配、激活
│   ├── tool/
│   │   ├── tool.go             # Tool 接口定义
│   │   └── shell/
│   │       └── shell.go        # Shell 命令工具（Docker 内执行）
│   ├── memory/
│   │   ├── types.go            # 记录类型（TaskRecord, StepRecord）
│   │   ├── conversation.go     # 短期记忆：对话历史
│   │   ├── working.go          # 工作记忆：任务状态
│   │   └── store.go            # 持久化：SQLite 存储
│   ├── docker/
│   │   ├── runtime.go          # Docker 容器生命周期管理 + 环境变量注入
│   │   └── stdcopy.go          # Docker 流复用协议解析
│   └── config/
│       └── config.go           # 配置加载（YAML）
├── configs/
│   └── config.yaml             # 默认配置文件
├── images/
│   └── stock/
│       └── Dockerfile          # 股票分析工具镜像
├── examples/
│   └── skills/
│       └── linux-admin/
│           └── SKILL.md        # 示例 skill
├── go.mod
└── go.sum
```

## Agent 引擎：核心循环

Agent 引擎编排整个 Plan-and-Execute 流程。容器生命周期与 CLI 会话一致：

**会话级（启动/退出）：**
- `Start()`：CLI 启动时创建 Docker 容器（注入环境变量、挂载 skill 目录），整个会话期间复用。
- `Stop()`：CLI 退出时（正常退出或 Ctrl+C）销毁容器。

**任务级（每次 Run）：**
1. LLM 规划：调用规划器，传入 skill catalog（name + description 列表），LLM 返回计划 + 选中的 skill。
2. 激活 LLM 选中的 skill，加载其 body 内容。
3. 对计划中的每个步骤，运行 ExecuteStep 循环（步骤内的 ReAct）：
   a. 组装 prompt：步骤目标 + 工作记忆上下文 + 激活 skill 的 body。
   b. 调用 LLM。
   c. 如果 LLM 返回 tool_call：在容器内执行工具，将结果追加到上下文，回到 (b)。
   d. 如果 LLM 返回步骤完成：将结果记录到工作记忆，break。
4. 所有步骤完成后，生成最终总结。
5. 将任务记录持久化到 SQLite。
6. 停用自动匹配的 skill（手动激活的保留）。

**任务中断（Ctrl+C）：**
- 执行中按 Ctrl+C 中断当前任务，保留 WorkingState。
- 中断后用户输入新指令，由 LLM 决定：continue（继续）/ replan（重新规划）/ new（新任务）。

### 安全边界

| 参数 | 默认值 | 用途 |
|------|--------|------|
| max_steps | 20 | 单任务最大步骤数 |
| max_step_iters | 10 | 单步骤内最大 LLM 迭代次数 |
| max_replans | 3 | 最大重规划次数 |
| max_consecutive_errors | 5 | 连续失败次数上限，达到后提前终止步骤 |
| debug_truncate | 0 | debug 日志截断长度（0=不截断） |

### 执行器防护

- **重复命令检测**：连续 3 次发送完全相同的 tool call 时，不再执行，注入"换方法"提示。
- **连续失败终止**：连续 N 次工具调用失败时，终止步骤并触发 replan。
- **失败上下文**：终止时包含最后的具体错误信息，供 replan 参考。

### 重规划机制

当某个步骤执行失败时：

1. 汇总失败原因（包含具体错误输出）和所有已完成步骤。
2. 重新调用规划器，生成新的剩余计划。
3. 继续执行（受 `max_replans` 约束）。

### 规划器容错

规划器解析 LLM 返回的计划时，支持以下容错：

- **多格式兼容**：支持 `{"skills":[...],"steps":[{"description":"..."}]}`、`{"steps":["..."]}`、重复 key malformed JSON。
- **截断修复**：当 LLM 输出被 `max_tokens` 截断导致 JSON 不完整时，尝试从已有内容中提取完整的步骤。
- **Markdown 剥离**：自动去除 ` ```json ` 代码块包裹。
- **重复 key 提取**：从 `{"description":"A","description":"B"}` 的 malformed JSON 中提取所有 description 值。

## Skill 系统

### 概述

Skill = 领域知识 + 工作流指令封装（兼容 Anthropic Skill 标准）。通过 LLM 语义匹配自动选择，prompt 注入式加载。

### 匹配流程

```
启动时加载所有 SKILL.md → 提取 name + description
        ↓
用户输入任务 → Planner prompt 注入 skill catalog
        ↓
LLM 返回 {"skills":["agent-browser"], "steps":[...]}
        ↓
激活选中 skill → 加载 body → 注入 Executor prompt
```

### Skill 文件结构

```
~/.ai-agent/skills/
├── agent-browser/
│   ├── SKILL.md          # 必须：YAML frontmatter + Markdown body
│   ├── references/       # 可选：参考文档
│   ├── templates/        # 可选：工作流模板脚本
│   └── scripts/          # 可选：可执行脚本
```

每个 skill 目录在容器启动时只读挂载到 `/workspace/skills/<name>/`。

### SKILL.md 格式

```markdown
---
name: skill-name
description: 技能描述。当用户需要 XXX 时使用。
keywords:           # 可选：辅助匹配的触发词
  - 浏览器
  - 网页
---

# 技能指令内容（body）
...
```

### Skill Prompt 注入

注入 Executor 的格式：
```
## 已激活的技能

重要说明：
1. 技能内容描述了可通过 shell 命令使用的工具和工作流。
2. 技能名称不是工具名，不要作为 tool 调用。
3. 命令不存在时先安装（npm/pip/apt-get）。
4. 严格按技能文档命令格式执行。
5. 脚本已挂载到 /workspace/skills/<技能名>/。

### [skill-name]
<body content>
```

### 斜杠命令

| 命令 | 用途 |
|------|------|
| `/skill` 或 `/技能` | 列出所有 skill 及激活状态 |
| `/skill 激活 <name>` | 手动激活 |
| `/skill 停用 <name>` | 手动停用 |

## LLM Provider 层

### Ollama 适配器

1. 将统一 `Message` 类型转换为 Ollama 请求格式。
2. 将 `[]ToolDef` 转换为 Ollama 的 tools 字段。
3. 解析 Ollama 响应，提取 tool_calls 或文本内容。
4. 处理非流式响应。
5. thinking 模式通过配置控制（`think: true/false`）。
6. 剥离 `<think>...</think>` 标签（兜底）。

## Docker 运行时

### 容器创建

- 挂载 skill 目录到 `/workspace/skills/<name>/`（只读）
- 从 `.env` 文件加载环境变量并注入容器
- 支持额外 bind mounts

### Docker 配置

| 参数 | 默认值 | 用途 |
|------|--------|------|
| host | （空，自动检测） | Docker daemon socket 地址 |
| image | `ubuntu:24.04` | 容器基础镜像 |
| workdir | `/workspace` | 容器内工作目录 |
| host_mount | （空） | 宿主机挂载目录 |
| network | `bridge` | 容器网络模式 |
| memory | `512m` | 内存限制 |
| cpu | `1.0` | CPU 限制 |
| command_timeout | 60s | 单条命令超时 |
| output_max_size | 10240 字节 | stdout/stderr 截断大小 |
| env_file | `~/.ai-agent/.env` | 环境变量文件路径（可自定义） |

### 环境变量（.env 文件）

环境变量通过独立的 `.env` 文件管理（不放在 config.yaml 中，避免 YAML 解析大小写问题和敏感信息泄露）：

**文件位置：** 默认 `~/.ai-agent/.env`，可通过 `docker.env_file` 配置自定义路径。

**格式：**
```bash
# 注释行
KEY=VALUE
EASTMONEY_APIKEY=your-api-key
BROWSERBASE_API_KEY=xxx
HTTP_PROXY=http://proxy:8080
```

- 标准 dotenv 格式（`KEY=VALUE`），每行一个
- `#` 开头为注释，空行跳过
- 支持引号包裹 value：`KEY="value with spaces"`
- 文件不存在则跳过（不报错）
- 格式错误时报错并提示具体行号
- `.env` 文件已在 `.gitignore` 中，不会被误提交

### 自定义镜像

提供 `images/stock/Dockerfile` 示例，预装股票分析工具链。用户可构建专用镜像配置到 `docker.image`。

## CLI 层

### 交互流程

```
$ ai-agent [--debug]

AI Agent v0.1.0
Model: ollama/qwen3.5:4b | Docker: ai-agent-stock:latest
已加载 2 个技能
正在启动执行环境... ✓

> [用户输入任务]

📋 生成计划：
  1. ...
  2. ...

▶ 执行 步骤 1: ...
  🔧 shell: [命令]
  ✅ 完成

[按 Ctrl+C]
⏸ 任务已中断。输入新指令可以继续或切换任务。

> 继续
🔄 继续执行之前的任务...
```

### 斜杠命令

| 命令 | 用途 |
|------|------|
| `/记忆` 或 `/memory` | 查看当前记忆状态 |
| `/skill` 或 `/技能` | 列出所有技能及激活状态 |
| `/skill 激活 <name>` | 手动激活指定技能 |
| `/skill 停用 <name>` | 手动停用指定技能 |
| `/帮助` 或 `/help` | 显示可用命令 |
| `/退出` 或 `/quit` | 退出程序 |

### 中断与继续

- 任务执行中按 **Ctrl+C** 中断当前任务
- 中断后用户输入新指令，LLM 决定：
  - `continue`：从中断处继续
  - `replan`：用新目标重新规划
  - `new`：开始全新任务

## 配置

完整配置文件位于 `~/.ai-agent/config.yaml`：

```yaml
llm:
  default_provider: ollama
  providers:
    ollama:
      base_url: "http://localhost:11434"
      model: "qwen3.5:4b"
      temperature: 0.7
      max_tokens: 4096
      api_key: ""
      think: false

docker:
  host: ""
  image: "ai-agent-stock:latest"
  workdir: "/workspace"
  host_mount: ""
  network: "bridge"
  memory: "512m"
  cpu: 1.0
  command_timeout: 60
  output_max_size: 10240
  env_file: "~/.ai-agent/.env"

agent:
  max_steps: 20
  max_step_iters: 50
  max_replans: 3
  max_consecutive_errors: 5
  debug_truncate: 0

storage:
  db_path: "~/.ai-agent/data.db"

skills:
  dir: "~/.ai-agent/skills"
  auto_match: true
```

## 依赖库

| 依赖 | 用途 |
|------|------|
| `github.com/spf13/viper` | 配置加载（YAML） |
| `github.com/chzyer/readline` | 交互式输入，行编辑和历史记录 |
| `github.com/fatih/color` | 终端彩色输出 |
| `github.com/moby/moby` | Docker Engine API |
| `github.com/mattn/go-sqlite3` | SQLite 驱动 |
| `github.com/google/uuid` | 任务 ID 生成 |
| `gopkg.in/yaml.v3` | Skill YAML frontmatter 解析 |

## 后续扩展

- **更多 LLM Provider**：OpenAI、Anthropic（实现接口 + 注册工厂函数）
- **MCP 协议支持**：动态工具发现与集成
- **流式响应**：LLM 和工具执行的实时输出
- **多 Agent**：编排器模式，委派给专业 Agent
- **Web UI**：在 Agent 引擎之上的 HTTP API 层
- **Skill 渐进式加载**：三级加载（frontmatter → body → references），节约 token
- **Skill 市场**：支持从远程仓库下载安装 skill
