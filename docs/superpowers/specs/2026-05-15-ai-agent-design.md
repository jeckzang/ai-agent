# AI Agent Design Spec

## Overview

A CLI-based AI agent written in Go that implements the Plan-and-Execute pattern. The agent receives a task from the user, calls an LLM to generate a step-by-step plan, then executes each step by invoking tools (Linux commands inside a Docker container), feeding results back to the LLM until the task is complete.

## Requirements

| Dimension | Decision |
|-----------|----------|
| Language | Go |
| LLM | Multi-provider via unified interface, Ollama first |
| Tools | Linux shell commands executed inside Docker containers |
| Planning | Plan-and-Execute pattern |
| Memory | Short-term (conversation) + working memory (task state) + persistent (SQLite) |
| Interaction | CLI interactive mode |
| Safety | Fully automatic execution, Docker container isolation |
| Container lifecycle | One container per task, destroyed on completion |

## Architecture

Single-process layered architecture with clear separation of concerns:

```
┌─────────────────────────────────┐
│           CLI Layer             │  User interaction, input/output
├─────────────────────────────────┤
│         Agent Engine            │  Core loop: Plan → Execute → Observe
├──────────┬──────────┬───────────┤
│ Planner  │ Executor │  Memory   │  Three core components
├──────────┴──────────┴───────────┤
│        LLM Provider             │  Unified interface, adapts Ollama/OpenAI/Claude
├─────────────────────────────────┤
│      Tool Runtime (Docker)      │  Container management, command execution
├─────────────────────────────────┤
│        Storage (SQLite)         │  Persistence layer
└─────────────────────────────────┘
```

Each layer communicates through Go interfaces, making components independently testable and swappable.

## Project Structure

```
ai-agent/
├── cmd/
│   └── agent/
│       └── main.go              # Entry point, CLI initialization
├── internal/
│   ├── agent/
│   │   └── agent.go            # Agent Engine: core loop orchestration
│   ├── planner/
│   │   └── planner.go          # Planner: calls LLM to generate plan
│   ├── executor/
│   │   └── executor.go         # Executor: executes each step in the plan
│   ├── llm/
│   │   ├── provider.go         # LLM unified interface definition
│   │   └── ollama/
│   │       └── ollama.go       # Ollama adapter implementation
│   ├── tool/
│   │   ├── tool.go             # Tool interface definition
│   │   └── shell/
│   │       └── shell.go        # Shell command tool (executes inside Docker)
│   ├── memory/
│   │   ├── memory.go           # Memory interface definition
│   │   ├── conversation.go     # Short-term: conversation history
│   │   ├── working.go          # Working memory: task state
│   │   └── store.go            # Persistent: SQLite storage
│   ├── docker/
│   │   └── runtime.go          # Docker container lifecycle management
│   └── config/
│       └── config.go           # Configuration loading (YAML)
├── configs/
│   └── default.yaml            # Default configuration file
├── go.mod
└── go.sum
```

## Core Interfaces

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

## Agent Engine: Core Loop

The Agent Engine orchestrates the entire Plan-and-Execute flow:

1. Create a Docker container for the task.
2. Call the Planner to generate a plan (list of steps) from the user's goal.
3. For each step in the plan, run an ExecuteStep loop (ReAct within the step):
   a. Assemble prompt with step goal + working memory context.
   b. Call LLM.
   c. If LLM returns tool_call: execute the tool inside the container, append result to context, go to (b).
   d. If LLM returns step completion: record result in working memory, break.
4. After all steps complete, generate a final summary.
5. Persist the task record to SQLite.
6. Destroy the Docker container.

### Safety Bounds

| Parameter | Default | Purpose |
|-----------|---------|---------|
| max_steps | 20 | Maximum number of steps per task |
| max_step_iters | 10 | Maximum LLM iterations within a single step |
| max_replans | 3 | Maximum number of replan attempts |

### Replan Mechanism

When a step fails (command error, LLM determines it cannot complete):

1. Summarize the failure reason along with all completed steps.
2. Re-invoke the Planner to generate a new plan for the remaining work.
3. Continue execution (bounded by `max_replans`).

### Step Context Passing

Each step's result summary is written into `WorkingState.StepResults`. When the next step begins, this context is included in the prompt so the LLM knows what has been accomplished and what data is available.

## LLM Provider Layer

### Ollama Adapter

Ollama exposes an OpenAI-compatible `/api/chat` endpoint with function calling support. The adapter:

1. Converts unified `Message` types to Ollama request format.
2. Converts `[]ToolDef` to Ollama's tools field.
3. Parses Ollama responses, extracting tool_calls or text content.
4. Handles non-streaming responses (streaming deferred to future iteration).

### Provider Registry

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

Adding a new provider requires only implementing `LLMProvider` and registering a factory function. No existing code changes needed.

## Tool System: Shell + Docker Runtime

### Shell Tool Definition

The shell tool is the only tool in the initial version:

- **Name**: `shell`
- **Description**: Execute a shell command in the Linux environment
- **Parameters**: `command` (string, required), `workdir` (string, optional)
- **Returns**: `ToolResult` with stdout, stderr, and exit code

### Docker Runtime

Manages the container lifecycle using the Docker Engine API (`github.com/docker/docker/client`):

- **CreateContainer**: Starts a container with `sleep infinity`, mounts the work directory, applies resource limits.
- **Exec**: Runs a command via `docker exec` with timeout control, captures stdout/stderr/exit code.
- **DestroyContainer**: Force-removes the container.

### Docker Configuration

| Parameter | Default | Purpose |
|-----------|---------|---------|
| image | `ubuntu:22.04` | Base container image |
| workdir | `/workspace` | Working directory inside container |
| host_mount | (empty) | Host directory to mount (empty = no mount) |
| network | `none` | Container network mode |
| memory | `512m` | Memory limit |
| cpu | `1.0` | CPU limit |
| command_timeout | 60s | Per-command timeout |
| output_max_size | 10240 bytes | Truncate stdout/stderr beyond this size |

## Memory System

### Short-term: Conversation

- Maintains `[]Message` for the current step's LLM dialogue.
- When messages exceed `maxLen` (default 50), early messages are summarized via LLM into a single summary message while recent messages are preserved.
- Reset at the start of each step; only working memory context carries over.

### Working Memory: WorkingState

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

- Persists throughout the entire task lifecycle.
- Updated after each step with results and discovered data.
- Passed to each subsequent step so the LLM has full context of progress.

### Persistent: SQLite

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
    commands    TEXT,             -- JSON: list of executed commands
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

- Uses `github.com/mattn/go-sqlite3`.
- Database file stored at `~/.ai-agent/data.db`.
- Enables history browsing, debugging, and future long-term memory retrieval.

## CLI Layer

### Interactive Flow

```
$ ai-agent

AI Agent v0.1.0
Model: ollama/qwen2.5:14b | Docker: ubuntu:22.04

> [user types task]

Plan generated:
  Step 1: ...
  Step 2: ...
  Step 3: ...

Executing Step 1: ...
  shell: [command]
  Done

Executing Step 2: ...
  shell: [command]
  Done

...

Result:
  [final summary]

> [awaiting next task, Ctrl+C to exit]
```

### Subcommands

| Command | Purpose |
|---------|---------|
| `ai-agent` | Default: interactive mode |
| `ai-agent run "task"` | Single-shot execution (reserved) |
| `ai-agent history` | View past tasks (reserved) |
| `ai-agent config` | View/edit configuration (reserved) |

### Libraries

| Dependency | Purpose |
|------------|---------|
| `github.com/spf13/cobra` | CLI framework |
| `github.com/spf13/viper` | Configuration loading (YAML) |
| `github.com/chzyer/readline` | Interactive input with line editing and history |
| `github.com/fatih/color` | Terminal colored output |
| `github.com/docker/docker` | Docker Engine API |
| `github.com/mattn/go-sqlite3` | SQLite driver |

## Configuration

Full configuration file at `~/.ai-agent/config.yaml`:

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

## Future Extensions

These are explicitly out of scope for the initial version but the architecture supports them:

- **Additional LLM providers**: OpenAI, Anthropic (implement `LLMProvider` + register factory)
- **MCP protocol support**: Dynamic tool discovery and integration
- **Skills system**: Higher-level reusable capabilities composed from tools
- **Streaming responses**: Real-time output from LLM and tool execution
- **Multi-agent**: Orchestrator pattern delegating to specialist agents
- **Web UI**: HTTP API layer on top of the Agent Engine
