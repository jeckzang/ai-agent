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
	if _, err := os.Stat(m.skillsDir); os.IsNotExist(err) {
		return nil
	}
	entries, err := os.ReadDir(m.skillsDir)
	if err != nil {
		return fmt.Errorf("read skills dir: %w", err)
	}
	for _, entry := range entries {
		// 使用 os.Stat 跟随符号链接判断是否为目录
		entryPath := filepath.Join(m.skillsDir, entry.Name())
		info, err := os.Stat(entryPath)
		if err != nil || !info.IsDir() {
			continue
		}
		skillFile := filepath.Join(entryPath, "SKILL.md")
		if _, err := os.Stat(skillFile); os.IsNotExist(err) {
			continue
		}
		skill, err := ParseSkillFile(skillFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: skip skill %s: %v\n", entry.Name(), err)
			continue
		}
		skill.Path = entryPath
		m.skills = append(m.skills, skill)
	}
	return nil
}

// GetSkillCatalog 返回所有 skill 的 name + description 列表（轻量，用于注入 system prompt）
// LLM 据此判断应该使用哪些 skill
func (m *SkillManager) GetSkillCatalog() string {
	if len(m.skills) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("## 可用技能\n\n")
	sb.WriteString("以下是可用的技能列表。如果当前任务适合使用某个技能，请在计划中的 \"skills\" 字段指明：\n\n")
	for _, s := range m.skills {
		sb.WriteString(fmt.Sprintf("- **%s**: %s\n", s.Name, s.Description))
	}
	return sb.String()
}

// ActivateByNames 根据 LLM 返回的 skill 名称列表激活对应 skill
func (m *SkillManager) ActivateByNames(names []string) {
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

// GetActivePrompt 返回所有激活 skill 的指令文本（body 内容）
// 注入时加框架说明，避免 LLM 将 skill 名误解为可调用的 tool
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

	header := `## 已激活的技能

重要说明：
1. 以下技能内容描述了可通过 shell 命令使用的工具和工作流。
2. 你只能通过 shell 工具执行命令。技能名称不是工具名，不要作为 tool 调用。
3. 如果技能中提到的命令不存在（command not found），请先安装它：
   - 优先尝试 npm/npx 安装（如 npx 命令 或 npm install -g 包名）
   - 或 pip install 包名
   - 或 apt-get install 包名
   安装后再执行技能中描述的操作流程。
4. 严格按照技能中描述的命令格式和工作流程执行，不要自己发明替代方案。
5. 每个技能的脚本和资源文件已挂载到容器的 /workspace/skills/<技能名>/ 目录下，可直接引用。

`
	return header + strings.Join(parts, "\n\n")
}

// HasSkills 返回是否有可用的 skill
func (m *SkillManager) HasSkills() bool {
	return len(m.skills) > 0
}

// ListSkills 返回所有已加载的 skill
func (m *SkillManager) ListSkills() []*Skill {
	return m.skills
}
