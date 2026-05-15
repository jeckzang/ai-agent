package memory

import (
	"fmt"
	"strings"
	"time"
)

type WorkingState struct {
	TaskGoal    string
	Plan        *Plan
	CurrentStep int
	StepResults []StepResult
	Variables   map[string]string
}

type Plan struct {
	Steps    []PlanStep
	Created  time.Time
	Revision int
}

type PlanStep struct {
	Index       int
	Description string
	Status      string // pending / running / done / failed
	Result      string
}

type StepResult struct {
	StepIndex   int
	Description string
	Result      string
	Success     bool
}

func NewWorkingState(goal string) *WorkingState {
	return &WorkingState{
		TaskGoal:    goal,
		CurrentStep: 0,
		StepResults: make([]StepResult, 0),
		Variables:   make(map[string]string),
	}
}

func (w *WorkingState) SetPlan(plan *Plan) {
	w.Plan = plan
	w.CurrentStep = 0
}

func (w *WorkingState) CompleteStep(result string, success bool) {
	if w.Plan == nil || w.CurrentStep >= len(w.Plan.Steps) {
		return
	}

	step := &w.Plan.Steps[w.CurrentStep]
	if success {
		step.Status = "done"
	} else {
		step.Status = "failed"
	}
	step.Result = result

	w.StepResults = append(w.StepResults, StepResult{
		StepIndex:   w.CurrentStep,
		Description: step.Description,
		Result:      result,
		Success:     success,
	})

	w.CurrentStep++
	if w.CurrentStep < len(w.Plan.Steps) {
		w.Plan.Steps[w.CurrentStep].Status = "running"
	}
}

func (w *WorkingState) GetCurrentStep() *PlanStep {
	if w.Plan == nil || w.CurrentStep >= len(w.Plan.Steps) {
		return nil
	}
	return &w.Plan.Steps[w.CurrentStep]
}

func (w *WorkingState) SetVariable(key, value string) {
	w.Variables[key] = value
}

func (w *WorkingState) GetVariable(key string) string {
	return w.Variables[key]
}

func (w *WorkingState) Summary() string {
	var sb strings.Builder

	sb.WriteString("## 任务目标\n")
	sb.WriteString(w.TaskGoal)
	sb.WriteString("\n\n")

	if w.Plan != nil && len(w.Plan.Steps) > 0 {
		sb.WriteString("## 当前计划\n")
		for _, step := range w.Plan.Steps {
			status := step.Status
			if status == "" {
				status = "pending"
			}
			sb.WriteString(fmt.Sprintf("  %d. [%s] %s\n", step.Index+1, status, step.Description))
		}
		sb.WriteString("\n")
	}

	if len(w.StepResults) > 0 {
		sb.WriteString("## 已完成步骤结果\n")
		for _, r := range w.StepResults {
			sb.WriteString(fmt.Sprintf("  Step %d: %s\n", r.StepIndex+1, r.Result))
		}
	}

	return sb.String()
}
