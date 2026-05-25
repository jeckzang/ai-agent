# /clear Command Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `/clear` (alias `/清理`) slash command that resets in-memory task context so users can start fresh.

**Architecture:** Add a `Clear()` method to the `Agent` struct that nils out `lastState`, resets `interrupted`, and deactivates auto-matched skills. Wire it up via the existing slash command dispatch in `cmd/agent/main.go`.

**Tech Stack:** Go, existing internal packages (agent, skill)

---

### Task 1: Add `Clear()` method to Agent with test

**Files:**
- Create: `internal/agent/agent_test.go`
- Modify: `internal/agent/agent.go`

- [ ] **Step 1: Write the failing test**

Create `internal/agent/agent_test.go`:

```go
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/agent/ -run TestClear -v`

Expected: FAIL — `ag.Clear undefined (type *Agent has no field or method Clear)`

- [ ] **Step 3: Write minimal implementation**

Add to `internal/agent/agent.go` (after the existing `GetSkillManager()` method):

```go
// Clear resets in-memory working state for starting a fresh task.
func (a *Agent) Clear() {
	a.lastState = nil
	a.interrupted = false
	a.skillMgr.DeactivateAutoMatched()
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/agent/ -run TestClear -v`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/agent/agent.go internal/agent/agent_test.go
git commit -m "feat: add Agent.Clear() method to reset in-memory task context"
```

---

### Task 2: Wire `/clear` command in CLI

**Files:**
- Modify: `cmd/agent/main.go` (lines 228-245 in `handleSlashCommand`, lines 248-256 in `printHelp`)

- [ ] **Step 1: Add `/clear` case to `handleSlashCommand`**

In `cmd/agent/main.go`, modify the `handleSlashCommand` function's switch statement. Add the new case **before** the `default` case:

```go
case cmd == "清理" || cmd == "clear":
	ag.Clear()
	stepColor.Println("✓ 已清理任务上下文，可以开始新任务。")
```

The full switch block should look like:

```go
switch {
case cmd == "记忆" || cmd == "memory":
	fmt.Println(ag.GetMemoryInfo())
case cmd == "帮助" || cmd == "help":
	printHelp()
case cmd == "skill" || cmd == "技能":
	printSkillList(ag)
case strings.HasPrefix(cmd, "skill ") || strings.HasPrefix(cmd, "技能 "):
	handleSkillSubcommand(cmd, ag)
case cmd == "清理" || cmd == "clear":
	ag.Clear()
	stepColor.Println("✓ 已清理任务上下文，可以开始新任务。")
default:
	errorColor.Printf("未知命令: /%s\n", cmd)
	printHelp()
}
```

- [ ] **Step 2: Add help entry to `printHelp`**

In the `printHelp` function, add the following line after the skill help line and before the `/帮助` line:

```go
fmt.Println("  /清理 或 /clear              — 清理任务上下文，重新开始")
```

The full `printHelp` should look like:

```go
func printHelp() {
	titleColor.Println("可用命令：")
	fmt.Println("  /记忆 或 /memory            — 查看当前记忆状态")
	fmt.Println("  /skill 或 /技能             — 列出所有技能及激活状态")
	fmt.Println("  /skill 激活 <name>          — 手动激活指定技能")
	fmt.Println("  /skill 停用 <name>          — 手动停用指定技能")
	fmt.Println("  /清理 或 /clear              — 清理任务上下文，重新开始")
	fmt.Println("  /帮助 或 /help              — 显示此帮助信息")
	fmt.Println("  /退出 或 /quit              — 退出程序")
	fmt.Println()
}
```

- [ ] **Step 3: Verify compilation**

Run: `go build ./...`

Expected: SUCCESS with no errors

- [ ] **Step 4: Commit**

```bash
git add cmd/agent/main.go
git commit -m "feat: add /clear slash command to reset task context"
```

---

### Task 3: Verify full test suite passes

- [ ] **Step 1: Run all tests**

Run: `go test ./... -v`

Expected: All tests PASS

- [ ] **Step 2: Run vet**

Run: `go vet ./...`

Expected: No issues

- [ ] **Step 3: Build final binary**

Run: `go build -o ai-agent ./cmd/agent/`

Expected: Binary created successfully
