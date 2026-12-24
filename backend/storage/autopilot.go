package storage

import "time"

// OHLaoAutopilotPolicyRecord persists the singleton unmanned stop-loss & autopilot policy.
type OHLaoAutopilotPolicyRecord struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	PolicyJSON string    `gorm:"type:text;not null" json:"policy_json"`
	UpdatedAt  time.Time `gorm:"not null" json:"updated_at"`
}

func (OHLaoAutopilotPolicyRecord) TableName() string { return "ohlao_autopilot_policies" }

// OHLaoGroupSupplyContract captures stable capability, margin, and HA invariants
// per Sub2API group so dynamic upstream changes never break group positioning.
type OHLaoGroupSupplyContract struct {
	GroupID             int64      `gorm:"primaryKey" json:"group_id"`
	GroupName           string     `gorm:"size:191;not null;default:''" json:"group_name"`
	Platform            string     `gorm:"size:64;not null;default:''" json:"platform"`
	CapabilityTagsJSON  string     `gorm:"type:text;not null;default:'[]'" json:"capability_tags_json"`
	PriceMode           string     `gorm:"size:16;not null;default:minimum" json:"price_mode"`
	ManualSellRate      float64    `gorm:"not null;default:0" json:"manual_sell_rate"`
	RequiredModelsJSON  string     `gorm:"type:text;not null;default:'[]'" json:"required_models_json"`
	MinAvailable        int        `gorm:"not null;default:2" json:"min_available"`
	MinUniqueProviders  int        `gorm:"not null;default:2" json:"min_unique_providers"`
	MinNetMarginPct     *float64   `json:"min_net_margin_pct,omitempty"`
	HourlyLossCapUSD    *float64   `json:"hourly_loss_cap_usd,omitempty"`
	StandbyAutoPromote  bool       `gorm:"not null;default:false" json:"standby_auto_promote"`
	PriorityOrderLocked bool       `gorm:"not null;default:false" json:"priority_order_locked"`
	OperatorLockedUntil *time.Time `json:"operator_locked_until,omitempty"`
	UpdatedAt           time.Time  `gorm:"not null" json:"updated_at"`
}

func (OHLaoGroupSupplyContract) TableName() string { return "ohlao_group_supply_contracts" }

// OHLaoUpstreamKeySnapshot stores the cross-channel unified upstream key inventory
// used for instant all-channel views, diff detection (added/removed/rate changed),
// and pre-approved warm standby promotion.
type OHLaoUpstreamKeySnapshot struct {
	FallbackGroupIDsJSON  string    `gorm:"type:text;not null;default:'[]'" json:"-"`
	ID                    uint      `gorm:"primaryKey" json:"id"`
	ChannelID             uint      `gorm:"not null;uniqueIndex:idx_ohlao_upstream_key_snap_ch_key;index:idx_ohlao_key_snap_ch_grp;index:idx_ohlao_key_snap_ch_status" json:"channel_id"`
	UpstreamKeyID         int64     `gorm:"not null;uniqueIndex:idx_ohlao_upstream_key_snap_ch_key" json:"upstream_key_id"`
	ChannelName           string    `gorm:"size:191;not null;default:''" json:"channel_name"`
	ChannelType           string    `gorm:"size:32;not null;default:''" json:"channel_type"`
	ChannelBalance        *float64  `json:"channel_balance,omitempty"`
	KeyName               string    `gorm:"size:255;not null;default:''" json:"key_name"`
	KeyMasked             string    `gorm:"size:128;not null;default:''" json:"key_masked"`
	UpstreamGroup         string    `gorm:"size:191;not null;default:''" json:"upstream_group"`
	UpstreamGroupID       int64     `gorm:"not null;default:0;index:idx_ohlao_key_snap_ch_grp" json:"upstream_group_id,omitempty"`
	UpstreamDescription   string    `gorm:"type:text;not null;default:''" json:"upstream_description"`
	InferredPlatform      string    `gorm:"size:64;not null;default:''" json:"inferred_platform"`
	UpstreamRatio         float64   `gorm:"not null;default:0" json:"upstream_ratio"`
	EffectiveRatio        float64   `gorm:"not null;default:0" json:"effective_ratio"`
	UpstreamStatus        int       `gorm:"not null;default:1;index:idx_ohlao_key_snap_ch_status" json:"upstream_status"` // 1=enabled, 2=disabled, 3=expired/exhausted, -1=removed
	UnlimitedQuota        bool      `gorm:"not null;default:false" json:"unlimited_quota"`
	RemainQuota           int64     `gorm:"not null;default:0" json:"remain_quota"`
	UsedQuota             int64     `gorm:"not null;default:0" json:"used_quota"`
	CapabilityTagsJSON    string    `gorm:"type:text;not null;default:'[]'" json:"capability_tags_json"`
	StandbyApproved       bool      `gorm:"not null;default:false" json:"standby_approved"`
	StandbyGroupIDsJSON   string    `gorm:"type:text;not null;default:'[]'" json:"standby_group_ids_json"`
	LinkedCredentialsJSON string    `gorm:"type:text;not null;default:'{}'" json:"-"`
	LinkedAccountIDsJSON  string    `gorm:"type:text;not null;default:'[]'" json:"linked_account_ids_json"`
	LinkedGroupIDsJSON    string    `gorm:"type:text;not null;default:'[]'" json:"linked_group_ids_json"`
	HealthFlag            string    `gorm:"size:48;not null;default:'ok';index" json:"health_flag"` // ok / removed / disabled / inverted / thin_margin / arbitrage / drift
	MissingStreak         int       `gorm:"not null;default:0" json:"missing_streak"`
	LastSeenAt            time.Time `gorm:"not null;index" json:"last_seen_at"`
	FirstSeenAt           time.Time `gorm:"not null" json:"first_seen_at"`
	UpdatedAt             time.Time `gorm:"not null" json:"updated_at"`
}

func (OHLaoUpstreamKeySnapshot) TableName() string { return "ohlao_upstream_key_snapshots" }

// OHLaoAutopilotAction stores both pending optimization suggestions (Change Action Inbox)
// and executed automated stop-loss/rebalance actions with full rollback snapshots.
type OHLaoAutopilotAction struct {
	Automatic         bool       `gorm:"not null;default:false" json:"automatic"`
	ID                uint       `gorm:"primaryKey" json:"id"`
	DedupKey          string     `gorm:"size:255;not null;index;index:idx_autopilot_act_status_dedup" json:"dedup_key"`
	Kind              string     `gorm:"size:64;not null;index;index:idx_autopilot_act_status_kind_ch" json:"kind"`
	Severity          string     `gorm:"size:16;not null;default:'p1';index" json:"severity"`                                                                                                                                                              // p0 / p1 / p2
	Status            string     `gorm:"size:32;not null;default:'pending';index;index:idx_autopilot_act_status_dedup;index:idx_autopilot_act_status_kind_ch;index:idx_autopilot_act_status_applied;index:idx_autopilot_act_status_updated" json:"status"` // pending / resolved / auto_applied / applied / rolled_back / dismissed
	Title             string     `gorm:"size:255;not null" json:"title"`
	Summary           string     `gorm:"type:text;not null;default:''" json:"summary"`
	DeepLink          string     `gorm:"size:255;not null;default:''" json:"deep_link"`
	ChannelID         uint       `gorm:"not null;default:0;index;index:idx_autopilot_act_status_kind_ch" json:"channel_id"`
	ChannelName       string     `gorm:"size:191;not null;default:''" json:"channel_name"`
	AccountID         int64      `gorm:"not null;default:0;index" json:"account_id"`
	AccountName       string     `gorm:"size:191;not null;default:''" json:"account_name"`
	GroupID           int64      `gorm:"not null;default:0;index" json:"group_id"`
	GroupName         string     `gorm:"size:191;not null;default:''" json:"group_name"`
	UpstreamKeyID     int64      `gorm:"not null;default:0" json:"upstream_key_id"`
	UpstreamGroupID   int64      `gorm:"not null;default:0" json:"upstream_group_id,omitempty"`
	EstimatedImpact   float64    `gorm:"not null;default:0" json:"estimated_impact"`
	ActionPayloadJSON string     `gorm:"type:text;not null;default:'{}'" json:"action_payload_json"`
	BeforeJSON        string     `gorm:"type:text;not null;default:'{}'" json:"before_json"`
	AfterJSON         string     `gorm:"type:text;not null;default:'{}'" json:"after_json"`
	ErrorMessage      string     `gorm:"type:text;not null;default:''" json:"error_message"`
	CanRollback       bool       `gorm:"not null;default:false" json:"can_rollback"`
	AppliedAt         *time.Time `gorm:"index:idx_autopilot_act_status_applied" json:"applied_at,omitempty"`
	RolledBackAt      *time.Time `json:"rolled_back_at,omitempty"`
	// DismissedUntil 用于「一键清理 / 忽略」后的静默期，避免下一轮巡检立刻重建同一条建议。
	DismissedUntil *time.Time `json:"dismissed_until,omitempty"`
	CreatedAt      time.Time  `gorm:"not null;index" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"not null;index:idx_autopilot_act_status_updated" json:"updated_at"`
}

func (OHLaoAutopilotAction) TableName() string { return "ohlao_autopilot_actions" }

// OHLaoSupplyEntry records a single approved source in the cold standby pool.
// The unique source reservation survives timeouts. It never grants traffic.
type OHLaoSupplyEntry struct {
	SiteID        uint      `gorm:"not null;default:0;index" json:"site_id,omitempty"`
	SalesGroup    string    `json:"sales_group,omitempty"`
	TargetProof   string    `gorm:"size:64" json:"-"`
	Source        string    `gorm:"size:64;primaryKey" json:"source"`
	ChannelID     uint      `json:"channel_id"`
	GroupID       int64     `gorm:"index" json:"group_id"`
	UpstreamGroup string    `json:"upstream_group"`
	KeyID         int64     `json:"key_id"`
	AccountID     int64     `json:"account_id"`
	MaxCost       float64   `json:"max_cost"`
	State         string    `json:"state"`
	History       string    `gorm:"type:text" json:"history"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// NewAPI group names belong to one installation.
type NewAPISupplyContract struct {
	SiteID             uint   `gorm:"primaryKey;autoIncrement:false"`
	GroupName          string `gorm:"size:191;primaryKey"`
	Endpoint           string `gorm:"size:64"`
	RequiredModelsJSON string `gorm:"type:text"`
	NetFloor           float64
	UpdatedAt          time.Time
}

// NewAPIAutopilotAction stores per-site pending stop-loss/health suggestions
// and executed audit records with full rollback snapshots for NewAPI instances.
type NewAPIAutopilotAction struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	SiteID       uint       `gorm:"not null;index;index:idx_newapi_ap_site_status" json:"site_id"`
	DedupKey     string     `gorm:"size:255;not null;index" json:"dedup_key"`
	Kind         string     `gorm:"size:64;not null;index" json:"kind"`                       // cost_inversion | high_error_rate | disabled_recovery
	Severity     string     `gorm:"size:16;not null;default:'p1'" json:"severity"`            // p0 | p1 | p2
	Status       string     `gorm:"size:32;not null;default:'pending';index:idx_newapi_ap_site_status" json:"status"` // pending | applied | rolled_back | dismissed
	ActionType   string     `gorm:"size:48;not null" json:"action_type"`                      // disable_channel | enable_channel | remove_from_group | lower_priority
	Title        string     `gorm:"size:255;not null" json:"title"`
	Summary      string     `gorm:"type:text;not null;default:''" json:"summary"`
	ChannelID    int64      `gorm:"not null;default:0;index" json:"channel_id"`
	ChannelName  string     `gorm:"size:191;not null;default:''" json:"channel_name"`
	GroupName    string     `gorm:"size:191;not null;default:''" json:"group_name"`
	PayloadJSON  string     `gorm:"type:text;not null;default:'{}'" json:"payload_json"`
	BeforeJSON   string     `gorm:"type:text;not null;default:'{}'" json:"before_json"`
	AfterJSON    string     `gorm:"type:text;not null;default:'{}'" json:"after_json"`
	CanRollback  bool       `gorm:"not null;default:false" json:"can_rollback"`
	ErrorMessage string     `gorm:"type:text;not null;default:''" json:"error_message"`
	AppliedAt    *time.Time `json:"applied_at,omitempty"`
	RolledBackAt *time.Time `json:"rolled_back_at,omitempty"`
	CreatedAt    time.Time  `gorm:"not null;index" json:"created_at"`
	UpdatedAt    time.Time  `gorm:"not null;index" json:"updated_at"`
}

func (NewAPIAutopilotAction) TableName() string { return "newapi_autopilot_actions" }
