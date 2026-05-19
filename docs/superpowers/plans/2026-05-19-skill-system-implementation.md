# Skill 系统实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 ai-agent 添加 Skill 系统，支持从本地目录加载 SKILL.md 文件，自动匹配或手动激活后将领域指令注入 LLM prompt。

**Architecture:** 新建 `internal/skill/` 包负责解析和管理 skill。Agent 引擎在 Run() 时调用 SkillManager 匹配并获取 prompt，注入到 Planner 和 Executor 的 system prompt 中。CLI 增加 `/skill` 斜杠命令用于手动管理。

**Tech Stack:** Go, YAML frontmatter 解析（`gopkg.in/yaml.v3`）

---

## 文件结构

```
internal/skill/
├── skill.go          # Skill 结构体 + ParseSkillFile() 解析器
└── manager.go        # SkillManager：加载、匹配、激活、生成 prompt

examples/skills/linux-admin/
└── SKILL.md          # 内置示例 skill
```

**修改的文件：**
- `internal/config/config.go` — 增加 SkillsConfig
- `internal/planner/planner.go` — CreatePlan 接受 skillPrompt
- `internal/executor/executor.go` — New() 接受 skillPrompt
- `internal/agent/agent.go` — 集成 SkillManager
- `cmd/agent/main.go` — 初始化 SkillManager + `/skill` 命令
- `configs/config.yaml` — 增加 skills 配置段

---

## Task 1: Skill 结构与解析器

**Files:**
- Create: `internal/skill/skill.go`

- [ ] **Step 1: 创建 skill.go**

```go
package skill

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Skill 表示一个已加载的技能
type Skill struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Body        string // SKILL.md 正文（去掉 frontmatter）
	Path        string // skill 目录路径
	Active      bool   // 当前是否激活
	AutoMatched bool   // 是否通过自动匹配激活（任务结束后自动停用）
}

// ParseSkillFile 解析 SKILL.md 文件，提取 frontmatter 和正文
func ParseSkillFile(path string) (*Skill, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read skill file: %w", err)
	}

	content := string(data)

	// 检测 YAML frontmatter（以 --- 开头和结束）
	if !strings.HasPrefix(content, "---") {
		return nil, fmt.Errorf("skill file must start with YAML frontmatter (---)")
	}

	// 找第二个 ---
	rest := content[3:] // 跳过第一个 ---
	endIdx := strings.Index(rest, "\n---")
	if endIdx == -1 {
		return nil, fmt.Errorf("skill file missing closing frontmatter (---)")
	}

	frontmatter := rest[:endIdx]
	body := strings.TrimSpace(rest[endIdx+4:]) // +4 跳过 \n---

	// 解析 YAML frontmatter
	var skill Skill
	if err := yaml.Unmarshal([]byte(frontmatter), &skill); err != nil {
		return nil, fmt.Errorf("parse frontmatter: %w", err)
	}

	if skill.Name == "" {
		return nil, fmt.Errorf("skill name is required in frontmatter")
	}
	if skill.Description == "" {
		return nil, fmt.Errorf("skill description is required in frontmatter")
	}

	skill.Body = body
	return &skill, nil
}
```

- [ ] **Step 2: 安装 yaml 依赖并验证编译**

```bash
go get gopkg.in/yaml.v3
go build ./internal/skill/
```

- [ ] **Step 3: 提交**

```bash
git add internal/skill/skill.go go.mod go.sum
git commit -m "feat(skill): 实现 Skill 结构体与 SKILL.md 解析器"
```

---

## Task 2: Skill Manager

**Files:**
- Create: `internal/skill/manager.go`

- [ ] **Step 1: 创建 manager.go**

```go
package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SkillManager 管理所有 skill 的加载、匹配和激活
type SkillManager struct {
	skills    []*Skill
	active    map[string]bool
	skillsDir string
	autoMatch bool
}

// NewSkillManager 创建 SkillManager 并加载 skills 目录
func NewSkillManager(skillsDir string, autoMatch bool) (*SkillManager, error) {
	m := &SkillManager{
		skills:    make([]*Skill, 0),
		active:    make(map[string]bool),
		skillsDir: skillsDir,
		autoMatch: autoMatch,
	}

	if err := m.LoadSkills(); err != nil {
		return nil, err
	}

	return m, nil
}

// LoadSkills 扫描 skills 目录，解析所有 SKILL.md
func (m *SkillManager) LoadSkills() error {
	m.skills = m.skills[:0]

	if m.skillsDir == "" {
		return nil
	}

	// 目录不存在则跳过（不报错）
	if _, err := os.Stat(m.skillsDir); os.IsNotExist(err) {
		return nil
	}

	entries, err := os.ReadDir(m.skillsDir)
	if err != nil {
		return fmt.Errorf("read skills dir: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		skillFile := filepath.Join(m.skillsDir, entry.Name(), "SKILL.md")
		if _, err := os.Stat(skillFile); os.IsNotExist(err) {
			continue
		}

		skill, err := ParseSkillFile(skillFile)
		if err != nil {
			// 解析失败的 skill 跳过，打印警告
			fmt.Fprintf(os.Stderr, "warning: skip skill %s: %v\n", entry.Name(), err)
			continue
		}

		skill.Path = filepath.Join(m.skillsDir, entry.Name())
		m.skills = append(m.skills, skill)
	}

	return nil
}

// MatchSkills 根据任务描述匹配 skill，返回匹配的 skill name 列表
func (m *SkillManager) MatchSkills(taskGoal string) []string {
	if !m.autoMatch {
		return nil
	}

	var matched []string
	goalWords := tokenize(taskGoal)

	for _, s := range m.skills {
		descWords := tokenize(s.Description)
		hits := 0
		for _, dw := range descWords {
			if len(dw) < 2 {
				continue // 跳过单字符
			}
			for _, gw := range goalWords {
				if strings.Contains(gw, dw) || strings.Contains(dw, gw) {
					hits++
					break
				}
			}
		}
		// 阈值：至少 2 个关键词命中
		if hits >= 2 {
			matched = append(matched, s.Name)
		}
	}

	return matched
}

// ActivateSkill 手动激活指定 skill
func (m *SkillManager) ActivateSkill(name string) error {
	for _, s := range m.skills {
		if s.Name == name {
			s.Active = true
			m.active[name] = true
			return nil
		}
	}
	return fmt.Errorf("skill not found: %s", name)
}

// DeactivateSkill 手动停用指定 skill
func (m *SkillManager) DeactivateSkill(name string) error {
	for _, s := range m.skills {
		if s.Name == name {
			s.Active = false
			delete(m.active, name)
			return nil
		}
	}
	return fmt.Errorf("skill not found: %s", name)
}

// ActivateMatched 自动激活匹配的 skill（标记为 AutoMatched）
func (m *SkillManager) ActivateMatched(names []string) {
	for _, name := range names {
		for _, s := range m.skills {
			if s.Name == name && !s.Active {
				s.Active = true
				s.AutoMatched = true
				m.active[name] = true
			}
		}
	}
}

// DeactivateAutoMatched 停用所有自动匹配激活的 skill（保留手动激活的）
func (m *SkillManager) DeactivateAutoMatched() {
	for _, s := range m.skills {
		if s.AutoMatched {
			s.Active = false
			s.AutoMatched = false
			delete(m.active, s.Name)
		}
	}
}

// GetActivePrompt 返回所有激活 skill 的指令文本
func (m *SkillManager) GetActivePrompt() string {
	var parts []string
	for _, s := range m.skills {
		if s.Active {
			parts = append(parts, fmt.Sprintf("### [%s]\n%s", s.Name, s.Body))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "## 已激活的技能\n\n" + strings.Join(parts, "\n\n")
}

// ListSkills 返回所有已加载的 skill
func (m *SkillManager) ListSkills() []*Skill {
	return m.skills
}

// tokenize 对中文文本做简单分词（按标点、空格、常见连接符切分）
func tokenize(text string) []string {
	// 替换常见标点为空格
	replacer := strings.NewReplacer(
		"，", " ", "。", " ", "、", " ", "；", " ", "：", " ",
		"！", " ", "？", " ", "（", " ", "）", " ",
		",", " ", ".", " ", ";", " ", ":", " ",
		"!", " ", "?", " ", "(", " ", ")", " ",
		"\n", " ", "\t", " ",
	)
	text = replacer.Replace(text)

	words := strings.Fields(text)

	// 过滤停用词和短词
	var result []string
	stopWords := map[string]bool{
		"的": true, "了": true, "在": true, "是": true, "和": true,
		"与": true, "或": true, "等": true, "用": true, "到": true,
		"对": true, "将": true, "从": true, "把": true, "被": true,
		"给": true, "让": true, "向": true, "当": true, "需要": true,
		"使用": true, "进行": true, "可以": true, "一个": true,
	}

	for _, w := range words {
		w = strings.TrimSpace(w)
		if w == "" || stopWords[w] {
			continue
		}
		result = append(result, w)
	}

	return result
}
```

- [ ] **Step 2: 验证编译**

```bash
go build ./internal/skill/
```

- [ ] **Step 3: 提交**

```bash
git add internal/skill/manager.go
git commit -m "feat(skill): 实现 SkillManager（加载、匹配、激活、prompt 生成）"
```

---

## Task 3: 配置项增加

**Files:**
- Modify: `internal/config/config.go`
- Modify: `configs/config.yaml`

- [ ] **Step 1: 在 config.go 中增加 SkillsConfig**

在 `Config` struct 中增加：
```go
type Config struct {
	LLM     LLMConfig     `mapstructure:"llm"`
	Docker  DockerConfig  `mapstructure:"docker"`
	Agent   AgentConfig   `mapstructure:"agent"`
	Storage StorageConfig `mapstructure:"storage"`
	Skills  SkillsConfig  `mapstructure:"skills"`
}

type SkillsConfig struct {
	Dir       string `mapstructure:"dir"`
	AutoMatch bool   `mapstructure:"auto_match"`
}
```

在 `setDefaults()` 中增加：
```go
v.SetDefault("skills.dir", "~/.ai-agent/skills")
v.SetDefault("skills.auto_match", true)
```

在 `Load()` 中 `expandHome` 也处理 `cfg.Skills.Dir`：
```go
cfg.Skills.Dir = expandHome(cfg.Skills.Dir)
```

- [ ] **Step 2: 更新 configs/config.yaml**

在文件末尾增加：
```yaml
skills:
  dir: "~/.ai-agent/skills"
  auto_match: true
```

- [ ] **Step 3: 验证编译**

```bash
go build ./cmd/agent/
```

- [ ] **Step 4: 提交**

```bash
git add internal/config/config.go configs/config.yaml
git commit -m "feat(skill): 增加 skills 配置项（dir, auto_match）"
```

---

## Task 4: Planner 支持 skill prompt 注入

**Files:**
- Modify: `internal/planner/planner.go`

- [ ] **Step 1: 修改 CreatePlan 签名，接受 skillPrompt 参数**

将 `CreatePlan` 从：
```go
func (p *Planner) CreatePlan(ctx context.Context, goal string) (*memory.Plan, error) {
```

改为：
```go
func (p *Planner) CreatePlan(ctx context.Context, goal string, skillPrompt string) (*memory.Plan, error) {
```

修改内部 messages 构建：
```go
func (p *Planner) CreatePlan(ctx context.Context, goal string, skillPrompt string) (*memory.Plan, error) {
	systemContent := planSystemPrompt
	if skillPrompt != "" {
		systemContent = systemContent + "\n\n" + skillPrompt
	}

	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: systemContent},
		{Role: llm.RoleUser, Content: "请为以下任务制定执行计划：\n\n" + goal},
	}

	// ... 其余逻辑不变
```

同样修改 `Replan`：
```go
func (p *Planner) Replan(ctx context.Context, state *memory.WorkingState, failReason string, skillPrompt string) (*memory.Plan, error) {
	systemContent := replanSystemPrompt
	if skillPrompt != "" {
		systemContent = systemContent + "\n\n" + skillPrompt
	}

	// ... 其余逻辑不变
```

- [ ] **Step 2: 验证编译（会失败，因为 agent.go 还在用旧签名）**

先不运行，直接进入下一步。

- [ ] **Step 3: 提交**

```bash
git add internal/planner/planner.go
git commit -m "feat(skill): Planner 支持 skillPrompt 注入"
```

---

## Task 5: Executor 支持 skill prompt 注入

**Files:**
- Modify: `internal/executor/executor.go`

- [ ] **Step 1: 修改 New() 和 ExecuteStep() 支持 skillPrompt**

将 `Executor` struct 增加 `skillPrompt` 字段：

```go
type Executor struct {
	provider     llm.Provider
	tools        []tool.Tool
	maxIters     int
	conversation *memory.Conversation
	skillPrompt  string
}

func New(provider llm.Provider, tools []tool.Tool, maxIters int, skillPrompt string) *Executor {
	return &Executor{
		provider:     provider,
		tools:        tools,
		maxIters:     maxIters,
		conversation: memory.NewConversation(50),
		skillPrompt:  skillPrompt,
	}
}
```

修改 `ExecuteStep` 中 system prompt 的注入：

```go
func (e *Executor) ExecuteStep(ctx context.Context, state *memory.WorkingState) (string, bool, error) {
	step := state.GetCurrentStep()
	if step == nil {
		return "", false, fmt.Errorf("no current step to execute")
	}

	step.Status = "running"

	// 构建 system prompt（原有 + skill）
	systemContent := stepSystemPrompt
	if e.skillPrompt != "" {
		systemContent = systemContent + "\n\n" + e.skillPrompt
	}

	// Reset conversation and set up messages
	e.conversation.Reset()
	e.conversation.Add(llm.Message{
		Role:    llm.RoleSystem,
		Content: systemContent,
	})
	// ... 其余逻辑不变
```

- [ ] **Step 2: 提交**

```bash
git add internal/executor/executor.go
git commit -m "feat(skill): Executor 支持 skillPrompt 注入"
```

---

## Task 6: Agent 引擎集成 SkillManager

**Files:**
- Modify: `internal/agent/agent.go`

- [ ] **Step 1: 引入 skill 包并修改 Agent struct**

增加 import：
```go
"github.com/zhangzhen/ai-agent/internal/skill"
```

修改 Agent struct：
```go
type Agent struct {
	cfg         *config.Config
	provider    llm.Provider
	runtime     *docker.Runtime
	store       *memory.Store
	planner     *planner.Planner
	onEvent     EventHandler
	containerID string
	lastState   *memory.WorkingState
	skillMgr    *skill.SkillManager
}
```

修改 `New()`:
```go
func New(cfg *config.Config, provider llm.Provider, runtime *docker.Runtime, store *memory.Store, skillMgr *skill.SkillManager) *Agent {
	return &Agent{
		cfg:      cfg,
		provider: provider,
		runtime:  runtime,
		store:    store,
		planner:  planner.New(provider),
		skillMgr: skillMgr,
	}
}
```

- [ ] **Step 2: 修改 Run() 集成 skill 匹配和 prompt 注入**

在 Run() 中，创建计划之前：
```go
// 自动匹配 skill
matched := a.skillMgr.MatchSkills(goal)
a.skillMgr.ActivateMatched(matched)
skillPrompt := a.skillMgr.GetActivePrompt()
```

修改 CreatePlan 调用：
```go
plan, err := a.planner.CreatePlan(ctx, goal, skillPrompt)
```

- [ ] **Step 3: 修改 executePlan() 传递 skillPrompt 给 Executor**

```go
func (a *Agent) executePlan(ctx context.Context, state *memory.WorkingState, tools []tool.Tool) (string, error) {
	skillPrompt := a.skillMgr.GetActivePrompt()
	// ...
	for {
		// ...
		exec := executor.New(a.provider, tools, a.cfg.Agent.MaxStepIters, skillPrompt)
		// ...
	}
}
```

修改 Replan 调用：
```go
newPlan, err := a.planner.Replan(ctx, state, result, skillPrompt)
```

- [ ] **Step 4: 在 Run() 结束时停用自动匹配的 skill**

在 return 之前：
```go
// 停用自动匹配激活的 skill（保留手动激活的）
a.skillMgr.DeactivateAutoMatched()
```

- [ ] **Step 5: 增加 GetSkillManager() 方法供 CLI 使用**

```go
func (a *Agent) GetSkillManager() *skill.SkillManager {
	return a.skillMgr
}
```

- [ ] **Step 6: 验证编译**

```bash
go build ./internal/agent/
```

此时可能因为 cmd/agent/main.go 调用了旧的 `agent.New()` 签名而编译失败。先提交 agent 部分。

- [ ] **Step 7: 提交**

```bash
git add internal/agent/agent.go
git commit -m "feat(skill): Agent 引擎集成 SkillManager"
```

---

## Task 7: CLI 集成（main.go + /skill 命令）

**Files:**
- Modify: `cmd/agent/main.go`

- [ ] **Step 1: 初始化 SkillManager**

在 main() 中，创建 Agent 之前：

```go
// Init SkillManager
skillMgr, err := skill.NewSkillManager(cfg.Skills.Dir, cfg.Skills.AutoMatch)
if err != nil {
	fmt.Fprintf(os.Stderr, "初始化技能管理器失败: %v\n", err)
	os.Exit(1)
}
```

增加 import：
```go
"github.com/zhangzhen/ai-agent/internal/skill"
```

修改 Agent 创建：
```go
ag := agent.New(cfg, provider, runtime, store, skillMgr)
```

欢迎信息中增加 skill 数量：
```go
skills := skillMgr.ListSkills()
if len(skills) > 0 {
	infoColor.Printf("已加载 %d 个技能\n", len(skills))
}
```

- [ ] **Step 2: 增加 /skill 斜杠命令处理**

修改 `handleSlashCommand` 函数，增加 skill 相关命令：

```go
func handleSlashCommand(input string, ag *agent.Agent) {
	cmd := strings.TrimPrefix(input, "/")
	cmd = strings.TrimSpace(cmd)

	switch {
	case cmd == "记忆" || cmd == "memory":
		fmt.Println(ag.GetMemoryInfo())
	case cmd == "帮助" || cmd == "help":
		printHelp()
	case cmd == "skill" || cmd == "技能":
		printSkillList(ag)
	case strings.HasPrefix(cmd, "skill ") || strings.HasPrefix(cmd, "技能 "):
		handleSkillSubcommand(cmd, ag)
	default:
		errorColor.Printf("未知命令: /%s\n", cmd)
		printHelp()
	}
}

func printSkillList(ag *agent.Agent) {
	skills := ag.GetSkillManager().ListSkills()
	if len(skills) == 0 {
		infoColor.Println("暂无已加载的技能。请在 skills 目录中添加技能文件夹。")
		return
	}
	titleColor.Println("已加载的技能：")
	for _, s := range skills {
		status := "  "
		if s.Active {
			status = "✓ "
		}
		fmt.Printf("  %s%-12s — %s\n", status, s.Name, s.Description)
	}
	fmt.Println()
	infoColor.Println("使用 /skill 激活 <name> 或 /skill 停用 <name> 管理技能")
}

func handleSkillSubcommand(cmd string, ag *agent.Agent) {
	// 去掉前缀 "skill " 或 "技能 "
	var sub string
	if strings.HasPrefix(cmd, "skill ") {
		sub = strings.TrimPrefix(cmd, "skill ")
	} else {
		sub = strings.TrimPrefix(cmd, "技能 ")
	}
	sub = strings.TrimSpace(sub)

	parts := strings.SplitN(sub, " ", 2)
	if len(parts) < 2 {
		errorColor.Println("用法: /skill 激活 <name> 或 /skill 停用 <name>")
		return
	}

	action := parts[0]
	name := strings.TrimSpace(parts[1])

	mgr := ag.GetSkillManager()

	switch action {
	case "激活", "activate":
		if err := mgr.ActivateSkill(name); err != nil {
			errorColor.Printf("激活失败: %v\n", err)
		} else {
			stepColor.Printf("✓ 已激活技能: %s\n", name)
		}
	case "停用", "deactivate":
		if err := mgr.DeactivateSkill(name); err != nil {
			errorColor.Printf("停用失败: %v\n", err)
		} else {
			stepColor.Printf("✓ 已停用技能: %s\n", name)
		}
	default:
		errorColor.Printf("未知操作: %s（支持：激活/activate, 停用/deactivate）\n", action)
	}
}
```

- [ ] **Step 3: 更新 printHelp()**

```go
func printHelp() {
	titleColor.Println("可用命令：")
	fmt.Println("  /记忆 或 /memory            — 查看当前记忆状态")
	fmt.Println("  /skill 或 /技能             — 列出所有技能及激活状态")
	fmt.Println("  /skill 激活 <name>          — 手动激活指定技能")
	fmt.Println("  /skill 停用 <name>          — 手动停用指定技能")
	fmt.Println("  /帮助 或 /help              — 显示此帮助信息")
	fmt.Println("  /退出 或 /quit              — 退出程序")
	fmt.Println()
}
```

- [ ] **Step 4: 验证整体编译**

```bash
go build -o ai-agent ./cmd/agent/
```

- [ ] **Step 5: 提交**

```bash
git add cmd/agent/main.go
git commit -m "feat(skill): CLI 集成 SkillManager 与 /skill 斜杠命令"
```

---

## Task 8: 示例 Skill 与集成验证

**Files:**
- Create: `examples/skills/linux-admin/SKILL.md`

- [ ] **Step 1: 创建示例 skill**

```bash
mkdir -p examples/skills/linux-admin
```

创建 `examples/skills/linux-admin/SKILL.md`：

```markdown
---
name: linux-admin
description: Linux 系统管理与运维。当用户需要管理文件、进程、网络、系统配置时使用。
---

# Linux 系统管理

## 指令

你是一个经验丰富的 Linux 系统管理员。执行系统管理任务时：

1. 优先使用标准工具（ls, grep, find, awk, sed, systemctl 等）
2. 操作前先确认当前状态（如删除前先 ls 确认）
3. 对不可逆操作要格外谨慎

## 最佳实践

- 文件操作使用绝对路径
- 重要操作前做备份
- 输出结果使用格式化排版便于阅读
- 多条命令可以用 && 连接，减少步骤数
```

- [ ] **Step 2: 完整编译验证**

```bash
go build -o ai-agent ./cmd/agent/
go vet ./...
```

- [ ] **Step 3: 提交**

```bash
git add examples/skills/
git commit -m "feat(skill): 添加 linux-admin 示例 skill"
```
