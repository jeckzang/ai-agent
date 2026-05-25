package agent

import (
	"testing"

	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/skill"
)

func TestClear_ResetsLastState(t *testing.T) {
	mgr, _ := skill.NewSkillManager("", false)
	ag := &Agent{
		lastState:   memory.NewWorkingState("some old task"),
		interrupted: true,
		skillMgr:    mgr,
	}

	ag.Clear()

	if ag.lastState != nil {
		t.Errorf("expected lastState to be nil, got %+v", ag.lastState)
	}
	if ag.interrupted != false {
		t.Errorf("expected interrupted to be false, got true")
	}
}

func TestClear_WhenAlreadyClean(t *testing.T) {
	mgr, _ := skill.NewSkillManager("", false)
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
	if ag.interrupted != false {
		t.Errorf("expected interrupted to remain false")
	}
}
