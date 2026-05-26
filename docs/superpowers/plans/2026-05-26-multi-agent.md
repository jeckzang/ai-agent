# Multi-Agent Collaboration System Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a multi-expert Agent collaboration system where user-defined specialist agents (coder, reviewer, devops, etc.) handle steps in a serial pipeline, with a Router dynamically selecting the best agent for each step at runtime.

**Architecture:** New `internal/multi/` package provides AgentDef (definition struct + AGENT.md parser), AgentManager (loads agents directory), and Router (LLM-based step-to-agent dispatch). The existing Executor is extended to accept per-step provider/prompt overrides. The Agent orchestration layer integrates Router into its executePlan loop.

**Tech Stack:** Go, gopkg.in/yaml.v3, existing LLM provider registry

---

## File Structure

| File | Responsibility |
|------|---------------|
| `internal/multi/agent_def.go` | AgentDef struct + ParseAgentFile function |
| `internal/multi/agent_def_test.go` | Tests for AGENT.md parsing |
| `internal/multi/manager.go` | AgentManager: load directory, list, get by name, catalog |
| `internal/multi/manager_test.go` | Tests for AgentManager |
| `internal/multi/router.go` | Router: LLM-based step→agent dispatch |
| `internal/multi/router_test.go` | Tests for Router |
| `internal/config/config.go` | Add AgentsConfig struct + defaults |
| `internal/executor/executor.go` | Add ExecuteStepWithAgent method |
| `internal/agent/agent.go` | Integrate AgentManager + Router into executePlan |
| `cmd/agent/main.go` | Init AgentManager, new event display, slash command |

---

### Task 1: AgentDef struct and AGENT.md parser

**Files:**
- Create: `internal/multi/agent_def.go`
- Create: `internal/multi/agent_def_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/multi/agent_def_test.go`:

```go
package multi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAgentFile_ValidFull(t *testing.T) {
	dir := t.TempDir()
	agentFile := filepath.Join(dir, "AGENT.md")
	content := `---
name: coder
description: "擅长编写代码"
llm:
  provider: ollama
  model: qwen3:32b
  temperature: 0.3
tools:
  - shell
---

你是一名资深软件工程师。`

	if err := os.WriteFile(agentFile, []byte(content), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	agent, err := ParseAgentFile(agentFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if agent.Name != "coder" {
		t.Errorf("expected name 'coder', got '%s'", agent.Name)
	}
	if agent.Description != "擅长编写代码" {
		t.Errorf("expected description '擅长编写代码', got '%s'", agent.Description)
	}
	if agent.LLM.Provider != "ollama" {
		t.Errorf("expected provider 'ollama', got '%s'", agent.LLM.Provider)
	}
	if agent.LLM.Model != "qwen3:32b" {
		t.Errorf("expected model 'qwen3:32b', got '%s'", agent.LLM.Model)
	}
	if agent.LLM.Temperature != 0.3 {
		t.Errorf("expected temperature 0.3, got %f", agent.LLM.Temperature)
	}
	if len(agent.Tools) != 1 || agent.Tools[0] != "shell" {
		t.Errorf("expected tools [shell], got %v", agent.Tools)
	}
	if agent.Prompt != "你是一名资深软件工程师。" {
		t.Errorf("expected prompt '你是一名资深软件工程师。', got '%s'", agent.Prompt)
	}
}

func TestParseAgentFile_MinimalFields(t *testing.T) {
	dir := t.TempDir()
	agentFile := filepath.Join(dir, "AGENT.md")
	content := `---
name: helper
description: "通用助手"
---

你是一个通用助手。`

	if err := os.WriteFile(agentFile, []byte(content), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	agent, err := ParseAgentFile(agentFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if agent.Name != "helper" {
		t.Errorf("expected name 'helper', got '%s'", agent.Name)
	}
	if agent.LLM.Provider != "" {
		t.Errorf("expected empty provider, got '%s'", agent.LLM.Provider)
	}
	if agent.LLM.HasCustomLLM() {
		t.Errorf("expected HasCustomLLM() == false")
	}
}

func TestParseAgentFile_MissingName(t *testing.T) {
	dir := t.TempDir()
	agentFile := filepath.Join(dir, "AGENT.md")
	content := `---
description: "no name"
---

body`

	if err := os.WriteFile(agentFile, []byte(content), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	_, err := ParseAgentFile(agentFile)
	if err == nil {
		t.Errorf("expected error for missing name, got nil")
	}
}

func TestParseAgentFile_MissingDescription(t *testing.T) {
	dir := t.TempDir()
	agentFile := filepath.Join(dir, "AGENT.md")
	content := `---
name: noDesc
---

body`

	if err := os.WriteFile(agentFile, []byte(content), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	_, err := ParseAgentFile(agentFile)
	if err == nil {
		t.Errorf("expected error for missing description, got nil")
	}
}

func TestParseAgentFile_NoFrontmatter(t *testing.T) {
	dir := t.TempDir()
	agentFile := filepath.Join(dir, "AGENT.md")
	content := `Just a plain markdown file without frontmatter.`

	if err := os.WriteFile(agentFile, []byte(content), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	_, err := ParseAgentFile(agentFile)
	if err == nil {
		t.Errorf("expected error for missing frontmatter, got nil")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/multi/ -run TestParseAgentFile -v`

Expected: FAIL — package does not exist yet

- [ ] **Step 3: Write implementation**

Create `internal/multi/agent_def.go`:

```go
package multi

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// AgentDef represents a fully loaded expert agent definition.
type AgentDef struct {
	Name        string    `yaml:"name"`
	Description string    `yaml:"description"`
	LLM         LLMConfig `yaml:"llm"`
	Tools       []string  `yaml:"tools"`
	Prompt      string    // body of AGENT.md (after frontmatter)
	Path        string    // filesystem path to agent directory
}

// LLMConfig holds per-agent LLM configuration overrides.
type LLMConfig struct {
	Provider    string  `yaml:"provider"`
	Model       string  `yaml:"model"`
	Temperature float64 `yaml:"temperature"`
}

// HasCustomLLM returns true if the agent specifies its own LLM configuration.
func (c LLMConfig) HasCustomLLM() bool {
	return c.Provider != "" || c.Model != ""
}

// ParseAgentFile parses an AGENT.md file, extracting YAML frontmatter and body.
func ParseAgentFile(path string) (*AgentDef, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read agent file: %w", err)
	}

	content := string(data)

	// Detect YAML frontmatter (starts with ---)
	if !strings.HasPrefix(content, "---") {
		return nil, fmt.Errorf("agent file must start with YAML frontmatter (---)")
	}

	// Find closing ---
	rest := content[3:] // skip first ---
	endIdx := strings.Index(rest, "\n---")
	if endIdx == -1 {
		return nil, fmt.Errorf("agent file missing closing frontmatter (---)")
	}

	frontmatter := rest[:endIdx]
	body := strings.TrimSpace(rest[endIdx+4:]) // +4 skips \n---

	// Parse YAML frontmatter
	var agent AgentDef
	if err := yaml.Unmarshal([]byte(frontmatter), &agent); err != nil {
		return nil, fmt.Errorf("parse frontmatter: %w", err)
	}

	if agent.Name == "" {
		return nil, fmt.Errorf("agent name is required in frontmatter")
	}
	if agent.Description == "" {
		return nil, fmt.Errorf("agent description is required in frontmatter")
	}

	agent.Prompt = body
	return &agent, nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/multi/ -run TestParseAgentFile -v`

Expected: PASS (all 5 tests)

- [ ] **Step 5: Commit**

```bash
git add internal/multi/agent_def.go internal/multi/agent_def_test.go
git commit -m "feat(multi): add AgentDef struct and AGENT.md parser"
```

---

### Task 2: AgentManager

**Files:**
- Create: `internal/multi/manager.go`
- Create: `internal/multi/manager_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/multi/manager_test.go`:

```go
package multi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createTestAgent(t *testing.T, dir, name, description string) {
	t.Helper()
	agentDir := filepath.Join(dir, name)
	if err := os.MkdirAll(agentDir, 0755); err != nil {
		t.Fatalf("create agent dir: %v", err)
	}
	content := fmt.Sprintf(`---
name: %s
description: "%s"
---

你是 %s。`, name, description, name)
	if err := os.WriteFile(filepath.Join(agentDir, "AGENT.md"), []byte(content), 0644); err != nil {
		t.Fatalf("write agent file: %v", err)
	}
}

func TestNewAgentManager_EmptyDir(t *testing.T) {
	dir := t.TempDir()

	mgr, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mgr.ListAgents()) != 0 {
		t.Errorf("expected 0 agents, got %d", len(mgr.ListAgents()))
	}
}

func TestNewAgentManager_NonExistentDir(t *testing.T) {
	mgr, err := NewAgentManager("/nonexistent/path")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mgr.ListAgents()) != 0 {
		t.Errorf("expected 0 agents for nonexistent dir")
	}
}

func TestNewAgentManager_EmptyPath(t *testing.T) {
	mgr, err := NewAgentManager("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(mgr.ListAgents()) != 0 {
		t.Errorf("expected 0 agents for empty path")
	}
}

func TestNewAgentManager_LoadsMultipleAgents(t *testing.T) {
	dir := t.TempDir()
	createTestAgent(t, dir, "coder", "编写代码")
	createTestAgent(t, dir, "reviewer", "代码审查")

	mgr, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	agents := mgr.ListAgents()
	if len(agents) != 2 {
		t.Fatalf("expected 2 agents, got %d", len(agents))
	}
}

func TestAgentManager_GetAgent(t *testing.T) {
	dir := t.TempDir()
	createTestAgent(t, dir, "coder", "编写代码")

	mgr, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	agent := mgr.GetAgent("coder")
	if agent == nil {
		t.Fatalf("expected to find agent 'coder'")
	}
	if agent.Name != "coder" {
		t.Errorf("expected name 'coder', got '%s'", agent.Name)
	}

	notFound := mgr.GetAgent("nonexistent")
	if notFound != nil {
		t.Errorf("expected nil for nonexistent agent")
	}
}

func TestAgentManager_GetCatalog(t *testing.T) {
	dir := t.TempDir()
	createTestAgent(t, dir, "coder", "编写代码")
	createTestAgent(t, dir, "reviewer", "代码审查")

	mgr, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	catalog := mgr.GetCatalog()
	if catalog == "" {
		t.Errorf("expected non-empty catalog")
	}
	if !strings.Contains(catalog, "coder") || !strings.Contains(catalog, "reviewer") {
		t.Errorf("catalog should contain both agent names, got: %s", catalog)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/multi/ -run TestNewAgentManager -v && go test ./internal/multi/ -run TestAgentManager -v`

Expected: FAIL — `NewAgentManager` undefined

- [ ] **Step 3: Write implementation**

Create `internal/multi/manager.go`:

```go
package multi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AgentManager loads and manages expert agent definitions from a directory.
type AgentManager struct {
	agents   []*AgentDef
	agentDir string
}

// NewAgentManager creates an AgentManager and loads all agents from the directory.
// Returns an empty manager (no error) if directory is empty or does not exist.
func NewAgentManager(agentDir string) (*AgentManager, error) {
	m := &AgentManager{
		agents:   make([]*AgentDef, 0),
		agentDir: agentDir,
	}
	if err := m.loadAgents(); err != nil {
		return nil, err
	}
	return m, nil
}

// loadAgents scans the agents directory for subdirectories containing AGENT.md.
func (m *AgentManager) loadAgents() error {
	if m.agentDir == "" {
		return nil
	}
	if _, err := os.Stat(m.agentDir); os.IsNotExist(err) {
		return nil
	}

	entries, err := os.ReadDir(m.agentDir)
	if err != nil {
		return fmt.Errorf("read agents dir: %w", err)
	}

	for _, entry := range entries {
		entryPath := filepath.Join(m.agentDir, entry.Name())
		info, err := os.Stat(entryPath)
		if err != nil || !info.IsDir() {
			continue
		}

		agentFile := filepath.Join(entryPath, "AGENT.md")
		if _, err := os.Stat(agentFile); os.IsNotExist(err) {
			continue
		}

		agent, err := ParseAgentFile(agentFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: skip agent %s: %v\n", entry.Name(), err)
			continue
		}
		agent.Path = entryPath
		m.agents = append(m.agents, agent)
	}
	return nil
}

// ListAgents returns all loaded agent definitions.
func (m *AgentManager) ListAgents() []*AgentDef {
	return m.agents
}

// GetAgent returns an agent by name, or nil if not found.
func (m *AgentManager) GetAgent(name string) *AgentDef {
	for _, a := range m.agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// GetCatalog returns a formatted string of all agents' names and descriptions,
// suitable for injection into a Router prompt.
func (m *AgentManager) GetCatalog() string {
	if len(m.agents) == 0 {
		return ""
	}

	var sb strings.Builder
	for _, a := range m.agents {
		sb.WriteString(fmt.Sprintf("- %s: %s\n", a.Name, a.Description))
	}
	return sb.String()
}

// HasAgents returns whether any agents are loaded.
func (m *AgentManager) HasAgents() bool {
	return len(m.agents) > 0
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/multi/ -v`

Expected: PASS (all tests)

- [ ] **Step 5: Commit**

```bash
git add internal/multi/manager.go internal/multi/manager_test.go
git commit -m "feat(multi): add AgentManager to load and manage expert agents"
```

---

### Task 3: Router

**Files:**
- Create: `internal/multi/router.go`
- Create: `internal/multi/router_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/multi/router_test.go`:

```go
package multi

import (
	"context"
	"testing"

	"github.com/zhangzhen/ai-agent/internal/llm"
)

// mockProvider is a test double that returns a fixed response.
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
	agents := []*AgentDef{
		{Name: "coder", Description: "编写代码"},
	}
	// provider is nil — if Router tries to call LLM, it will panic
	router := NewRouter(nil, agents)

	agent, err := router.Route(context.Background(), "任何步骤描述")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if agent == nil || agent.Name != "coder" {
		t.Errorf("expected 'coder' agent, got %v", agent)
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
		t.Errorf("expected 'reviewer' agent, got %v", agent)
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
		t.Errorf("expected fallback to first agent 'coder', got %v", agent)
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
		t.Errorf("expected fallback to first agent 'coder', got %v", agent)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/multi/ -run TestRouter -v`

Expected: FAIL — `NewRouter` undefined

- [ ] **Step 3: Write implementation**

Create `internal/multi/router.go`:

```go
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
// provider can be nil if there are 0 or 1 agents (no LLM call needed).
func NewRouter(provider llm.Provider, agents []*AgentDef) *Router {
	return &Router{
		provider: provider,
		agents:   agents,
	}
}

// Route selects the best agent for the given step description.
// Returns nil if no agents are available.
// Returns the single agent directly if only one is available (no LLM call).
// Uses LLM to decide when multiple agents are available.
func (r *Router) Route(ctx context.Context, stepDescription string) (*AgentDef, error) {
	if len(r.agents) == 0 {
		return nil, nil
	}
	if len(r.agents) == 1 {
		return r.agents[0], nil
	}

	// Build catalog for prompt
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
		// LLM call failed — fallback to first agent
		return r.agents[0], nil
	}

	// Parse response
	agentName := r.parseResponse(resp.Content)
	if agent := r.findAgent(agentName); agent != nil {
		return agent, nil
	}

	// Fallback to first agent if name not found
	return r.agents[0], nil
}

// parseResponse extracts agent name from LLM response.
func (r *Router) parseResponse(content string) string {
	content = strings.TrimSpace(content)

	// Try JSON parse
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

	// Fallback: try to find a known agent name in the response
	for _, a := range r.agents {
		if strings.Contains(content, a.Name) {
			return a.Name
		}
	}

	return ""
}

// findAgent looks up an agent by name.
func (r *Router) findAgent(name string) *AgentDef {
	for _, a := range r.agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/multi/ -run TestRouter -v`

Expected: PASS (all 5 tests)

- [ ] **Step 5: Commit**

```bash
git add internal/multi/router.go internal/multi/router_test.go
git commit -m "feat(multi): add Router for LLM-based step-to-agent dispatch"
```

---

### Task 4: Configuration changes

**Files:**
- Modify: `internal/config/config.go`

- [ ] **Step 1: Add AgentsConfig struct and wire into Config**

In `internal/config/config.go`, add the struct after `SkillsConfig`:

```go
// AgentsConfig holds multi-agent system settings.
type AgentsConfig struct {
	Dir string `mapstructure:"dir"`
}
```

Add field to `Config` struct (after `Skills`):

```go
Agents AgentsConfig `mapstructure:"agents"`
```

- [ ] **Step 2: Add default and expand path**

In `setDefaults()` function, add after the skills defaults:

```go
// Agents defaults
v.SetDefault("agents.dir", "~/.ai-agent/agents")
```

In `Load()` function, add after `cfg.Skills.Dir = expandHome(cfg.Skills.Dir)`:

```go
// Expand ~ in Agents.Dir
cfg.Agents.Dir = expandHome(cfg.Agents.Dir)
```

- [ ] **Step 3: Verify compilation**

Run: `go build ./...`

Expected: SUCCESS

- [ ] **Step 4: Commit**

```bash
git add internal/config/config.go
git commit -m "feat(config): add agents.dir configuration for multi-agent system"
```

---

### Task 5: Executor extension — ExecuteStepWithAgent

**Files:**
- Modify: `internal/executor/executor.go`

- [ ] **Step 1: Add ExecuteStepWithAgent method**

Add this method after the existing `ExecuteStep` method in `internal/executor/executor.go`:

```go
// ExecuteStepWithAgent executes a step using the specified agent's prompt as system context.
// When agentPrompt is non-empty, it replaces the default skill prompt.
// When provider is non-nil, it overrides the executor's default provider for this step.
func (e *Executor) ExecuteStepWithAgent(ctx context.Context, state *memory.WorkingState, agentPrompt string, provider llm.Provider) (string, bool, error) {
	// Swap provider temporarily if agent specifies one
	origProvider := e.provider
	if provider != nil {
		e.provider = provider
	}
	defer func() { e.provider = origProvider }()

	// Swap skill prompt temporarily
	origSkillPrompt := e.skillPrompt
	if agentPrompt != "" {
		e.skillPrompt = agentPrompt
	}
	defer func() { e.skillPrompt = origSkillPrompt }()

	return e.ExecuteStep(ctx, state)
}
```

- [ ] **Step 2: Verify compilation**

Run: `go build ./...`

Expected: SUCCESS

- [ ] **Step 3: Commit**

```bash
git add internal/executor/executor.go
git commit -m "feat(executor): add ExecuteStepWithAgent for per-step agent config"
```

---

### Task 6: Agent integration — wire AgentManager + Router into executePlan

**Files:**
- Modify: `internal/agent/agent.go`

- [ ] **Step 1: Add imports and struct fields**

Add import for the multi package:

```go
"github.com/zhangzhen/ai-agent/internal/multi"
```

Add fields to the `Agent` struct (after `skillMgr`):

```go
agentMgr *multi.AgentManager
router   *multi.Router
```

Add a new event type constant (after `EventTaskFailed`):

```go
EventAgentSelected
```

- [ ] **Step 2: Update the New function signature**

Change the `New` function to accept `agentMgr`:

```go
func New(cfg *config.Config, provider llm.Provider, runtime *docker.Runtime, store *memory.Store, skillMgr *skill.SkillManager, agentMgr *multi.AgentManager) *Agent {
	var router *multi.Router
	if agentMgr != nil && agentMgr.HasAgents() {
		router = multi.NewRouter(provider, agentMgr.ListAgents())
	}

	return &Agent{
		cfg:      cfg,
		provider: provider,
		runtime:  runtime,
		store:    store,
		planner:  planner.New(provider),
		skillMgr: skillMgr,
		agentMgr: agentMgr,
		router:   router,
	}
}
```

- [ ] **Step 3: Modify executePlan to use Router**

In the `executePlan` method, after getting `step` and before creating the executor, add Router logic:

```go
// Route step to appropriate agent
var agentDef *multi.AgentDef
if a.router != nil {
	agentDef, err = a.router.Route(ctx, step.Description)
	if err != nil {
		agentDef = nil // fallback to default
	}
	if agentDef != nil {
		a.emit(Event{
			Type:    EventAgentSelected,
			Message: fmt.Sprintf("已选择 Agent: %s", agentDef.Name),
			Data:    agentDef,
		})
	}
}
```

Then change the executor execution call. Replace the existing:

```go
result, success, err := exec.ExecuteStep(ctx, state)
```

With:

```go
var result string
var success bool
if agentDef != nil {
	// Use agent-specific prompt; create provider if agent has custom LLM
	var agentProvider llm.Provider
	if agentDef.LLM.HasCustomLLM() {
		providerName := agentDef.LLM.Provider
		if providerName == "" {
			providerName = a.cfg.LLM.DefaultProvider
		}
		providerCfg := a.cfg.LLM.Providers[providerName]
		if agentDef.LLM.Model != "" {
			providerCfg.Model = agentDef.LLM.Model
		}
		if agentDef.LLM.Temperature > 0 {
			providerCfg.Temperature = agentDef.LLM.Temperature
		}
		agentProvider, _ = llm.NewProvider(providerName, providerCfg)
	}
	result, success, err = exec.ExecuteStepWithAgent(ctx, state, agentDef.Prompt, agentProvider)
} else {
	result, success, err = exec.ExecuteStep(ctx, state)
}
```

- [ ] **Step 4: Add GetAgentManager accessor**

Add after `GetSkillManager`:

```go
// GetAgentManager returns the agent manager (for slash commands).
func (a *Agent) GetAgentManager() *multi.AgentManager {
	return a.agentMgr
}
```

- [ ] **Step 5: Verify compilation**

Run: `go build ./...`

Expected: FAIL — `cmd/agent/main.go` still passes old argument count to `agent.New`. We'll fix that in Task 7.

Actually, to make intermediate compilation pass, temporarily check: the call in `main.go` needs updating. This will be handled in Task 7, but let's verify the `internal/` packages compile:

Run: `go build ./internal/...`

Expected: SUCCESS

- [ ] **Step 6: Commit**

```bash
git add internal/agent/agent.go
git commit -m "feat(agent): integrate AgentManager and Router into executePlan loop"
```

---

### Task 7: CLI integration

**Files:**
- Modify: `cmd/agent/main.go`

- [ ] **Step 1: Add import and init AgentManager**

Add import:

```go
"github.com/zhangzhen/ai-agent/internal/multi"
```

After the SkillManager init (step 5 in main), add:

```go
// 6. Init AgentManager
agentMgr, err := multi.NewAgentManager(cfg.Agents.Dir)
if err != nil {
	fmt.Fprintf(os.Stderr, "初始化 Agent 管理器失败: %v\n", err)
	os.Exit(1)
}
```

- [ ] **Step 2: Update agent.New call**

Change the `agent.New` call to pass `agentMgr`:

```go
ag := agent.New(cfg, provider, runtime, store, skillMgr, agentMgr)
```

- [ ] **Step 3: Add welcome message for agents**

After the skills welcome line, add:

```go
agents := agentMgr.ListAgents()
if len(agents) > 0 {
	infoColor.Printf("已加载 %d 个专家 Agent\n", len(agents))
}
```

- [ ] **Step 4: Add EventAgentSelected handler**

In `createEventHandler`, add a new case:

```go
case agent.EventAgentSelected:
	toolColor.Printf("  🤖 %s\n", event.Message)
```

- [ ] **Step 5: Add /agents slash command**

In `handleSlashCommand`, add a case before the `default`:

```go
case cmd == "agents" || cmd == "专家":
	printAgentList(ag)
```

Add the `printAgentList` function:

```go
func printAgentList(ag *agent.Agent) {
	mgr := ag.GetAgentManager()
	if mgr == nil || !mgr.HasAgents() {
		infoColor.Println("暂无已加载的专家 Agent。请在 agents 目录中添加 Agent 文件夹。")
		return
	}
	titleColor.Println("已加载的专家 Agent：")
	for _, a := range mgr.ListAgents() {
		llmInfo := "默认"
		if a.LLM.HasCustomLLM() {
			if a.LLM.Model != "" {
				llmInfo = a.LLM.Model
			}
			if a.LLM.Provider != "" {
				llmInfo = a.LLM.Provider + "/" + llmInfo
			}
		}
		fmt.Printf("  %-12s — %s [%s]\n", a.Name, a.Description, llmInfo)
	}
	fmt.Println()
}
```

- [ ] **Step 6: Add help entry**

In `printHelp`, add after the `/clear` line:

```go
fmt.Println("  /agents 或 /专家             — 列出所有专家 Agent")
```

- [ ] **Step 7: Verify compilation and build**

Run: `go build -o ai-agent ./cmd/agent/`

Expected: SUCCESS

- [ ] **Step 8: Commit**

```bash
git add cmd/agent/main.go
git commit -m "feat(cli): integrate multi-agent system with CLI, events, and /agents command"
```

---

### Task 8: Update agent_test.go for new New() signature

**Files:**
- Modify: `internal/agent/agent_test.go`

- [ ] **Step 1: Fix test compilation**

The tests in `agent_test.go` directly construct `&Agent{...}` so they don't call `New()` — but verify compilation:

Run: `go test ./internal/agent/ -run TestClear -v`

If tests fail due to import issues, add `"github.com/zhangzhen/ai-agent/internal/multi"` import and update any test that calls `New()`.

Expected: PASS (the existing tests construct Agent structs directly, so the `New()` signature change doesn't affect them)

- [ ] **Step 2: Commit (if changes were needed)**

Only commit if changes were actually needed:

```bash
git add internal/agent/agent_test.go
git commit -m "test: update agent tests for new New() signature"
```

---

### Task 9: Final verification

- [ ] **Step 1: Run all tests**

Run: `go test ./... -v`

Expected: All tests PASS

- [ ] **Step 2: Run vet**

Run: `go vet ./...`

Expected: No issues

- [ ] **Step 3: Build final binary**

Run: `go build -o ai-agent ./cmd/agent/`

Expected: Binary created successfully

- [ ] **Step 4: Verify help output**

Run: `./ai-agent -h` or visually inspect that `printHelp` contains the new `/agents` entry.
