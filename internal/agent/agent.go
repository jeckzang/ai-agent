package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/docker"
	"github.com/zhangzhen/ai-agent/internal/executor"
	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/planner"
	"github.com/zhangzhen/ai-agent/internal/skill"
	"github.com/zhangzhen/ai-agent/internal/tool"
	"github.com/zhangzhen/ai-agent/internal/tool/shell"
)

// EventType represents the type of event emitted during agent execution.
type EventType int

const (
	EventPlanCreated EventType = iota
	EventStepStart
	EventStepToolCall
	EventStepToolResult
	EventStepDone
	EventStepFailed
	EventReplan
	EventTaskDone
	EventTaskFailed
)

// Event represents an event emitted during agent execution.
type Event struct {
	Type    EventType
	Message string
	Data    interface{}
}

// EventHandler is a callback function for handling agent events.
type EventHandler func(event Event)

// Agent is the core orchestration layer that ties together all components
// to execute a Plan-and-Execute loop.
type Agent struct {
	cfg         *config.Config
	provider    llm.Provider
	runtime     *docker.Runtime
	store       *memory.Store
	planner     *planner.Planner
	onEvent     EventHandler
	containerID string             // 容器在 Start 时创建，整个会话复用
	lastState   *memory.WorkingState // 最近一次任务的工作记忆
	skillMgr    *skill.SkillManager
}

// New creates a new Agent instance with the given dependencies.
func New(cfg *config.Config, provider llm.Provider, runtime *docker.Runtime, store *memory.Store, skillMgr *skill.SkillManager) *Agent {
	return &Agent{
		cfg:      cfg,
		provider: provider,
		runtime:  runtime,
		store:    store,
		planner:  planner.New(provider),
		skillMgr: skillMgr,
	}
}

// SetEventHandler sets the callback function for agent events.
func (a *Agent) SetEventHandler(handler EventHandler) {
	a.onEvent = handler
}

// Start creates the Docker container for the session. Must be called before Run.
func (a *Agent) Start(ctx context.Context) error {
	containerID, err := a.runtime.CreateContainer(ctx)
	if err != nil {
		return fmt.Errorf("creating container: %w", err)
	}
	a.containerID = containerID
	return nil
}

// Stop destroys the Docker container. Should be called when the session ends.
func (a *Agent) Stop() error {
	if a.containerID == "" {
		return nil
	}
	err := a.runtime.DestroyContainer(context.Background(), a.containerID)
	a.containerID = ""
	return err
}

// Run orchestrates the full task lifecycle for the given goal.
func (a *Agent) Run(ctx context.Context, goal string) (string, error) {
	if a.containerID == "" {
		return "", fmt.Errorf("agent not started, call Start() first")
	}

	// 1. Generate task ID
	taskID := uuid.New().String()

	// 2. Create TaskRecord
	task := &memory.TaskRecord{
		ID:        taskID,
		Goal:      goal,
		Status:    "running",
		CreatedAt: time.Now(),
	}
	if err := a.store.SaveTask(task); err != nil {
		return "", fmt.Errorf("saving task record: %w", err)
	}

	// 3. Create ShellTool (uses session-level container)
	shellTool := shell.New(a.runtime, a.containerID)
	tools := []tool.Tool{shellTool}

	// 4. Create WorkingState
	state := memory.NewWorkingState(goal)
	a.lastState = state

	// 5. Call planner with skill catalog (LLM decides which skills to use)
	skillCatalog := a.skillMgr.GetSkillCatalog()
	planResult, err := a.planner.CreatePlan(ctx, goal, skillCatalog)
	if err != nil {
		a.failTask(task, fmt.Sprintf("创建计划失败: %v", err))
		return "", fmt.Errorf("creating plan: %w", err)
	}

	// 6. Activate skills selected by LLM
	if len(planResult.Skills) > 0 {
		a.skillMgr.ActivateByNames(planResult.Skills)
	}

	// 7. Set plan creation time and attach to state
	plan := planResult.Plan
	plan.Created = time.Now()
	state.SetPlan(plan)

	// 8. Emit EventPlanCreated
	a.emit(Event{
		Type:    EventPlanCreated,
		Message: "计划已创建",
		Data:    plan,
	})

	// 9. Save plan JSON to task record
	planJSON, _ := json.Marshal(plan)
	task.Plan = string(planJSON)
	_ = a.store.SaveTask(task)

	// 10. Execute plan
	result, err := a.executePlan(ctx, state, tools)
	if err != nil {
		a.failTask(task, fmt.Sprintf("执行计划失败: %v", err))
		return "", fmt.Errorf("executing plan: %w", err)
	}

	// 11. Mark task completed
	task.Status = "completed"
	task.Result = result
	task.FinishedAt = time.Now()
	_ = a.store.SaveTask(task)

	a.emit(Event{
		Type:    EventTaskDone,
		Message: "任务完成",
		Data:    result,
	})

	a.skillMgr.DeactivateAutoMatched()

	return result, nil
}

// executePlan loops through plan steps and handles execution, replanning on failure.
func (a *Agent) executePlan(ctx context.Context, state *memory.WorkingState, tools []tool.Tool) (string, error) {
	maxReplans := a.cfg.Agent.MaxReplans
	maxSteps := a.cfg.Agent.MaxSteps
	replanCount := 0
	skillPrompt := a.skillMgr.GetActivePrompt()

	for {
		// Get current step
		step := state.GetCurrentStep()
		if step == nil {
			// All steps completed
			break
		}

		// Emit step start
		a.emit(Event{
			Type:    EventStepStart,
			Message: fmt.Sprintf("开始执行步骤 %d: %s", step.Index+1, step.Description),
			Data:    step,
		})

		// Create new executor per step
		exec := executor.New(a.provider, tools, a.cfg.Agent.MaxStepIters, a.cfg.Agent.MaxConsecutiveErrors, skillPrompt)

		// Execute step
		result, success, err := exec.ExecuteStep(ctx, state)
		if err != nil {
			return "", fmt.Errorf("step %d execution error: %w", step.Index+1, err)
		}

		if success {
			// Step succeeded
			state.CompleteStep(result, true)
			a.emit(Event{
				Type:    EventStepDone,
				Message: fmt.Sprintf("步骤 %d 完成", step.Index),
				Data:    result,
			})
		} else {
			// Step failed
			state.CompleteStep(result, false)
			a.emit(Event{
				Type:    EventStepFailed,
				Message: fmt.Sprintf("步骤 %d 失败: %s", step.Index, result),
				Data:    result,
			})

			// Check replan limit
			replanCount++
			if replanCount > maxReplans {
				return "", fmt.Errorf("超过最大重规划次数 (%d)", maxReplans)
			}

			// Replan
			a.emit(Event{
				Type:    EventReplan,
				Message: "正在重新规划...",
			})

			newPlan, err := a.planner.Replan(ctx, state, result, skillPrompt)
			if err != nil {
				return "", fmt.Errorf("replanning failed: %w", err)
			}

			newPlan.Created = time.Now()
			state.SetPlan(newPlan)

			a.emit(Event{
				Type:    EventPlanCreated,
				Message: "新计划已创建",
				Data:    newPlan,
			})
		}

		// Safety check: total step results
		if len(state.StepResults) >= maxSteps {
			return "", fmt.Errorf("超过最大步骤数 (%d)", maxSteps)
		}
	}

	// Generate summary
	return a.generateSummary(ctx, state)
}

// generateSummary sends the state summary to the LLM for a final task summary.
func (a *Agent) generateSummary(ctx context.Context, state *memory.WorkingState) (string, error) {
	messages := []llm.Message{
		{
			Role:    llm.RoleSystem,
			Content: "你是一个任务总结助手。请根据以下任务执行情况，生成一个简洁的任务完成总结。用中文回复。",
		},
		{
			Role:    llm.RoleUser,
			Content: state.Summary(),
		},
	}

	resp, err := a.provider.Chat(ctx, messages, nil)
	if err != nil {
		// Fallback summary
		return fmt.Sprintf("任务完成。共执行 %d 个步骤。", len(state.StepResults)), nil
	}

	return resp.Content, nil
}

// failTask marks the task as failed and emits an event.
func (a *Agent) failTask(task *memory.TaskRecord, reason string) {
	task.Status = "failed"
	task.Result = reason
	task.FinishedAt = time.Now()
	_ = a.store.SaveTask(task)

	a.emit(Event{
		Type:    EventTaskFailed,
		Message: reason,
	})
}

// emit sends an event to the registered handler, if any.
func (a *Agent) emit(event Event) {
	if a.onEvent != nil {
		a.onEvent(event)
	}
}

// GetMemoryInfo returns formatted memory information for the /记忆 command.
func (a *Agent) GetMemoryInfo() string {
	var sb strings.Builder

	sb.WriteString("═══ 记忆状态 ═══\n\n")

	// 工作记忆（最近任务）
	sb.WriteString("【工作记忆】\n")
	if a.lastState != nil {
		sb.WriteString(a.lastState.Summary())
		if len(a.lastState.Variables) > 0 {
			sb.WriteString("\n## 变量\n")
			for k, v := range a.lastState.Variables {
				sb.WriteString(fmt.Sprintf("  %s = %s\n", k, v))
			}
		}
	} else {
		sb.WriteString("  （暂无，尚未执行任务）\n")
	}

	// 持久化记忆（最近任务历史）
	sb.WriteString("\n【持久化记忆（最近任务）】\n")
	tasks, err := a.store.ListTasks(5)
	if err != nil || len(tasks) == 0 {
		sb.WriteString("  （暂无历史任务）\n")
	} else {
		for _, t := range tasks {
			status := t.Status
			switch status {
			case "completed":
				status = "✅ 完成"
			case "failed":
				status = "❌ 失败"
			case "running":
				status = "⏳ 执行中"
			}
			sb.WriteString(fmt.Sprintf("  [%s] %s (%s)\n", status, t.Goal, t.CreatedAt.Format("01-02 15:04")))
		}
	}

	return sb.String()
}

// GetStore returns the memory store (for slash commands).
func (a *Agent) GetStore() *memory.Store {
	return a.store
}

// GetSkillManager returns the skill manager (for slash commands).
func (a *Agent) GetSkillManager() *skill.SkillManager {
	return a.skillMgr
}
