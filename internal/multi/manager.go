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

func (m *AgentManager) ListAgents() []*AgentDef {
	return m.agents
}

func (m *AgentManager) GetAgent(name string) *AgentDef {
	for _, a := range m.agents {
		if a.Name == name {
			return a
		}
	}
	return nil
}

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

func (m *AgentManager) HasAgents() bool {
	return len(m.agents) > 0
}
