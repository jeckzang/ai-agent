package multi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAgentFile_ValidFull(t *testing.T) {
	content := `---
name: code-reviewer
description: Reviews code for correctness, style, and security issues.
llm:
  provider: anthropic
  model: claude-opus-4-5
  temperature: 0.2
tools:
  - shell
  - search
---
You are an expert code reviewer. Analyze the provided code carefully and provide detailed feedback.
`
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENT.md")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	agent, err := ParseAgentFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if agent.Name != "code-reviewer" {
		t.Errorf("Name = %q, want %q", agent.Name, "code-reviewer")
	}
	if agent.Description != "Reviews code for correctness, style, and security issues." {
		t.Errorf("Description = %q", agent.Description)
	}
	if agent.LLM.Provider != "anthropic" {
		t.Errorf("LLM.Provider = %q, want %q", agent.LLM.Provider, "anthropic")
	}
	if agent.LLM.Model != "claude-opus-4-5" {
		t.Errorf("LLM.Model = %q, want %q", agent.LLM.Model, "claude-opus-4-5")
	}
	if agent.LLM.Temperature != 0.2 {
		t.Errorf("LLM.Temperature = %v, want 0.2", agent.LLM.Temperature)
	}
	if len(agent.Tools) != 2 || agent.Tools[0] != "shell" || agent.Tools[1] != "search" {
		t.Errorf("Tools = %v, want [shell search]", agent.Tools)
	}
	if agent.Prompt == "" {
		t.Error("Prompt should not be empty")
	}
	if !agent.LLM.HasCustomLLM() {
		t.Error("HasCustomLLM() should return true when provider and model are set")
	}
}

func TestParseAgentFile_MinimalFields(t *testing.T) {
	content := `---
name: minimal-agent
description: A minimal agent with no LLM overrides.
---
`
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENT.md")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	agent, err := ParseAgentFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if agent.Name != "minimal-agent" {
		t.Errorf("Name = %q, want %q", agent.Name, "minimal-agent")
	}
	if agent.LLM.Provider != "" {
		t.Errorf("LLM.Provider should be empty, got %q", agent.LLM.Provider)
	}
	if agent.LLM.Model != "" {
		t.Errorf("LLM.Model should be empty, got %q", agent.LLM.Model)
	}
	if agent.LLM.HasCustomLLM() {
		t.Error("HasCustomLLM() should return false when provider and model are empty")
	}
}

func TestParseAgentFile_MissingName(t *testing.T) {
	content := `---
description: An agent without a name field.
---
Some body text.
`
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENT.md")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	_, err := ParseAgentFile(path)
	if err == nil {
		t.Fatal("expected error for missing name, got nil")
	}
}

func TestParseAgentFile_MissingDescription(t *testing.T) {
	content := `---
name: no-description-agent
---
Some body text.
`
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENT.md")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	_, err := ParseAgentFile(path)
	if err == nil {
		t.Fatal("expected error for missing description, got nil")
	}
}

func TestParseAgentFile_NoFrontmatter(t *testing.T) {
	content := `This is just plain text with no frontmatter.
name: something
`
	dir := t.TempDir()
	path := filepath.Join(dir, "AGENT.md")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	_, err := ParseAgentFile(path)
	if err == nil {
		t.Fatal("expected error for missing frontmatter, got nil")
	}
}
