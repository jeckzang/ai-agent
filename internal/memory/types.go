package memory

import "time"

type TaskRecord struct {
	ID         string    `json:"id"`
	Goal       string    `json:"goal"`
	Status     string    `json:"status"` // running / completed / failed
	Plan       string    `json:"plan"`   // JSON
	Result     string    `json:"result"`
	CreatedAt  time.Time `json:"created_at"`
	FinishedAt time.Time `json:"finished_at"`
}

type StepRecord struct {
	ID          string    `json:"id"`
	TaskID      string    `json:"task_id"`
	StepIndex   int       `json:"step_index"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Result      string    `json:"result"`
	Commands    string    `json:"commands"` // JSON
	CreatedAt   time.Time `json:"created_at"`
	FinishedAt  time.Time `json:"finished_at"`
}
