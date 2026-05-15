package memory

import (
	"database/sql"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	db *sql.DB
}

func NewStore(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, err
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}

	return s, nil
}

func (s *Store) migrate() error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS tasks (
			id TEXT PRIMARY KEY,
			goal TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'running',
			plan TEXT,
			result TEXT,
			created_at DATETIME NOT NULL,
			finished_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS task_steps (
			id TEXT PRIMARY KEY,
			task_id TEXT NOT NULL,
			step_index INTEGER NOT NULL,
			description TEXT,
			status TEXT NOT NULL DEFAULT 'pending',
			result TEXT,
			commands TEXT,
			created_at DATETIME NOT NULL,
			finished_at DATETIME
		)`,
		`CREATE TABLE IF NOT EXISTS conversations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL,
			step_index INTEGER NOT NULL,
			role TEXT NOT NULL,
			content TEXT NOT NULL,
			created_at DATETIME NOT NULL
		)`,
	}

	for _, q := range queries {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SaveTask(task *TaskRecord) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO tasks (id, goal, status, plan, result, created_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		task.ID, task.Goal, task.Status, task.Plan, task.Result, task.CreatedAt, task.FinishedAt,
	)
	return err
}

func (s *Store) SaveStep(step *StepRecord) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO task_steps (id, task_id, step_index, description, status, result, commands, created_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		step.ID, step.TaskID, step.StepIndex, step.Description, step.Status, step.Result, step.Commands, step.CreatedAt, step.FinishedAt,
	)
	return err
}

func (s *Store) SaveConversation(taskID string, stepIndex int, role string, content string) error {
	_, err := s.db.Exec(
		`INSERT INTO conversations (task_id, step_index, role, content, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		taskID, stepIndex, role, content, time.Now(),
	)
	return err
}

func (s *Store) GetTask(id string) (*TaskRecord, error) {
	row := s.db.QueryRow(`SELECT id, goal, status, plan, result, created_at, finished_at FROM tasks WHERE id = ?`, id)

	var task TaskRecord
	err := row.Scan(&task.ID, &task.Goal, &task.Status, &task.Plan, &task.Result, &task.CreatedAt, &task.FinishedAt)
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (s *Store) ListTasks(limit int) ([]TaskRecord, error) {
	rows, err := s.db.Query(`SELECT id, goal, status, plan, result, created_at, finished_at FROM tasks ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tasks []TaskRecord
	for rows.Next() {
		var task TaskRecord
		if err := rows.Scan(&task.ID, &task.Goal, &task.Status, &task.Plan, &task.Result, &task.CreatedAt, &task.FinishedAt); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (s *Store) Close() error {
	return s.db.Close()
}
