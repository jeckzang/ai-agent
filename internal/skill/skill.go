package skill

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Skill 表示一个已加载的技能
type Skill struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Keywords    []string `yaml:"keywords"` // 可选：用于匹配的触发关键词（支持中文）
	Body        string   // SKILL.md 正文（去掉 frontmatter）
	Path        string   // skill 目录路径
	Active      bool     // 当前是否激活
	AutoMatched bool     // 是否通过自动匹配激活（任务结束后自动停用）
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
