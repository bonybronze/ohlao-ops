package storage

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AdaptiveDispatchState stores the OPS-owned state for one Sub2API account.
// It deliberately lives in the OPS database so a restart does not lose the
// priority baseline or the fact that a temporary cooldown was ours.
type AdaptiveDispatchState struct {
	AccountID   int64  `gorm:"primaryKey" json:"account_id"`
	AccountName string `gorm:"size:255" json:"account_name"`
	Platform    string `gorm:"size:64" json:"platform"`
	State       string `gorm:"size:24;not null;index" json:"state"`

	RecommendedState string `gorm:"size:24;not null;index" json:"recommended_state"`
	LastAction       string `gorm:"size:32" json:"last_action,omitempty"`
	LastReason       string `gorm:"size:512" json:"last_reason,omitempty"`
	ActionApplied    bool   `json:"action_applied"`

	BaselinePriority    int64 `json:"baseline_priority"`
	AutoPriority        int64 `json:"auto_priority"`
	HasBaselinePriority bool  `json:"has_baseline_priority"`
	PriorityApplied     bool  `json:"priority_applied"`
	PauseApplied        bool  `json:"pause_applied"`

	LastTransitionAt *time.Time `json:"last_transition_at,omitempty"`
	LastActionAt     *time.Time `json:"last_action_at,omitempty"`

	// CandidateState holds a non-critical rule result until it has remained
	// stable for the configured confirmation window.
	CandidateState string     `gorm:"size:24" json:"candidate_state,omitempty"`
	CandidateSince *time.Time `json:"candidate_since,omitempty"`

	// Planned fields store the latest simulated/intended dispatch decision so
	// operators can preview changes in observe mode without mutating Sub2API.
	ActualPriority   int64  `json:"actual_priority"`
	ActualAvailable  bool   `json:"actual_available"`
	PlannedPriority  int64  `json:"planned_priority"`
	PlannedAvailable bool   `json:"planned_available"`
	PlannedAction    string `gorm:"size:32" json:"planned_action,omitempty"`
	PlannedReason    string `gorm:"size:512" json:"planned_reason,omitempty"`
	PlannedChanged   bool   `json:"planned_changed"`
	PlannedBlocked   bool   `json:"planned_blocked"`

	ConsecutiveFailures int `json:"consecutive_failures"`
	ProbeSuccesses      int `json:"probe_successes"`

	Attempts1m         int64   `json:"attempts_1m"`
	Successes1m        int64   `json:"successes_1m"`
	HardErrors1m       int64   `json:"hard_errors_1m"`
	SoftErrors1m       int64   `json:"soft_errors_1m"`
	RateLimitErrors1m  int64   `json:"rate_limit_errors_1m"`
	ModelErrors1m      int64   `json:"model_errors_1m"`
	SourceErrorRate1m  float64 `json:"source_error_rate_1m"`
	Attempts15m        int64   `json:"attempts_15m"`
	Successes15m       int64   `json:"successes_15m"`
	SourceErrors15m    int64   `json:"source_errors_15m"`
	SourceErrorRate15m float64 `json:"source_error_rate_15m"`
	ShortTTFTP90Ms     int64   `json:"short_ttft_p90_ms"`
	LongTTFTP90Ms      int64   `json:"long_ttft_p90_ms"`
	ShortSlow          bool    `json:"short_slow"`
	LongSlow           bool    `json:"long_slow"`
	ProfitKnown        bool    `json:"profit_known"`
	ProfitMargin1h     float64 `json:"profit_margin_1h"`
	ProfitPerRequest1h float64 `json:"profit_per_request_1h"`
	CostSource         string  `gorm:"size:32" json:"cost_source,omitempty"`
	DiscountRate       float64 `json:"discount_rate"`

	EWMAErrorRate        float64    `json:"ewma_error_rate"`
	EWMATTFTMs           float64    `json:"ewma_ttft_ms"`
	NativeCooldownUntil  *time.Time `json:"native_cooldown_until,omitempty"`
	NativeCooldownReason string     `gorm:"size:64" json:"native_cooldown_reason,omitempty"`
	GroupTTFTBaselineMs  int64      `json:"group_ttft_baseline_ms,omitempty"`
	QuotaRemainingPct    *float64   `json:"quota_remaining_pct,omitempty"`
	QuotaResetAt         *time.Time `json:"quota_reset_at,omitempty"`
	ChannelKey           string     `gorm:"size:128" json:"channel_key,omitempty"`
	ChannelDegraded      bool       `json:"channel_degraded,omitempty"`

	CreatedAt time.Time `gorm:"<-:create" json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (AdaptiveDispatchState) TableName() string { return "adaptive_dispatch_states" }

// AdaptiveDispatchRun is a singleton heartbeat for the policy loop.
type AdaptiveDispatchRun struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	LastRunAt      *time.Time `json:"last_run_at,omitempty"`
	LastSuccessAt  *time.Time `json:"last_success_at,omitempty"`
	LastErrorAt    *time.Time `json:"last_error_at,omitempty"`
	LastError      string     `gorm:"size:512" json:"last_error,omitempty"`
	LastResult     string     `gorm:"size:512" json:"last_result,omitempty"`
	Mode           string     `gorm:"size:24" json:"mode"`
	WriteEnabled   bool       `json:"write_enabled"`
	Accounts       int        `json:"accounts"`
	Decisions      int        `json:"decisions"`
	Applied        int        `json:"applied"`
	Blocked        int        `json:"blocked"`
	PlannedChanges int        `json:"planned_changes"`
	DurationMs     int64      `json:"duration_ms"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (AdaptiveDispatchRun) TableName() string { return "adaptive_dispatch_runs" }

// AdaptiveDispatchEvent records an actual Sub2API mutation performed by
// automated dispatch, AI recommendation application, or baseline rollback.
type AdaptiveDispatchEvent struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	AccountID        int64     `gorm:"not null;index" json:"account_id"`
	AccountName      string    `gorm:"size:255" json:"account_name"`
	GroupNames       string    `gorm:"size:512" json:"group_names,omitempty"`
	Action           string    `gorm:"size:32;not null;index" json:"action"`
	PreviousPriority int64     `json:"previous_priority"`
	TargetPriority   int64     `json:"target_priority"`
	Reason           string    `gorm:"size:512" json:"reason,omitempty"`
	Mode             string    `gorm:"size:24" json:"mode"`
	CreatedAt        time.Time `gorm:"not null;index" json:"created_at"`
}

func (AdaptiveDispatchEvent) TableName() string { return "adaptive_dispatch_events" }

type AdaptiveDispatchStates struct {
	db *gorm.DB
}

func NewAdaptiveDispatchStates(db *gorm.DB) *AdaptiveDispatchStates {
	return &AdaptiveDispatchStates{db: db}
}

func (s *AdaptiveDispatchStates) List(ctx context.Context) ([]AdaptiveDispatchState, error) {
	if s == nil || s.db == nil {
		return []AdaptiveDispatchState{}, nil
	}
	var rows []AdaptiveDispatchState
	err := s.db.WithContext(ctx).Order("updated_at desc, account_id asc").Find(&rows).Error
	return rows, err
}

func (s *AdaptiveDispatchStates) Save(ctx context.Context, row *AdaptiveDispatchState) error {
	if s == nil || s.db == nil || row == nil {
		return nil
	}
	return s.db.WithContext(ctx).Save(row).Error
}

func (s *AdaptiveDispatchStates) SaveMany(ctx context.Context, rows []AdaptiveDispatchState) error {
	if s == nil || s.db == nil || len(rows) == 0 {
		return nil
	}
	now := time.Now()
	deduped := make([]AdaptiveDispatchState, 0, len(rows))
	indexByID := make(map[int64]int, len(rows))
	for i := range rows {
		row := rows[i]
		row.UpdatedAt = now
		if idx, exists := indexByID[row.AccountID]; exists {
			deduped[idx] = row
			continue
		}
		indexByID[row.AccountID] = len(deduped)
		deduped = append(deduped, row)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "account_id"}},
			UpdateAll: true,
		}).CreateInBatches(deduped, 100).Error
	})
}

func (s *AdaptiveDispatchStates) Run(ctx context.Context) (*AdaptiveDispatchRun, error) {
	if s == nil || s.db == nil {
		return &AdaptiveDispatchRun{ID: 1}, nil
	}
	var row AdaptiveDispatchRun
	err := s.db.WithContext(ctx).Where("id = ?", 1).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &AdaptiveDispatchRun{ID: 1}, nil
	}
	return &row, err
}

func (s *AdaptiveDispatchStates) SaveRun(ctx context.Context, row *AdaptiveDispatchRun) error {
	if s == nil || s.db == nil || row == nil {
		return nil
	}
	if row.ID == 0 {
		row.ID = 1
	}
	return s.db.WithContext(ctx).Save(row).Error
}

func (s *AdaptiveDispatchStates) RecordEvent(ctx context.Context, ev *AdaptiveDispatchEvent) error {
	if s == nil || s.db == nil || ev == nil {
		return nil
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now()
	}
	return s.db.WithContext(ctx).Create(ev).Error
}

func (s *AdaptiveDispatchStates) ListEvents(ctx context.Context, limit int) ([]AdaptiveDispatchEvent, error) {
	if s == nil || s.db == nil {
		return []AdaptiveDispatchEvent{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	var rows []AdaptiveDispatchEvent
	err := s.db.WithContext(ctx).Order("created_at desc, id desc").Limit(limit).Find(&rows).Error
	return rows, err
}

func (s *AdaptiveDispatchStates) DeleteEventsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	res := s.db.WithContext(ctx).Where("created_at < ?", cutoff).Delete(&AdaptiveDispatchEvent{})
	return res.RowsAffected, res.Error
}

// PruneInactiveStates removes stale account rows that no longer exist in
// Sub2API when pause_applied is false so ghost state entries do not accumulate.
func (s *AdaptiveDispatchStates) PruneInactiveStates(ctx context.Context, activeIDs []int64) (int64, error) {
	if s == nil || s.db == nil || len(activeIDs) == 0 {
		return 0, nil
	}
	res := s.db.WithContext(ctx).
		Where("account_id NOT IN ? AND pause_applied = ?", activeIDs, false).
		Delete(&AdaptiveDispatchState{})
	return res.RowsAffected, res.Error
}
