package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"
)

// ────────────────────────────────────────────────────────────────
// GORM-модели
// ────────────────────────────────────────────────────────────────

// Scenario — учебный инцидент.
type Scenario struct {
	ID               uint            `gorm:"primaryKey" json:"id"`
	Title            string          `gorm:"size:255;not null" json:"title"`
	Category         string          `gorm:"size:32;not null;index" json:"category"`   // Backend|SQL|Security
	Difficulty       string          `gorm:"size:16;not null;index" json:"difficulty"` // Junior|Middle|Senior
	Description      string          `gorm:"type:text;not null" json:"description"`
	BrokenCode       string          `gorm:"type:text;not null" json:"broken_code"`
	InitialLogs      LogLines        `gorm:"type:jsonb;not null" json:"initial_logs"`
	HiddenLogs       LogLines        `gorm:"type:jsonb;not null" json:"hidden_logs"`
	ReferenceFix     string          `gorm:"type:text;not null" json:"reference_fix"`
	Explanation      string          `gorm:"type:text;not null" json:"explanation"`
	InitialMetrics   ScenarioMetrics `gorm:"type:jsonb;serializer:json" json:"initial_metrics"`
	SolutionCriteria []string        `gorm:"type:jsonb;serializer:json" json:"solution_criteria"`
	InitialGreeting  string          `gorm:"type:text" json:"initial_greeting"`
	IsGenerated      bool            `gorm:"default:false" json:"is_generated"`
	CreatedAt        time.Time       `json:"created_at"`
}

// ScenarioMetrics — начальные значения метрик и их целевые значения после восстановления.
type ScenarioMetrics struct {
	CPU           float64 `json:"cpu"`
	Latency       float64 `json:"latency"`
	NormalCPU     float64 `json:"normal_cpu"`
	NormalLatency float64 `json:"normal_latency"`
}

// Attempt — одна попытка решения инцидента.
type Attempt struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	UserName     string    `gorm:"size:128;not null;index" json:"user_name"`
	ScenarioID   uint      `gorm:"not null;index" json:"scenario_id"`
	UserSolution string    `gorm:"type:text;not null" json:"user_solution"`
	IsSuccess    bool      `gorm:"not null" json:"is_success"`
	Score        int       `gorm:"not null" json:"score"` // 0..100
	Feedback     string    `gorm:"type:text" json:"feedback"`
	TimeSpentSec int       `gorm:"not null" json:"time_spent_sec"`
	CreatedAt    time.Time `gorm:"autoCreateTime" json:"created_at"`
}

// LogLines — обёртка над []string для хранения в PostgreSQL JSONB.
type LogLines []string

func (l LogLines) Value() (driver.Value, error) {
	if l == nil {
		return "[]", nil
	}
	b, err := json.Marshal(l)
	return string(b), err
}

func (l *LogLines) Scan(value any) error {
	if value == nil {
		*l = LogLines{}
		return nil
	}
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return errors.New("log_lines: unsupported scan type")
	}
	return json.Unmarshal(raw, l)
}

// ────────────────────────────────────────────────────────────────
// DTO для API
// ────────────────────────────────────────────────────────────────

// ScenarioListItem — облегчённый ответ GET /api/scenarios.
type ScenarioListItem struct {
	ID          uint   `json:"id"`
	Title       string `json:"title"`
	Category    string `json:"category"`
	Difficulty  string `json:"difficulty"`
	Description string `json:"description"`
	IsGenerated bool   `json:"is_generated"`
}

// GenerateScenarioRequest — тело POST /api/scenarios/generate.
type GenerateScenarioRequest struct {
	Topic      string `json:"topic" binding:"required"`
	Difficulty string `json:"difficulty" binding:"required,oneof=Junior Middle Senior"`
}

// StartSessionRequest — тело POST /api/sessions/start.
type StartSessionRequest struct {
	ScenarioID uint   `json:"scenario_id" binding:"required"`
	UserName   string `json:"user_name" binding:"required,min=1,max=128"`
}

// StartSessionResponse — ответ на старт сессии.
type StartSessionResponse struct {
	SessionID   string   `json:"session_id"`
	Scenario    Scenario `json:"scenario"`
	Health      int      `json:"health"`
	InitialLogs LogLines `json:"initial_logs"`
	SessionTTL  int      `json:"session_ttl_sec"`
	StartedAt   string   `json:"started_at"`
}

// RequestLogsResponse — ответ POST /api/sessions/:id/logs.
type RequestLogsResponse struct {
	HiddenLogs LogLines `json:"hidden_logs"`
	NewHealth  int      `json:"new_health"`
	Message    string   `json:"message"`
}

// HintRequest — тело POST /api/sessions/:id/hint.
type HintRequest struct {
	Message    string        `json:"message" binding:"required,min=1,max=2000"`
	Logs       LogLines      `json:"logs"`
	EditorCode string        `json:"editor_code"`
	Metrics    MentorMetrics `json:"metrics"`
}

// MentorMetrics — текущие показатели, отображаемые на пульте.
type MentorMetrics struct {
	Status  string  `json:"status"`
	CPU     float64 `json:"cpu"`
	Latency float64 `json:"latency"`
}

// HintResponse — ответ ментора.
type HintResponse struct {
	Reply     string `json:"reply"`
	HintsUsed int    `json:"hints_used"`
	NewHealth int    `json:"new_health"`
}

// SubmitRequest — тело POST /api/sessions/:id/submit.
type SubmitRequest struct {
	Solution string `json:"solution" binding:"required,min=1"`
}

// SubmitResponse — вердикт.
type SubmitResponse struct {
	IsSuccess      bool       `json:"is_success"`
	Score          int        `json:"score"`
	NewHealth      int        `json:"new_health"`
	DetailedReview string     `json:"detailed_review"`
	PostMortem     PostMortem `json:"post_mortem"`
	TimeSpentSec   int        `json:"time_spent_sec"`
}

// PostMortem — финальный разбор.
type PostMortem struct {
	RootCause      string   `json:"root_cause"`
	BrokenCode     string   `json:"broken_code"`
	ReferenceFix   string   `json:"reference_fix"`
	UserSolution   string   `json:"user_solution"`
	Explanation    string   `json:"explanation"`
	LessonsLearned []string `json:"lessons_learned"`
}

// StatsResponse — GET /api/stats?user=...
type StatsResponse struct {
	UserName       string         `json:"user_name"`
	TotalAttempts  int            `json:"total_attempts"`
	SolvedCount    int            `json:"solved_count"`
	AverageScore   float64        `json:"average_score"`
	ByCategory     []CategoryStat `json:"by_category"`
	WeakCategories []string       `json:"weak_categories"`
}

// CategoryStat — разбивка по темам.
type CategoryStat struct {
	Category string  `json:"category"`
	Attempts int     `json:"attempts"`
	Solved   int     `json:"solved"`
	AvgScore float64 `json:"avg_score"`
}

// ────────────────────────────────────────────────────────────────
// Session (Redis JSON)
// ────────────────────────────────────────────────────────────────

// ChatMessage — одна реплика в истории чата с ментором.
type ChatMessage struct {
	Role    string `json:"role"` // user | assistant
	Content string `json:"content"`
}

// Session — состояние активной сессии в Redis.
type Session struct {
	ScenarioID        uint          `json:"scenario_id"`
	UserName          string        `json:"user_name"`
	Health            int           `json:"health"`
	HintsUsed         int           `json:"hints_used"`
	ExtraLogsUnlocked bool          `json:"extra_logs_unlocked"`
	ChatHistory       []ChatMessage `json:"chat_history"`
	StartedAt         time.Time     `json:"started_at"`
	Solution          string        `json:"solution"`
}
