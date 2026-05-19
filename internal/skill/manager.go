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
				continue
			}
			for _, gw := range goalWords {
				if strings.Contains(gw, dw) || strings.Contains(dw, gw) {
					hits++
					break
				}
			}
		}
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

// tokenize 对中文文本做简单分词（按标点、空格切分，过滤停用词）
func tokenize(text string) []string {
	replacer := strings.NewReplacer(
		"，", " ", "。", " ", "、", " ", "；", " ", "：", " ",
		"！", " ", "？", " ", "（", " ", "）", " ",
		",", " ", ".", " ", ";", " ", ":", " ",
		"!", " ", "?", " ", "(", " ", ")", " ",
		"\n", " ", "\t", " ",
	)
	text = replacer.Replace(text)
	words := strings.Fields(text)
	stopWords := map[string]bool{
		"的": true, "了": true, "在": true, "是": true, "和": true,
		"与": true, "或": true, "等": true, "用": true, "到": true,
		"对": true, "将": true, "从": true, "把": true, "被": true,
		"给": true, "让": true, "向": true, "当": true, "需要": true,
		"使用": true, "进行": true, "可以": true, "一个": true,
	}
	var result []string
	for _, w := range words {
		w = strings.TrimSpace(w)
		if w == "" || stopWords[w] {
			continue
		}
		result = append(result, w)
	}
	return result
}
