package multi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// createTestAgent creates a subdirectory with a valid AGENT.md inside dir.
func createTestAgent(t *testing.T, dir, name, description string) {
	t.Helper()
	agentDir := filepath.Join(dir, name)
	if err := os.MkdirAll(agentDir, 0755); err != nil {
		t.Fatalf("create agent dir: %v", err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\nAgent prompt body.\n"
	if err := os.WriteFile(filepath.Join(agentDir, "AGENT.md"), []byte(content), 0644); err != nil {
		t.Fatalf("write AGENT.md: %v", err)
	}
}

func TestNewAgentManager_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	m, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(m.ListAgents()) != 0 {
		t.Errorf("expected 0 agents, got %d", len(m.ListAgents()))
	}
}

func TestNewAgentManager_NonExistentDir(t *testing.T) {
	m, err := NewAgentManager("/nonexistent/path/that/does/not/exist")
	if err != nil {
		t.Fatalf("unexpected error for non-existent dir: %v", err)
	}
	if len(m.ListAgents()) != 0 {
		t.Errorf("expected 0 agents, got %d", len(m.ListAgents()))
	}
}

func TestNewAgentManager_EmptyPath(t *testing.T) {
	m, err := NewAgentManager("")
	if err != nil {
		t.Fatalf("unexpected error for empty path: %v", err)
	}
	if len(m.ListAgents()) != 0 {
		t.Errorf("expected 0 agents, got %d", len(m.ListAgents()))
	}
}

func TestNewAgentManager_LoadsMultipleAgents(t *testing.T) {
	dir := t.TempDir()
	createTestAgent(t, dir, "coder", "Writes code")
	createTestAgent(t, dir, "reviewer", "Reviews code")

	m, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(m.ListAgents()) != 2 {
		t.Errorf("expected 2 agents, got %d", len(m.ListAgents()))
	}
}

func TestAgentManager_GetAgent(t *testing.T) {
	dir := t.TempDir()
	createTestAgent(t, dir, "coder", "Writes code")

	m, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Found case
	agent := m.GetAgent("coder")
	if agent == nil {
		t.Fatal("expected to find agent 'coder', got nil")
	}
	if agent.Name != "coder" {
		t.Errorf("expected name 'coder', got %q", agent.Name)
	}

	// Not found case
	missing := m.GetAgent("nonexistent")
	if missing != nil {
		t.Errorf("expected nil for missing agent, got %+v", missing)
	}
}

func TestAgentManager_GetCatalog(t *testing.T) {
	dir := t.TempDir()
	createTestAgent(t, dir, "coder", "Writes code")
	createTestAgent(t, dir, "reviewer", "Reviews code")

	m, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	catalog := m.GetCatalog()
	if catalog == "" {
		t.Fatal("expected non-empty catalog")
	}
	if !strings.Contains(catalog, "coder") {
		t.Errorf("catalog missing 'coder': %q", catalog)
	}
	if !strings.Contains(catalog, "reviewer") {
		t.Errorf("catalog missing 'reviewer': %q", catalog)
	}
}

func TestAgentManager_HasAgents(t *testing.T) {
	dir := t.TempDir()

	m, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.HasAgents() {
		t.Error("expected HasAgents() == false for empty dir")
	}

	createTestAgent(t, dir, "coder", "Writes code")
	m2, err := NewAgentManager(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !m2.HasAgents() {
		t.Error("expected HasAgents() == true after adding agent")
	}
}
