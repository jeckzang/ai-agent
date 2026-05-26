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

	if !strings.HasPrefix(content, "---") {
		return nil, fmt.Errorf("agent file must start with YAML frontmatter (---)")
	}

	rest := content[3:]
	endIdx := strings.Index(rest, "\n---")
	if endIdx == -1 {
		return nil, fmt.Errorf("agent file missing closing frontmatter (---)")
	}

	frontmatter := rest[:endIdx]
	body := strings.TrimSpace(rest[endIdx+4:])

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
