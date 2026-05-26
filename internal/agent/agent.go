package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/zhangzhen/ai-agent/internal/config"
	"github.com/zhangzhen/ai-agent/internal/docker"
	"github.com/zhangzhen/ai-agent/internal/executor"
	"github.com/zhangzhen/ai-agent/internal/llm"
	"github.com/zhangzhen/ai-agent/internal/memory"
	"github.com/zhangzhen/ai-agent/internal/multi"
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
	EventAgentSelected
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
	containerID string               // 容器在 Start 时创建，整个会话复用
	lastState   *memory.WorkingState // 最近一次任务的工作记忆
	skillMgr    *skill.SkillManager
	agentMgr    *multi.AgentManager
	router      *multi.Router
	interrupted bool                 // 上次任务是否被中断
}

// ErrTaskInterrupted 表示任务被用户中断（ESC）
var ErrTaskInterrupted = errors.New("task interrupted by user")

// New creates a new Agent instance with the given dependencies.
func New(cfg *config.Config, provider llm.Provider, runtime *docker.Runtime, store *memory.Store, skillMgr *skill.SkillManager, agentMgr *multi.AgentManager) *Agent {
	var router *multi.Router
	if agentMgr != nil && agentMgr.HasAgents() {
		router = multi.NewRouter(provider, agentMgr.ListAgents())
	}

	return &Agent{
		cfg:      cfg,
		provider: provider,
		runtime:  runtime,
		store:    store,
		planner:  planner.New(provider),
		skillMgr: skillMgr,
		agentMgr: agentMgr,
		router:   router,
	}
}

// SetEventHandler sets the callback function for agent events.
func (a *Agent) SetEventHandler(handler EventHandler) {
	a.onEvent = handler
}

// Start creates the Docker container for the session. Must be called before Run.
// Loads .env file and mounts skill directories into the container.
func (a *Agent) Start(ctx context.Context) error {
	// 加载 .env 环境变量（路径来自配置，默认 ~/.ai-agent/.env）
	envVars, err := config.LoadEnvFile(a.cfg.Docker.EnvFile)
	if err != nil {
		return fmt.Errorf("loading .env file: %w", err)
	}

	// 收集需要挂载的 skill 目录
	var extraBinds []string
	for _, s := range a.skillMgr.ListSkills() {
		if s.Path != "" {
			// 挂载 skill 目录到容器内 /workspace/skills/<name>/
			containerPath := fmt.Sprintf("/workspace/skills/%s", s.Name)
			extraBinds = append(extraBinds, fmt.Sprintf("%s:%s:ro", s.Path, containerPath))
		}
	}

	containerID, err := a.runtime.CreateContainer(ctx, envVars, extraBinds...)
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
		if errors.Is(err, ErrTaskInterrupted) {
			a.interrupted = true
			task.Status = "interrupted"
			task.FinishedAt = time.Now()
			_ = a.store.SaveTask(task)
			return "", ErrTaskInterrupted
		}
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
		// 检查是否被中断
		select {
		case <-ctx.Done():
			return "", ErrTaskInterrupted
		default:
		}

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

		// Route step to appropriate agent
		var agentDef *multi.AgentDef
		var err error
		if a.router != nil {
			agentDef, err = a.router.Route(ctx, step.Description)
			if err != nil {
				agentDef = nil
			}
			if agentDef != nil {
				a.emit(Event{
					Type:    EventAgentSelected,
					Message: fmt.Sprintf("已选择 Agent: %s", agentDef.Name),
					Data:    agentDef,
				})
			}
		}

		// Execute step
		var result string
		var success bool
		if agentDef != nil {
			var agentProvider llm.Provider
			if agentDef.LLM.HasCustomLLM() {
				providerName := agentDef.LLM.Provider
				if providerName == "" {
					providerName = a.cfg.LLM.DefaultProvider
				}
				providerCfg := a.cfg.LLM.Providers[providerName]
				if agentDef.LLM.Model != "" {
					providerCfg.Model = agentDef.LLM.Model
				}
				if agentDef.LLM.Temperature > 0 {
					providerCfg.Temperature = agentDef.LLM.Temperature
				}
				agentProvider, _ = llm.NewProvider(providerName, providerCfg)
			}
			result, success, err = exec.ExecuteStepWithAgent(ctx, state, agentDef.Prompt, agentProvider)
		} else {
			result, success, err = exec.ExecuteStep(ctx, state)
		}
		if err != nil {
			// 中断检测
			if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
				return "", ErrTaskInterrupted
			}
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

// GetAgentManager returns the agent manager (for slash commands).
func (a *Agent) GetAgentManager() *multi.AgentManager {
	return a.agentMgr
}

// IsInterrupted returns whether the last task was interrupted by user.
func (a *Agent) IsInterrupted() bool {
	return a.interrupted
}

// Clear resets in-memory working state for starting a fresh task.
func (a *Agent) Clear() {
	a.lastState = nil
	a.interrupted = false
	a.skillMgr.DeactivateAutoMatched()
}

// Continue takes user's follow-up instruction after an interruption,
// sends it along with the current task state to LLM for decision:
// either continue the previous task or replan.
func (a *Agent) Continue(ctx context.Context, userInstruction string) (string, error) {
	if !a.interrupted || a.lastState == nil {
		// 没有被中断的任务，当作新任务处理
		return a.Run(ctx, userInstruction)
	}

	a.interrupted = false

	// 构建决策 prompt：将之前的任务状态和用户新指令发给 LLM
	decisionPrompt := `你是一个任务决策助手。用户之前有一个正在执行的任务被中断了，现在用户给出了新的指令。

请根据之前的任务状态和用户新指令，决定下一步操作。

严格按以下 JSON 格式返回，不要包含其他内容：
{"action":"continue"} 表示继续执行之前的任务（从中断处继续）
{"action":"replan","goal":"新的任务目标"} 表示放弃之前的计划，用新目标重新规划
{"action":"new","goal":"新的任务目标"} 表示之前的任务无关，开始一个全新的任务`

	userMsg := fmt.Sprintf("## 之前的任务状态\n\n%s\n\n## 用户新指令\n\n%s", a.lastState.Summary(), userInstruction)

	messages := []llm.Message{
		{Role: llm.RoleSystem, Content: decisionPrompt},
		{Role: llm.RoleUser, Content: userMsg},
	}

	resp, err := a.provider.Chat(ctx, messages, nil)
	if err != nil {
		// LLM 调用失败，当作新任务
		return a.Run(ctx, userInstruction)
	}

	// 解析决策
	content := strings.TrimSpace(resp.Content)
	// 去掉可能的 markdown 包裹
	if strings.HasPrefix(content, "```") {
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(content, "```")
		content = strings.TrimSpace(content)
	}

	var decision struct {
		Action string `json:"action"`
		Goal   string `json:"goal"`
	}
	if err := json.Unmarshal([]byte(content), &decision); err != nil {
		// 解析失败，当作新任务
		return a.Run(ctx, userInstruction)
	}

	switch decision.Action {
	case "continue":
		// 从中断处继续执行
		a.emit(Event{Type: EventReplan, Message: "继续执行之前的任务..."})
		shellTool := shell.New(a.runtime, a.containerID)
		tools := []tool.Tool{shellTool}
		result, err := a.executePlan(ctx, a.lastState, tools)
		if err != nil {
			if errors.Is(err, ErrTaskInterrupted) {
				a.interrupted = true
				return "", ErrTaskInterrupted
			}
			return "", err
		}
		return result, nil

	case "replan":
		// 用新目标重新规划
		goal := decision.Goal
		if goal == "" {
			goal = userInstruction
		}
		a.emit(Event{Type: EventReplan, Message: "根据新指令重新规划..."})
		return a.Run(ctx, goal)

	case "new":
		// 全新任务
		goal := decision.Goal
		if goal == "" {
			goal = userInstruction
		}
		return a.Run(ctx, goal)

	default:
		// 未知决策，当作新任务
		return a.Run(ctx, userInstruction)
	}
}
