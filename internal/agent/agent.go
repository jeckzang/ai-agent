package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/docker"
	"github.com/zhangzhen/ai-agent/internal/executor"
	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/planner"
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
	containerID string // 容器在 Start 时创建，整个会话复用
}

// New creates a new Agent instance with the given dependencies.
func New(cfg *config.Config, provider llm.Provider, runtime *docker.Runtime, store *memory.Store) *Agent {
	return &Agent{
		cfg:      cfg,
		provider: provider,
		runtime:  runtime,
		store:    store,
		planner:  planner.New(provider),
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

	// 5. Call planner to create plan
	plan, err := a.planner.CreatePlan(ctx, goal)
	if err != nil {
		a.failTask(task, fmt.Sprintf("创建计划失败: %v", err))
		return "", fmt.Errorf("creating plan: %w", err)
	}

	// 6. Set plan creation time and attach to state
	plan.Created = time.Now()
	state.SetPlan(plan)

	// 7. Emit EventPlanCreated
	a.emit(Event{
		Type:    EventPlanCreated,
		Message: "计划已创建",
		Data:    plan,
	})

	// 8. Save plan JSON to task record
	planJSON, _ := json.Marshal(plan)
	task.Plan = string(planJSON)
	_ = a.store.SaveTask(task)

	// 9. Execute plan
	result, err := a.executePlan(ctx, state, tools)
	if err != nil {
		a.failTask(task, fmt.Sprintf("执行计划失败: %v", err))
		return "", fmt.Errorf("executing plan: %w", err)
	}

	// 10. Mark task completed
	task.Status = "completed"
	task.Result = result
	task.FinishedAt = time.Now()
	_ = a.store.SaveTask(task)

	a.emit(Event{
		Type:    EventTaskDone,
		Message: "任务完成",
		Data:    result,
	})

	return result, nil
}

// executePlan loops through plan steps and handles execution, replanning on failure.
func (a *Agent) executePlan(ctx context.Context, state *memory.WorkingState, tools []tool.Tool) (string, error) {
	maxReplans := a.cfg.Agent.MaxReplans
	maxSteps := a.cfg.Agent.MaxSteps
	replanCount := 0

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
		exec := executor.New(a.provider, tools, a.cfg.Agent.MaxStepIters)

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

			newPlan, err := a.planner.Replan(ctx, state, result)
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
