package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/skill"
)

func TestClear_ResetsLastState(t *testing.T) {
	mgr, err := skill.NewSkillManager("", false)
	if err != nil {
		t.Fatalf("failed to create SkillManager: %v", err)
	}
	ag := &Agent{
		lastState:   memory.NewWorkingState("some old task"),
		interrupted: true,
		skillMgr:    mgr,
	}

	ag.Clear()

	if ag.lastState != nil {
		t.Errorf("expected lastState to be nil, got %+v", ag.lastState)
	}
	if ag.interrupted {
		t.Errorf("expected interrupted to be false, got true")
	}
}

func TestClear_WhenAlreadyClean(t *testing.T) {
	mgr, err := skill.NewSkillManager("", false)
	if err != nil {
		t.Fatalf("failed to create SkillManager: %v", err)
	}
	ag := &Agent{
		lastState:   nil,
		interrupted: false,
		skillMgr:    mgr,
	}

	// Should not panic on nil state
	ag.Clear()

	if ag.lastState != nil {
		t.Errorf("expected lastState to remain nil")
	}
	if ag.interrupted {
		t.Errorf("expected interrupted to remain false")
	}
}

func TestClear_DeactivatesAutoMatchedSkills(t *testing.T) {
	// Create a temp dir with a minimal skill folder structure.
	// LoadSkills expects subdirectories each containing a SKILL.md file.
	tmpDir := t.TempDir()
	skillDir := filepath.Join(tmpDir, "test-skill")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatalf("failed to create skill dir: %v", err)
	}
	skillMd := "---\nname: test-skill\ndescription: A test skill\n---\nDo things.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillMd), 0644); err != nil {
		t.Fatalf("failed to write SKILL.md: %v", err)
	}

	mgr, err := skill.NewSkillManager(tmpDir, false)
	if err != nil {
		t.Fatalf("failed to create SkillManager: %v", err)
	}

	// Simulate what the planner does after generating a plan that uses the skill.
	mgr.ActivateByNames([]string{"test-skill"})

	skills := mgr.ListSkills()
	if len(skills) == 0 {
		t.Fatal("expected at least one skill to be loaded")
	}
	if !skills[0].Active {
		t.Fatal("expected skill to be active before Clear()")
	}

	ag := &Agent{skillMgr: mgr}
	ag.Clear()

	// Clear() must call DeactivateAutoMatched(), which resets Active and AutoMatched.
	if skills[0].Active {
		t.Errorf("expected skill to be deactivated after Clear(), but Active is still true")
	}
	if skills[0].AutoMatched {
		t.Errorf("expected AutoMatched to be false after Clear()")
	}
}
