# Skill 系统设计规格

## 概述

为 ai-agent 增加 Skill 系统，实现领域知识 + 工作流指令的封装与复用。Skill 本质是一组结构化的 prompt 指令，加载后注入到 LLM 的 system prompt 中，使 Agent 具备特定领域的专业能力。

设计兼容 Anthropic 提出的 Skill 标准（文件夹 + SKILL.md + YAML frontmatter）。

## 需求

| 维度 | 决定 |
|------|------|
| Skill 本质 | 知识 + 指令封装（prompt 注入式） |
| 文件格式 | SKILL.md（YAML frontmatter + Markdown 正文） |
| 加载方式 | 自动匹配 + 手动激活/停用 |
| 匹配逻辑 | 关键词匹配（初版），可升级为 LLM 判断 |
| 注入位置 | system prompt 之后、用户消息之前 |
| 交互 | `/skill` 斜杠命令管理 |

## Skill 文件结构

兼容 Anthropic 标准格式：

```
~/.ai-agent/skills/           # 默认 skills 目录（可配置）
├── web-search/
│   └── SKILL.md
├── python-dev/
│   ├── SKILL.md
│   └── references/
│       └── best-practices.md
└── linux-admin/
    └── SKILL.md
```

### SKILL.md 格式

```markdown
---
name: skill-name
description: 技能描述。当用户需要 XXX 时使用。
---

# 技能标题

## 指令

具体的工作流指令和最佳实践...
```

- `name`（必填）：kebab-case，技能唯一标识
- `description`（必填）：描述技能用途和触发条件，用于自动匹配

## 数据结构

```go
type Skill struct {
    Name        string   // frontmatter: name
    Description string   // frontmatter: description
    Body        string   // SKILL.md 正文（去掉 frontmatter）
    Path        string   // skill 目录路径
    Active      bool     // 当前是否激活
}
```

## Skill Manager

### 职责

- 扫描 skills 目录，解析所有 SKILL.md
- 维护已加载 skill 列表和激活状态
- 根据任务描述进行关键词匹配，自动激活相关 skill
- 支持手动激活/停用
- 生成注入 prompt 的文本

### 接口

```go
type SkillManager struct {
    skills    []Skill
    active    map[string]bool   // 激活状态
    skillsDir string
}

func NewSkillManager(skillsDir string) (*SkillManager, error)
func (m *SkillManager) LoadSkills() error
func (m *SkillManager) MatchSkills(taskGoal string) []string
func (m *SkillManager) ActivateSkill(name string) error
func (m *SkillManager) DeactivateSkill(name string) error
func (m *SkillManager) GetActivePrompt() string
func (m *SkillManager) ListSkills() []Skill
```

### 匹配逻辑

初版使用关键词匹配：

1. 将任务描述按字符/标点切分为词
2. 遍历每个 skill 的 description，同样切分
3. 计算 description 关键词在任务描述中的出现次数
4. 超过阈值（2 个以上关键词命中）则视为匹配
5. 返回匹配的 skill name 列表

中文分词先用简单的按标点/空格切分 + 停用词过滤。

### Prompt 注入格式

```
## 已激活的技能

### [web-search]
你现在具备网络搜索能力。执行搜索任务时遵循以下步骤：
...

### [python-dev]
你是一个 Python 开发专家...
...
```

注入位置：在原有 system prompt 之后、用户消息之前。

## 与现有架构的集成

### 变更点

| 模块 | 变更 |
|------|------|
| `internal/config/` | 增加 `skills` 配置段（dir, auto_match） |
| `internal/skill/`（新建） | Skill 结构、Manager、SKILL.md 解析器 |
| `internal/agent/` | 持有 SkillManager，Run() 时自动匹配并注入 prompt |
| `internal/planner/` | CreatePlan 接受 skillPrompt 参数 |
| `internal/executor/` | stepSystemPrompt 追加 skill 指令 |
| `cmd/agent/main.go` | 初始化 SkillManager，增加 `/skill` 斜杠命令 |

### Agent 引擎集成

```go
// Agent struct 新增字段
type Agent struct {
    ...
    skillMgr *skill.SkillManager
}

// Run 中的 skill 处理流程
func (a *Agent) Run(ctx, goal) {
    // 1. 自动匹配 skill（如果启用 auto_match）
    matched := a.skillMgr.MatchSkills(goal)
    for _, name := range matched {
        a.skillMgr.ActivateSkill(name)
    }

    // 2. 获取激活 skill 的 prompt
    skillPrompt := a.skillMgr.GetActivePrompt()

    // 3. 传入 planner 和 executor
    plan := a.planner.CreatePlan(ctx, goal, skillPrompt)
    // executor 同样带上 skillPrompt
    ...

    // 4. 任务完成后，自动匹配激活的 skill 自动停用（手动激活的保留）
}
```

### Prompt 注入位置

```
[原有 system prompt（规划器/执行器各自的）]

[skill prompt（GetActivePrompt() 返回值）]

[用户任务 / 步骤指令]
```

### 斜杠命令

| 命令 | 用途 |
|------|------|
| `/skill` 或 `/技能` | 列出所有 skill 及激活状态 |
| `/skill 激活 <name>` 或 `/skill activate <name>` | 手动激活指定 skill |
| `/skill 停用 <name>` 或 `/skill deactivate <name>` | 手动停用指定 skill |

## 配置

```yaml
skills:
  dir: "~/.ai-agent/skills"    # skills 目录路径
  auto_match: true              # 是否自动匹配（false 则只支持手动激活）
```

## 新增文件结构

```
internal/skill/
├── skill.go          # Skill 结构体 + ParseSkillFile() 解析器
└── manager.go        # SkillManager：加载、匹配、激活、生成 prompt

examples/skills/
└── linux-admin/
    └── SKILL.md      # 内置示例 skill
```

### SKILL.md 解析器

1. 读取文件全部内容
2. 检测以 `---` 开头的 YAML frontmatter 区块（第一个 `---` 到第二个 `---` 之间）
3. 用 YAML 解析 frontmatter，提取 `name` 和 `description`
4. 剩余部分作为 `Body`
5. 校验 name 和 description 非空

### 示例 Skill

`examples/skills/linux-admin/SKILL.md`：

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
```

## 后续演进

当前设计为方案 A（prompt 注入式），后续可自然演进：

- **渐进式加载**：引入三级加载（frontmatter → body → references），节约 token
- **LLM 匹配**：用 LLM 判断 skill 是否适用，取代关键词匹配
- **Skill 市场**：支持从远程仓库下载安装 skill
- **Skill + MCP**：skill 可声明依赖的 MCP server，激活时自动连接
