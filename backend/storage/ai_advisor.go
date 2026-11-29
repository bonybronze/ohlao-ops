package storage

import (
	"time"

	"gorm.io/gorm"
)

// AIAdvisorConfig stores the OPS-owned OpenAI-compatible advisor settings.
// APIKeyCipher is encrypted with APP_SECRET and is never serialized.
type AIAdvisorConfig struct {
	ID                  uint    `gorm:"primaryKey" json:"id"`
	Enabled             bool    `gorm:"not null;default:false" json:"enabled"`
	AutoSchedule        bool    `gorm:"not null;default:false" json:"auto_schedule"`
	BaseURL             string  `gorm:"size:512;not null" json:"base_url"`
	Model               string  `gorm:"size:128;not null" json:"model"`
	APIKeyCipher        string  `gorm:"type:text" json:"-"`
	Authority           string  `gorm:"size:24;not null;default:'advisory'" json:"authority"`
	IntervalMinutes     int     `gorm:"not null;default:15" json:"interval_minutes"`
	TimeoutSeconds      int     `gorm:"not null;default:30" json:"timeout_seconds"`
	MaxOutputTokens     int     `gorm:"not null;default:800" json:"max_output_tokens"`
	DailyTokenBudget    int64   `gorm:"not null;default:500000" json:"daily_token_budget"`
	ConfidenceThreshold float64 `gorm:"not null;default:0.75" json:"confidence_threshold"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (AIAdvisorConfig) TableName() string { return "ai_advisor_configs" }

// AIAdvisorRun is an immutable audit entry for one evaluation attempt.
type AIAdvisorRun struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	Trigger          string     `gorm:"size:24;not null" json:"trigger"`
	Status           string     `gorm:"size:24;not null;index" json:"status"`
	Model            string     `gorm:"size:128" json:"model"`
	StartedAt        time.Time  `gorm:"not null;index" json:"started_at"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
	DurationMS       int64      `json:"duration_ms"`
	InputAccounts    int        `json:"input_accounts"`
	PromptTokens     int64      `json:"prompt_tokens"`
	CompletionTokens int64      `json:"completion_tokens"`
	TotalTokens      int64      `json:"total_tokens"`
	Summary          string     `gorm:"type:text" json:"summary,omitempty"`
	ResultJSON       string     `gorm:"type:text" json:"-"`
	ErrorMessage     string     `gorm:"type:text" json:"error_message,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

func (AIAdvisorRun) TableName() string { return "ai_advisor_runs" }

// DeleteAIAdvisorRunsBefore prunes expired AI advisor audit runs.
func DeleteAIAdvisorRunsBefore(db *gorm.DB, cutoff time.Time) (int64, error) {
	if db == nil {
		return 0, nil
	}
	res := db.Where("started_at < ?", cutoff).Delete(&AIAdvisorRun{})
	return res.RowsAffected, res.Error
}

// FailStaleAIAdvisorRuns marks zombie runs stuck in "running" state as failed.
func FailStaleAIAdvisorRuns(db *gorm.DB, olderThan time.Time) (int64, error) {
	if db == nil {
		return 0, nil
	}
	now := time.Now()
	res := db.Model(&AIAdvisorRun{}).
		Where("status = ? AND started_at < ?", "running", olderThan).
		Updates(map[string]any{
			"status":        "failed",
			"finished_at":   &now,
			"error_message": "marked failed after exceeding stale running window",
		})
	return res.RowsAffected, res.Error
}
