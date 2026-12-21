package storage

import "time"

// ChannelType 上游渠道类型。
type ChannelType string

const (
	ChannelTypeNewAPI  ChannelType = "newapi"
	ChannelTypeSub2API ChannelType = "sub2api"
	// ChannelTypeThirdPartyMedia 第三方媒体开放 API 渠道：只提供 Bearer 开放 API（型号单价 + 钱包余额）。
	ChannelTypeThirdPartyMedia ChannelType = "third_party_media"
	// ChannelTypeOllama Ollama Cloud 官方云余额监控（GET /api/balance + Bearer API Key）。
	ChannelTypeOllama ChannelType = "ollama"
	// ChannelTypeAPICompat 通用标准协议渠道（OpenAI / Anthropic / Gemini 模型目录 + 可选自定义 JSON 余额接口）。
	ChannelTypeAPICompat ChannelType = "api_compat"
	// ChannelTypeThirdPartyRelay 第三方中转开放 API 渠道：支持余额、今日消费、模型定价与管理密钥接口。
	ChannelTypeThirdPartyRelay ChannelType = "third_party_relay"
)

// CredentialMode 渠道凭据模式：
//   - password: 经典模式，存账号 + 密码，由 Connector 走完整登录流程
//   - token:    跳过登录，存用户已有的 cookie / access_token，直接构造 AuthSession
//
// token 模式不依赖打码 / 不会自动续期，token 失效时表现为 last_error 显示鉴权失败。
type CredentialMode string

const (
	CredentialModePassword CredentialMode = "password"
	CredentialModeToken    CredentialMode = "token"
)

// Channel 上游渠道账号。Password / Turnstile API key 等敏感字段都加密保存。
//
// 注意：会话凭据（access_token / refresh_token / cookie / csrf）单独存放在 AuthSession 表。
//
// CredentialMode + PasswordCipher 的语义重载：
//   - password 模式（默认）：Username + PasswordCipher 存账号密码，由 Connector.Login 用
//   - token    模式：PasswordCipher 存 JSON blob（NewAPI: {cookie,user_id} / Sub2API: {access_token,refresh_token}），
//     channel.Service 解析后直接构造 AuthSession，跳过 Login。Username 字段在 token 模式下保留
//     用户填写的备注（一般是邮箱），仅做展示。
//
// 复用 PasswordCipher 而不新增 TokenCipher 是为了让现有的 GORM 行 / 加密路径 / 迁移流程零变动。
type Channel struct {
	AssignedKeyIDs         []int64        `gorm:"type:text;serializer:json" json:"assigned_key_ids,omitempty"`
	InstanceID             string         `gorm:"size:64;not null;default:'';uniqueIndex:idx_channel_owner_name" json:"instance_id"`
	ID                     uint           `gorm:"primaryKey" json:"id"`
	Name                   string         `gorm:"size:128;not null;uniqueIndex:idx_channel_owner_name" json:"name"`
	Type                   ChannelType    `gorm:"size:32;not null;index" json:"type"`
	SiteURL                string         `gorm:"size:512;not null" json:"site_url"`
	ExternalRechargeURL    string         `gorm:"size:512" json:"external_recharge_url,omitempty"`
	UsageStatsPath         string         `gorm:"size:256" json:"usage_stats_path,omitempty"`
	URLAliasesJSON         string         `gorm:"column:url_aliases;type:text" json:"-"`
	Username               string         `gorm:"size:256;not null" json:"username"`
	SortOrder              int            `gorm:"not null;default:1" json:"sort_order"`
	PasswordCipher         string         `gorm:"size:4096;not null" json:"-"`
	CredentialMode         CredentialMode `gorm:"size:16;not null;default:'password'" json:"credential_mode"`
	LoginExtraParams       string         `gorm:"type:text" json:"login_extra_params"`
	TurnstileEnabled       bool           `gorm:"default:false" json:"turnstile_enabled"`
	IgnoreAnnouncements    bool           `gorm:"default:false" json:"ignore_announcements"`
	SubscriptionEnabled    bool           `gorm:"default:false" json:"subscription_enabled"`
	ProxyEnabled           bool           `gorm:"default:false" json:"proxy_enabled"`
	CaptchaConfigID        *uint          `json:"captcha_config_id,omitempty"`
	BalanceThreshold       float64        `gorm:"default:0" json:"balance_threshold"`
	RechargeMultiplier     *float64       `json:"recharge_multiplier,omitempty"`
	RechargeMultiplierMode string         `gorm:"size:16;not null;default:'divide'" json:"recharge_multiplier_mode"`
	DiscountRate           float64        `gorm:"not null;default:1" json:"discount_rate"`
	QuotaCNYRate           *float64       `gorm:"column:quota_cny_rate" json:"quota_cny_rate,omitempty"`
	// NonBeijingDayReset switches daily supplier-cost collection to the
	// Beijing-time balance ledger instead of the upstream "today" counter.
	NonBeijingDayReset bool `gorm:"default:false" json:"non_beijing_day_reset"`
	MonitorEnabled     bool `gorm:"default:true" json:"monitor_enabled"`

	// 最近一次采集结果（聚合视图，便于列表页直接展示）
	LastBalance       *float64   `json:"last_balance,omitempty"`
	LastBalanceAt     *time.Time `json:"last_balance_at,omitempty"`
	LastBalanceDetail string     `gorm:"type:text" json:"-"`
	// BalanceAlertState 记录余额提醒状态（空/ok/low/exhausted），用于只在状态迁移时通知。
	BalanceAlertState string     `gorm:"size:16;not null;default:''" json:"-"`
	TodayCost         *float64   `json:"today_cost,omitempty"`
	TotalCost         *float64   `json:"total_cost,omitempty"`
	LastError         string     `gorm:"type:text" json:"last_error,omitempty"`
	LoginFailCount    int        `gorm:"not null;default:0" json:"login_fail_count,omitempty"`
	LoginFailureKind  string     `gorm:"size:32;not null;default:''" json:"login_failure_kind,omitempty"`
	LoginRetryAt      *time.Time `json:"login_retry_at,omitempty"`
	LoginBackoffFp    string     `gorm:"size:64;not null;default:''" json:"-"`
	ArchivedAt        *time.Time `gorm:"index" json:"archived_at,omitempty"`
	ArchiveReason     string     `gorm:"type:text" json:"archive_reason,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Channel) TableName() string { return "channels" }

// OwnedSite 是我们自己的入口 / 主站监控目标，和上游渠道分开。
type PoolGatewayBinding struct {
	InstanceID    string `json:"instance_id"`
	TargetID      int64  `json:"target_id"`            // Sub2API account or NewAPI channel, scoped to InstanceID.
	ChannelID     uint   `json:"channel_id,omitempty"` // Instance-owned OPS connector, when known.
	UpstreamKeyID int64  `json:"upstream_key_id,omitempty"`
}

type OwnedSite struct {
	GatewayBindings           []PoolGatewayBinding `gorm:"type:text;serializer:json" json:"gateway_bindings,omitempty"`
	ID                        uint                 `gorm:"primaryKey" json:"id"`
	Name                      string               `gorm:"size:128;not null;uniqueIndex" json:"name"`
	URL                       string               `gorm:"size:512;not null" json:"url"`
	SiteKind                  string               `gorm:"size:32;not null;default:'custom'" json:"site_kind"`
	SiteRole                  string               `gorm:"size:16;not null;default:''" json:"site_role,omitempty"`
	ExpectedStatus            int                  `gorm:"not null;default:200" json:"expected_status"`
	Enabled                   bool                 `gorm:"default:true" json:"enabled"`
	SortOrder                 int                  `gorm:"not null;default:1" json:"sort_order"`
	CollectorURL              string               `gorm:"size:512" json:"collector_url,omitempty"`
	BillingURLs               string               `gorm:"type:text" json:"billing_urls,omitempty"`
	CollectorSecretCipher     string               `gorm:"size:4096" json:"-"`
	CollectorEnabled          bool                 `gorm:"default:false" json:"collector_enabled"`
	CollectorSecretConfigured bool                 `gorm:"-" json:"collector_secret_configured"`
	CollectorAPIConfigured    bool                 `gorm:"-" json:"collector_api_configured"`
	CollectorDBConfigured     bool                 `gorm:"-" json:"collector_db_configured"`
	CollectorAuthKind         string               `gorm:"-" json:"collector_auth_kind,omitempty"`
	CollectorUserID           string               `gorm:"-" json:"collector_user_id,omitempty"`
	CollectorUsername         string               `gorm:"-" json:"collector_username,omitempty"`
	LastStatus                *int                 `json:"last_status,omitempty"`
	LastLatencyMS             *int64               `json:"last_latency_ms,omitempty"`
	LastCheckedAt             *time.Time           `json:"last_checked_at,omitempty"`
	LastError                 string               `gorm:"type:text" json:"last_error,omitempty"`
	LastPoolCheckedAt         *time.Time           `json:"last_pool_checked_at,omitempty"`
	LastPoolError             string               `gorm:"type:text" json:"last_pool_error,omitempty"`
	CreatedAt                 time.Time            `json:"created_at"`
	UpdatedAt                 time.Time            `json:"updated_at"`
}

func (OwnedSite) TableName() string { return "owned_sites" }

// OwnedPoolAccountCost 保存自有号池账号的手工成本口径。
// 用于 CPA / Codex2API 这类本地号池：用旁路聚合统计使用量，成本由运营手动录入。
type OwnedPoolAccountCost struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	SiteID      uint      `gorm:"not null;uniqueIndex:idx_owned_pool_account_cost" json:"site_id"`
	AccountID   string    `gorm:"size:256;not null;uniqueIndex:idx_owned_pool_account_cost" json:"account_id"`
	AccountName string    `gorm:"size:256" json:"account_name,omitempty"`
	AccountKind string    `gorm:"size:64" json:"account_kind,omitempty"`
	ManualCost  float64   `gorm:"not null;default:0" json:"manual_cost"`
	Currency    string    `gorm:"size:16;not null;default:'USD'" json:"currency"`
	Note        string    `gorm:"size:512" json:"note,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (OwnedPoolAccountCost) TableName() string { return "owned_pool_account_costs" }

// ProxyPool 是账户代理池配置，例如 Resin、JF 或自定义代理源。
type ProxyPool struct {
	ID          uint          `gorm:"primaryKey" json:"id"`
	Name        string        `gorm:"size:128;not null;uniqueIndex" json:"name"`
	Provider    string        `gorm:"size:64;not null;default:'custom'" json:"provider"`
	BaseURL     string        `gorm:"size:512" json:"base_url,omitempty"`
	Description string        `gorm:"size:512" json:"description,omitempty"`
	Enabled     bool          `gorm:"default:true" json:"enabled"`
	SortOrder   int           `gorm:"not null;default:1" json:"sort_order"`
	Outlets     []ProxyOutlet `gorm:"foreignKey:PoolID" json:"outlets,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

func (ProxyPool) TableName() string { return "proxy_pools" }

// ProxyOutlet 是代理池下面的具体出口。密码加密保存，前端只显示配置状态。
type ProxyOutlet struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	PoolID           uint       `gorm:"not null;index" json:"pool_id"`
	Name             string     `gorm:"size:128;not null" json:"name"`
	Protocol         string     `gorm:"size:16;not null;default:'socks5'" json:"protocol"`
	Host             string     `gorm:"size:256;not null" json:"host"`
	Port             int        `gorm:"not null" json:"port"`
	Username         string     `gorm:"size:256" json:"username,omitempty"`
	PasswordCipher   string     `gorm:"size:1024" json:"-"`
	Tags             string     `gorm:"size:512" json:"tags,omitempty"`
	QualityScore     int        `gorm:"default:0" json:"quality_score"`
	FraudScore       int        `gorm:"default:0" json:"fraud_score"`
	UsedAccountCount int        `gorm:"default:0" json:"used_account_count"`
	Enabled          bool       `gorm:"default:true" json:"enabled"`
	LastIP           string     `gorm:"size:128" json:"last_ip,omitempty"`
	LastLatencyMS    *int64     `json:"last_latency_ms,omitempty"`
	LastCheckedAt    *time.Time `json:"last_checked_at,omitempty"`
	LastError        string     `gorm:"type:text" json:"last_error,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (ProxyOutlet) TableName() string { return "proxy_outlets" }

// AuthSession 渠道登录后保存的凭据，按 ChannelID 一对一关联。
// *Cipher 字段都用 AES-GCM 加密；UserID 是上游账号 ID 字符串（非敏感），明文存放。
type AuthSession struct {
	ChannelID          uint       `gorm:"primaryKey" json:"channel_id"`
	UserID             string     `gorm:"size:64" json:"user_id,omitempty"`
	AccessTokenCipher  string     `gorm:"type:text" json:"-"`
	RefreshTokenCipher string     `gorm:"type:text" json:"-"`
	CookieCipher       string     `gorm:"type:text" json:"-"`
	CSRFTokenCipher    string     `gorm:"size:1024" json:"-"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func (AuthSession) TableName() string { return "auth_sessions" }

// OHLaoRateMonitorCache 保存 OHLao 经营分析的本地快照。
// 历史范围计算重，且结果通常稳定；缓存按范围、渠道集合和日期标签区分。
type OHLaoRateMonitorCache struct {
	CacheKey    string    `gorm:"primaryKey;size:255" json:"cache_key"`
	RangeKey    string    `gorm:"size:32;not null;index" json:"range_key"`
	RangeStart  string    `gorm:"size:16;not null;index" json:"range_start"`
	RangeEnd    string    `gorm:"size:16;not null;index" json:"range_end"`
	ChannelKey  string    `gorm:"size:512;not null" json:"channel_key"`
	PayloadJSON string    `gorm:"type:text;not null" json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (OHLaoRateMonitorCache) TableName() string { return "ohlao_rate_monitor_caches" }

// OHLaoRateGuardStatus stores one bounded, credential-free execution snapshot.
type OHLaoRateGuardStatus struct {
	ID          uint   `gorm:"primaryKey"`
	PayloadJSON string `gorm:"type:text;not null"`
}

// OHLaoRateGuardGroupPause records an account-group assignment temporarily paused by rate guard in OPS local DB.
type OHLaoRateGuardGroupPause struct {
	AccountID int64     `gorm:"primaryKey;autoIncrement:false;column:account_id"`
	GroupID   int64     `gorm:"primaryKey;autoIncrement:false;column:group_id"`
	Priority  int       `gorm:"not null;default:0;column:priority"`
	PausedAt  time.Time `gorm:"not null;column:paused_at"`
	UpdatedAt time.Time `gorm:"not null;column:updated_at"`
}

func (OHLaoRateGuardGroupPause) TableName() string { return "ohlao_rate_guard_group_pauses" }

// OHLaoRateGuardEmergencyGroup records groups in automatic rate-guard emergency release state in OPS local DB.
type OHLaoRateGuardEmergencyGroup struct {
	GroupID     int64     `gorm:"primaryKey;autoIncrement:false;column:group_id"`
	ActivatedAt time.Time `gorm:"not null;column:activated_at"`
	UpdatedAt   time.Time `gorm:"not null;column:updated_at"`
}

func (OHLaoRateGuardEmergencyGroup) TableName() string {
	return "ohlao_rate_guard_emergency_groups"
}

// OHLaoRateGuardAccountExemption records operator-exempted accounts for rate guard in OPS local DB.
type OHLaoRateGuardAccountExemption struct {
	AccountID int64     `gorm:"primaryKey;autoIncrement:false;column:account_id"`
	Reason    string    `gorm:"type:text;not null;default:'';column:reason"`
	CreatedAt time.Time `gorm:"not null;column:created_at"`
	UpdatedAt time.Time `gorm:"not null;column:updated_at"`
}

func (OHLaoRateGuardAccountExemption) TableName() string {
	return "ohlao_rate_guard_account_exemptions"
}

// OHLaoAutoPricingPolicyRecord 保存全局与按分组自动调价保供策略。
type OHLaoAutoPricingPolicyRecord struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	Enabled              bool      `gorm:"not null;default:false" json:"enabled"`
	Mode                 string    `gorm:"size:24;not null;default:'observe'" json:"mode"`
	MinAvailableAccounts int       `gorm:"not null;default:2" json:"min_available_accounts"`
	MarkupPercent        float64   `gorm:"not null;default:10" json:"markup_percent"`
	MinMargin            float64   `gorm:"not null;default:0.05" json:"min_margin"`
	MaxRateMultiplier    float64   `gorm:"not null;default:5" json:"max_rate_multiplier"`
	RoundStep            float64   `gorm:"not null;default:0.01" json:"round_step"`
	CooldownSeconds      int       `gorm:"not null;default:300" json:"cooldown_seconds"`
	AutoRestoreBaseline  bool      `gorm:"not null;default:true" json:"auto_restore_baseline"`
	NotifyOnAdjust       bool      `gorm:"not null;default:true" json:"notify_on_adjust"`
	GroupRulesJSON       string    `gorm:"type:text" json:"-"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

func (OHLaoAutoPricingPolicyRecord) TableName() string { return "ohlao_auto_pricing_policies" }

// OHLaoAutoPricingGroupState 记录分组当前是否处于自动抬价保供状态及基准倍率。
type OHLaoAutoPricingGroupState struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	GroupID          int64      `gorm:"not null;uniqueIndex" json:"group_id"`
	GroupName        string     `gorm:"size:128;not null" json:"group_name"`
	BaselineRate     float64    `gorm:"not null" json:"baseline_rate"`
	LastAdjustedRate float64    `gorm:"not null" json:"last_adjusted_rate"`
	Elevated         bool       `gorm:"not null;default:false" json:"elevated"`
	LastAdjustedAt   *time.Time `json:"last_adjusted_at,omitempty"`
	LastAction       string     `gorm:"size:32" json:"last_action,omitempty"`
	LastReason       string     `gorm:"size:512" json:"last_reason,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (OHLaoAutoPricingGroupState) TableName() string { return "ohlao_auto_pricing_group_states" }

// OHLaoAutoPricingEvent 记录每次自动或手动保供调价审计日志。
type OHLaoAutoPricingEvent struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	GroupID             int64     `gorm:"not null;index" json:"group_id"`
	GroupName           string    `gorm:"size:128;not null" json:"group_name"`
	Action              string    `gorm:"size:32;not null" json:"action"`
	TriggerSource       string    `gorm:"size:32;not null" json:"trigger_source"`
	PreviousRate        float64   `gorm:"not null" json:"previous_rate"`
	NewRate             float64   `gorm:"not null" json:"new_rate"`
	BaselineRate        float64   `gorm:"not null" json:"baseline_rate"`
	AvailableBefore     int       `gorm:"not null" json:"available_before"`
	MinAvailableTarget  int       `gorm:"not null" json:"min_available_target"`
	RecoveredAccounts   int       `gorm:"not null" json:"recovered_accounts"`
	AnchorChannelName   string    `gorm:"size:128" json:"anchor_channel_name,omitempty"`
	AnchorAccountName   string    `gorm:"size:256" json:"anchor_account_name,omitempty"`
	AnchorUpstreamRatio float64   `json:"anchor_upstream_ratio,omitempty"`
	Reason              string    `gorm:"size:512" json:"reason"`
	CreatedAt           time.Time `gorm:"index" json:"created_at"`
}

func (OHLaoAutoPricingEvent) TableName() string { return "ohlao_auto_pricing_events" }

// OHLaoBusinessAttribution 保存经营分析里无法自动匹配渠道的账号归因。
// 它只属于 OPS 自己的经营口径，不写回 Sub2API，避免影响主业务调度。
type OHLaoBusinessAttribution struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	Signature       string    `gorm:"size:128;not null;uniqueIndex" json:"signature"`
	AccountID       int64     `gorm:"index" json:"account_id"`
	AccountName     string    `gorm:"size:256" json:"account_name,omitempty"`
	BaseURL         string    `gorm:"size:512" json:"base_url,omitempty"`
	AccountKind     string    `gorm:"size:32;not null;default:'oauth'" json:"account_kind"`
	AttributionKind string    `gorm:"size:32;not null;default:'oauth_pool'" json:"attribution_kind"`
	LedgerCategory  string    `gorm:"size:32;not null;default:'oauth_pool';index" json:"ledger_category"`
	CostCategory    string    `gorm:"size:32;not null;default:'external_purchase';index" json:"cost_category"`
	EntityKind      string    `gorm:"size:32;not null;default:'account';index" json:"entity_kind"`
	EntityKey       string    `gorm:"size:512;index" json:"entity_key,omitempty"`
	Label           string    `gorm:"size:256" json:"label,omitempty"`
	ChannelID       *uint     `json:"channel_id,omitempty"`
	Note            string    `gorm:"size:512" json:"note,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (OHLaoBusinessAttribution) TableName() string { return "ohlao_business_attributions" }

// OHLaoBusinessExternalCost 保存经营核算里的外购成本流水。
type OHLaoBusinessExternalCost struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	CostDate        string    `gorm:"size:16;not null;index" json:"cost_date"`
	Amount          float64   `gorm:"not null" json:"amount"`
	Currency        string    `gorm:"size:16;not null;default:'USD'" json:"currency"`
	CostCategory    string    `gorm:"size:32;not null;default:'external_purchase';index" json:"cost_category"`
	AttributionKind string    `gorm:"size:32;not null;default:'oauth_pool';index" json:"attribution_kind"`
	AccountKind     string    `gorm:"size:32;not null;default:'oauth';index" json:"account_kind"`
	ChannelID       *uint     `gorm:"index" json:"channel_id,omitempty"`
	SiteID          *uint     `gorm:"index" json:"site_id,omitempty"`
	AccountID       int64     `gorm:"index" json:"account_id,omitempty"`
	AccountName     string    `gorm:"size:256" json:"account_name,omitempty"`
	BaseURL         string    `gorm:"size:512" json:"base_url,omitempty"`
	EntityKind      string    `gorm:"size:32;not null;default:'manual_cost';index" json:"entity_kind"`
	EntityKey       string    `gorm:"size:512;index" json:"entity_key,omitempty"`
	Label           string    `gorm:"size:256" json:"label,omitempty"`
	Note            string    `gorm:"size:512" json:"note,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (OHLaoBusinessExternalCost) TableName() string { return "ohlao_business_external_costs" }

// OHLaoChannelProfitReconciliation stores an operator-confirmed operating cost
// for one channel and one billing range. It never changes upstream evidence.
type OHLaoChannelProfitReconciliation struct {
	ID                         uint      `gorm:"primaryKey" json:"id"`
	ChannelID                  uint      `gorm:"not null;uniqueIndex:idx_ohlao_channel_profit_reconciliation_range" json:"channel_id"`
	ChannelName                string    `gorm:"size:128;not null" json:"channel_name"`
	RangeKey                   string    `gorm:"size:32;not null;index" json:"range_key"`
	RangeStart                 string    `gorm:"size:16;not null;uniqueIndex:idx_ohlao_channel_profit_reconciliation_range" json:"range_start"`
	RangeEnd                   string    `gorm:"size:16;not null;uniqueIndex:idx_ohlao_channel_profit_reconciliation_range" json:"range_end"`
	ConfirmedCost              float64   `gorm:"not null" json:"confirmed_cost"`
	RecordedUpstreamCost       float64   `gorm:"not null" json:"recorded_upstream_cost"`
	RecordedExternalBilledCost float64   `gorm:"not null" json:"recorded_external_billed_cost"`
	RecordedInternalBilledCost float64   `gorm:"not null" json:"recorded_internal_billed_cost"`
	Currency                   string    `gorm:"size:16;not null;default:'USD'" json:"currency"`
	Note                       string    `gorm:"size:512" json:"note,omitempty"`
	CreatedAt                  time.Time `json:"created_at"`
	UpdatedAt                  time.Time `json:"updated_at"`
}

func (OHLaoChannelProfitReconciliation) TableName() string {
	return "ohlao_channel_profit_reconciliations"
}

// OHLaoDailyAccountingClosure is the immutable-by-default daily accounting
// snapshot confirmed by an operator. Historical views aggregate this OPS-owned
// table instead of rescanning Sub2API usage logs.
type OHLaoDailyAccountingClosure struct {
	ID                 uint       `gorm:"primaryKey" json:"id"`
	BusinessDate       string     `gorm:"size:16;not null;uniqueIndex" json:"business_date"`
	CustomerRevenue    float64    `gorm:"not null" json:"customer_revenue"`
	ChannelCost        float64    `gorm:"not null" json:"channel_cost"`
	ExternalCost       float64    `gorm:"not null" json:"external_cost"`
	AdministratorCost  float64    `gorm:"not null" json:"administrator_cost"`
	ChannelMargin      float64    `gorm:"not null" json:"channel_margin"`
	OperatingProfit    float64    `gorm:"not null" json:"operating_profit"`
	ChannelDetailsJSON string     `gorm:"type:text;not null" json:"-"`
	SourceGeneratedAt  *time.Time `json:"source_generated_at,omitempty"`
	Note               string     `gorm:"size:1024" json:"note,omitempty"`
	Version            uint       `gorm:"not null;default:1" json:"version"`
	ConfirmedAt        time.Time  `gorm:"not null" json:"confirmed_at"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

func (OHLaoDailyAccountingClosure) TableName() string {
	return "ohlao_daily_accounting_closures"
}

// The first capture is immutable. Later manual attempts only update Latest*.
type OHLaoDailyAccountingRawSnapshot struct {
	ID                  uint       `gorm:"primaryKey" json:"id"`
	BusinessDate        string     `gorm:"size:16;not null;uniqueIndex" json:"business_date"`
	CustomerRevenue     float64    `gorm:"not null" json:"customer_revenue"`
	ChannelCost         float64    `gorm:"not null" json:"channel_cost"`
	ExternalCost        float64    `gorm:"not null" json:"external_cost"`
	AdministratorCost   float64    `gorm:"not null" json:"administrator_cost"`
	ChannelMargin       float64    `gorm:"not null" json:"channel_margin"`
	OperatingProfit     float64    `gorm:"not null" json:"operating_profit"`
	ChannelDetailsJSON  string     `gorm:"type:text;not null" json:"-"`
	SourceGeneratedAt   *time.Time `json:"source_generated_at,omitempty"`
	VerifiedChannels    int        `gorm:"not null;default:0" json:"verified_channels"`
	WarningChannels     int        `gorm:"not null;default:0" json:"warning_channels"`
	CollectionStatus    string     `gorm:"size:24;not null;default:'success'" json:"collection_status"`
	CollectionError     string     `gorm:"type:text" json:"collection_error,omitempty"`
	CollectedAt         time.Time  `gorm:"not null" json:"collected_at"`
	LatestSnapshotJSON  string     `gorm:"type:text;not null;default:''" json:"-"`
	LatestStatus        string     `gorm:"size:24;not null;default:''" json:"latest_status,omitempty"`
	LatestError         string     `gorm:"type:text" json:"latest_error,omitempty"`
	LatestCollectedAt   *time.Time `json:"latest_collected_at,omitempty"`
	NextRetryAt         *time.Time `json:"next_retry_at,omitempty"`
	ConsecutiveFailures int        `gorm:"not null;default:0" json:"consecutive_failures"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func (OHLaoDailyAccountingRawSnapshot) TableName() string {
	return "ohlao_daily_accounting_raw_snapshots"
}

// CaptchaProviderType 打码平台类型。
type CaptchaProviderType string

const (
	CaptchaCapSolver   CaptchaProviderType = "capsolver"
	CaptchaTwoCaptcha  CaptchaProviderType = "2captcha"
	CaptchaAntiCaptcha CaptchaProviderType = "anticaptcha"
	CaptchaYesCaptcha  CaptchaProviderType = "yescaptcha"
)

// CaptchaConfig 打码平台配置。APIKeyCipher 加密保存，Extra 存放各平台差异化 JSON。
type CaptchaConfig struct {
	ID           uint                `gorm:"primaryKey" json:"id"`
	Name         string              `gorm:"size:128;not null;uniqueIndex" json:"name"`
	Type         CaptchaProviderType `gorm:"size:32;not null;index" json:"type"`
	APIKeyCipher string              `gorm:"size:1024" json:"-"`
	Endpoint     string              `gorm:"size:512" json:"endpoint,omitempty"`
	Extra        string              `gorm:"type:text" json:"extra,omitempty"`
	Enabled      bool                `gorm:"default:true" json:"enabled"`
	ProxyEnabled bool                `gorm:"default:false" json:"proxy_enabled"`
	Currency     string              `gorm:"size:16;not null;default:''" json:"currency,omitempty"`
	LastBalance  *float64            `json:"last_balance,omitempty"`
	BalanceUnit  string              `gorm:"size:32" json:"balance_unit,omitempty"`
	BalanceAt    *time.Time          `json:"balance_at,omitempty"`
	BalanceError string              `gorm:"type:text" json:"balance_error,omitempty"`
	CreatedAt    time.Time           `json:"created_at"`
	UpdatedAt    time.Time           `json:"updated_at"`
}

func (CaptchaConfig) TableName() string { return "captcha_configs" }

// CaptchaBalanceSnapshot 记录打码平台余额采样，用于估算跳码消耗。
type CaptchaBalanceSnapshot struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	CaptchaConfigID uint      `gorm:"not null;index" json:"captcha_config_id"`
	Balance         float64   `gorm:"not null" json:"balance"`
	Unit            string    `gorm:"size:32" json:"unit,omitempty"`
	SampledAt       time.Time `gorm:"not null;index" json:"sampled_at"`
}

func (CaptchaBalanceSnapshot) TableName() string { return "captcha_balance_snapshots" }

// RateSnapshot 渠道当前观察到的模型 / 分组倍率快照。upsert per (channel_id, model_name)。
// 实际的"变化历史"在 RateChangeLog；此表只保存当前状态。
type RateSnapshot struct {
	ID              uint    `gorm:"primaryKey" json:"id"`
	ChannelID       uint    `gorm:"not null;uniqueIndex:idx_rate_chan_model" json:"channel_id"`
	UpstreamGroupID int64   `gorm:"not null;default:0" json:"upstream_group_id,omitempty"`
	ModelName       string  `gorm:"size:256;not null;uniqueIndex:idx_rate_chan_model" json:"model_name"`
	Description     string  `gorm:"size:512" json:"description,omitempty"`
	Ratio           float64 `gorm:"not null" json:"ratio"`
	CompletionRatio float64 `json:"completion_ratio"`

	FirstSeenAt time.Time `json:"first_seen_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

func (RateSnapshot) TableName() string { return "rate_snapshots" }

// RateChangeLog 倍率变化历史。每次扫描发现差异时写入一行。
type RateChangeLog struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	ChannelID          uint      `gorm:"not null;index;index:idx_rate_change_logs_ch_changed" json:"channel_id"`
	ModelName          string    `gorm:"size:256;not null;index" json:"model_name"`
	OldRatio           *float64  `json:"old_ratio,omitempty"`
	NewRatio           float64   `gorm:"not null" json:"new_ratio"`
	OldCompletionRatio *float64  `json:"old_completion_ratio,omitempty"`
	NewCompletionRatio float64   `json:"new_completion_ratio"`
	ChangedAt          time.Time `gorm:"not null;index;index:idx_rate_change_logs_ch_changed" json:"changed_at"`
}

func (RateChangeLog) TableName() string { return "rate_change_logs" }

// UpstreamAnnouncement 保存从上游渠道同步到的公告。
type UpstreamAnnouncement struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	ChannelID       uint       `gorm:"not null;uniqueIndex:idx_announcement_chan_source;index" json:"channel_id"`
	SourceKey       string     `gorm:"size:512;not null;uniqueIndex:idx_announcement_chan_source" json:"source_key"`
	Title           string     `gorm:"size:512" json:"title,omitempty"`
	Content         string     `gorm:"type:text;not null" json:"content"`
	Type            string     `gorm:"size:64" json:"type,omitempty"`
	Link            string     `gorm:"size:512" json:"link,omitempty"`
	PublishedAt     *time.Time `json:"published_at,omitempty"`
	SourceUpdatedAt *time.Time `json:"source_updated_at,omitempty"`
	FirstSeenAt     time.Time  `gorm:"not null;index" json:"first_seen_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (UpstreamAnnouncement) TableName() string { return "upstream_announcements" }

// BalanceSnapshot 周期性余额采样，用于图表展示。
type BalanceSnapshot struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ChannelID uint      `gorm:"not null;index:idx_balance_snapshots_channel_sampled" json:"channel_id"`
	Balance   float64   `gorm:"not null" json:"balance"`
	SampledAt time.Time `gorm:"not null;index;index:idx_balance_snapshots_channel_sampled" json:"sampled_at"`
}

func (BalanceSnapshot) TableName() string { return "balance_snapshots" }

// ChannelReconciliationSnapshot records the balance and completed-recharge
// total at a business-day boundary. Adjacent snapshots can reconcile a day
// without consulting mutable upstream history.
type ChannelReconciliationSnapshot struct {
	ID                     uint      `gorm:"primaryKey" json:"id"`
	ChannelID              uint      `gorm:"not null;uniqueIndex:idx_channel_reconciliation_snapshot;index" json:"channel_id"`
	BoundaryDate           string    `gorm:"size:16;not null;uniqueIndex:idx_channel_reconciliation_snapshot;index" json:"boundary_date"`
	Balance                float64   `gorm:"not null" json:"balance"`
	TotalCompletedRecharge float64   `gorm:"not null" json:"total_completed_recharge"`
	SampledAt              time.Time `gorm:"not null;index" json:"sampled_at"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

func (ChannelReconciliationSnapshot) TableName() string { return "channel_reconciliation_snapshots" }

// CostSnapshot 周期性消费采样，用于图表展示。
type CostSnapshot struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ChannelID uint      `gorm:"not null;index:idx_cost_snapshots_channel_sampled" json:"channel_id"`
	TodayCost float64   `gorm:"not null" json:"today_cost"`
	TotalCost *float64  `json:"total_cost,omitempty"`
	SampledAt time.Time `gorm:"not null;index;index:idx_cost_snapshots_channel_sampled" json:"sampled_at"`
}

func (CostSnapshot) TableName() string { return "cost_snapshots" }

// ChannelCostDaily 是经营核算使用的本地渠道日成本账本。
// 上游只负责同步来源，经营分析只读这张表，避免页面实时拉上游造成口径漂移。
type ChannelCostDaily struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ChannelID uint      `gorm:"not null;uniqueIndex:idx_channel_cost_daily;index" json:"channel_id"`
	CostDate  string    `gorm:"size:16;not null;uniqueIndex:idx_channel_cost_daily;index" json:"cost_date"`
	Cost      float64   `gorm:"not null" json:"cost"`
	Source    string    `gorm:"size:64;not null" json:"source"`
	SyncedAt  time.Time `gorm:"not null;index" json:"synced_at"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const ChannelCostSourceUpstreamUsageStats = "upstream_usage_stats"

func (ChannelCostDaily) TableName() string { return "channel_cost_daily" }

// ChannelUsageCapture summarizes the records retained locally for a day. Late
// records may extend it; upstream deletion never removes local evidence.
type ChannelUsageCapture struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	ChannelID   uint      `gorm:"not null;uniqueIndex:idx_channel_usage_capture;index" json:"channel_id"`
	CostDate    string    `gorm:"size:16;not null;uniqueIndex:idx_channel_usage_capture;index" json:"cost_date"`
	RecordCount int64     `gorm:"not null" json:"record_count"`
	Cost        float64   `gorm:"not null" json:"cost"`
	CapturedAt  time.Time `gorm:"not null;index" json:"captured_at"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (ChannelUsageCapture) TableName() string { return "channel_usage_captures" }

// ChannelUsageRecord stores the immutable upstream usage-log fields needed for
// local historical accounting and a later read-only reconciliation.
type ChannelUsageRecord struct {
	RequestID       string    `json:"-"`
	Model           string    `json:"-"`
	ID              uint      `gorm:"primaryKey" json:"id"`
	ChannelID       uint      `gorm:"not null;uniqueIndex:idx_channel_upstream_usage;index;index:idx_usage_rec_ch_date;index:idx_usage_rec_ch_key_occ" json:"channel_id"`
	UpstreamUsageID int64     `gorm:"not null;uniqueIndex:idx_channel_upstream_usage" json:"upstream_usage_id"`
	APIKeyID        int64     `gorm:"not null;index;index:idx_usage_rec_ch_key_occ" json:"api_key_id"`
	CostDate        string    `gorm:"size:16;not null;index;index:idx_usage_rec_ch_date" json:"cost_date"`
	OccurredAt      time.Time `gorm:"not null;index;index:idx_usage_rec_ch_key_occ" json:"occurred_at"`
	ActualCost      float64   `gorm:"not null" json:"actual_cost"`
	Cost            float64   `gorm:"not null" json:"cost"`
	CapturedAt      time.Time `gorm:"not null;index" json:"captured_at"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (ChannelUsageRecord) TableName() string { return "channel_usage_records" }

// ChannelRechargeTotal is a separate, latest observed total of completed
// recharges. It is intentionally not used to derive any daily cost.
type ChannelRechargeTotal struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ChannelID       uint      `gorm:"not null;uniqueIndex" json:"channel_id"`
	CompletedOrders int       `gorm:"not null" json:"completed_orders"`
	TotalAmount     float64   `gorm:"not null" json:"total_amount"`
	SampledAt       time.Time `gorm:"not null;index" json:"sampled_at"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (ChannelRechargeTotal) TableName() string { return "channel_recharge_totals" }

// ChannelRechargeSnapshot stores the immutable evidence behind recharge
// accounting. The first observation is a cumulative baseline; later rows are
// only appended when the upstream cumulative recharge total changes.
type ChannelRechargeSnapshot struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ChannelID       uint      `gorm:"not null;index:idx_channel_recharge_snapshot" json:"channel_id"`
	ChannelName     string    `gorm:"size:128;not null" json:"channel_name"`
	Kind            string    `gorm:"size:24;not null" json:"kind"`
	DeltaAmount     float64   `gorm:"not null" json:"delta_amount"`
	TotalAmount     float64   `gorm:"not null" json:"total_amount"`
	Balance         *float64  `json:"balance,omitempty"`
	ConsumedTotal   *float64  `json:"consumed_total,omitempty"`
	CompletedOrders int       `gorm:"not null" json:"completed_orders"`
	ObservedItems   int       `gorm:"not null" json:"observed_items"`
	Source          string    `gorm:"size:64;not null" json:"source"`
	Complete        bool      `gorm:"not null;default:false" json:"complete"`
	SampledAt       time.Time `gorm:"not null;index:idx_channel_recharge_snapshot" json:"sampled_at"`
	CreatedAt       time.Time `json:"created_at"`
}

func (ChannelRechargeSnapshot) TableName() string { return "channel_recharge_snapshots" }

// OHLaoAdaptiveAccountCostDaily 保存当天真实渠道余额扣款按账号分摊后的调度账本。
// 它只服务 OPS 的影子回放和优先级计算，不会写回 Sub2API。
type OHLaoAdaptiveAccountCostDaily struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	CostDate           string    `gorm:"size:16;not null;uniqueIndex:idx_ohlao_adaptive_account_cost_daily;index" json:"cost_date"`
	AccountID          int64     `gorm:"not null;uniqueIndex:idx_ohlao_adaptive_account_cost_daily;index" json:"account_id"`
	ChannelID          uint      `gorm:"not null;index" json:"channel_id"`
	CustomerBilled     float64   `gorm:"not null" json:"customer_billed"`
	ChannelBalanceCost float64   `gorm:"not null" json:"channel_balance_cost"`
	RequestCount       int64     `gorm:"not null" json:"request_count"`
	CostSource         string    `gorm:"size:128;not null" json:"cost_source"`
	CoverageComplete   bool      `gorm:"not null;default:false" json:"coverage_complete"`
	SyncedAt           time.Time `gorm:"not null;index" json:"synced_at"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func (OHLaoAdaptiveAccountCostDaily) TableName() string {
	return "ohlao_adaptive_account_cost_daily"
}

// NotificationChannelType 通知渠道类型。第一版至少 telegram，其它预留。
type NotificationChannelType string

const (
	NotifyTelegram    NotificationChannelType = "telegram"
	NotifyWebhook     NotificationChannelType = "webhook"
	NotifyEmail       NotificationChannelType = "email"
	NotifyWecom       NotificationChannelType = "wecom"
	NotifyDingTalk    NotificationChannelType = "dingtalk"
	NotifyFeishu      NotificationChannelType = "feishu"
	NotifyPushPlus    NotificationChannelType = "pushplus"
	NotifyServerChan  NotificationChannelType = "serverchan"
	NotifyServerChan3 NotificationChannelType = "serverchan3"
)

// NotificationChannel 通知渠道配置。ConfigCipher 加密保存 JSON 配置（含 token / webhook url / 密码等）。
//
// Subscriptions 是 JSON 数组，记录该渠道关心的上游、事件和分组过滤；为空 / "[]" 表示订阅一切。
// 非敏感数据，明文保存，方便 Dispatcher 直接读取过滤而不解密。
type NotificationChannel struct {
	ID            uint                    `gorm:"primaryKey" json:"id"`
	Name          string                  `gorm:"size:128;not null;uniqueIndex" json:"name"`
	Type          NotificationChannelType `gorm:"size:32;not null;index" json:"type"`
	ConfigCipher  string                  `gorm:"type:text;not null" json:"-"`
	Subscriptions string                  `gorm:"size:4096;not null;default:'[]'" json:"subscriptions"`
	Enabled       bool                    `gorm:"default:true" json:"enabled"`
	ProxyEnabled  bool                    `gorm:"default:false" json:"proxy_enabled"`
	CreatedAt     time.Time               `json:"created_at"`
	UpdatedAt     time.Time               `json:"updated_at"`
}

func (NotificationChannel) TableName() string { return "notification_channels" }

// NotificationEvent 系统内部触发的通知事件类型。
type NotificationEvent string

const (
	EventBalanceLow                NotificationEvent = "balance_low"
	EventBalanceBurnRateHigh       NotificationEvent = "balance_burn_rate_high"
	EventActiveGroupBalanceRisk    NotificationEvent = "active_group_balance_risk"
	EventSchedulerKeyErrorRateHigh NotificationEvent = "scheduler_key_error_rate_high"
	EventRateChanged               NotificationEvent = "rate_changed"
	EventRateMarginInverted        NotificationEvent = "rate_margin_inverted"
	EventRateGuardPaused           NotificationEvent = "rate_guard_paused"
	EventRateGuardRecovered        NotificationEvent = "rate_guard_recovered"
	EventRateAutoAdjusted          NotificationEvent = "rate_auto_adjusted"
	EventRateStructureChanged      NotificationEvent = "rate_structure_changed"
	EventRateAdded                 NotificationEvent = "rate_added"
	EventRateRemoved               NotificationEvent = "rate_removed"
	EventAnnouncement              NotificationEvent = "announcement"
	EventLoginFailed               NotificationEvent = "login_failed"
	EventCaptchaFailed             NotificationEvent = "captcha_failed"
	EventMonitorFailed             NotificationEvent = "monitor_failed"
	EventSubscriptionDailyLow      NotificationEvent = "subscription_daily_remaining_low"
	EventSubscriptionWeeklyLow     NotificationEvent = "subscription_weekly_remaining_low"
	EventSubscriptionMonthlyLow    NotificationEvent = "subscription_monthly_remaining_low"
	EventSubscriptionExpiring      NotificationEvent = "subscription_expiring"
	EventSecurityAlert             NotificationEvent = "security_alert"
	EventSecurityFundAnomaly       NotificationEvent = "security_fund_anomaly"
	EventSecurityTrafficAttack     NotificationEvent = "security_traffic_attack"
	EventRealCostSurgePaused       NotificationEvent = "real_cost_surge_paused"
	EventUpstreamKeyInvalidated    NotificationEvent = "upstream_key_invalidated"
	EventGroupRedundancyDegraded   NotificationEvent = "group_redundancy_degraded"
	EventAutopilotStandbyPromoted  NotificationEvent = "autopilot_standby_promoted"
	EventModelCatalogDrift         NotificationEvent = "model_catalog_drift"
	EventArbitrageOpportunity      NotificationEvent = "arbitrage_opportunity"
	EventDailyAutopilotDigest      NotificationEvent = "daily_autopilot_digest"
	EventAutopilotBlastBreaker     NotificationEvent = "autopilot_blast_breaker"
)

// NotificationLog 通知发送记录。
type NotificationLog struct {
	ID                uint              `gorm:"primaryKey" json:"id"`
	ChannelID         uint              `gorm:"not null;index" json:"channel_id"`
	UpstreamChannelID uint              `gorm:"not null;default:0;index" json:"upstream_channel_id,omitempty"`
	Event             NotificationEvent `gorm:"size:64;not null;index:idx_notification_logs_event_sent" json:"event"`
	Subject           string            `gorm:"size:512;not null" json:"subject"`
	Body              string            `gorm:"type:text" json:"body"`
	Success           bool              `gorm:"not null" json:"success"`
	ErrorMessage      string            `gorm:"type:text" json:"error_message,omitempty"`
	SentAt            time.Time         `gorm:"not null;index;index:idx_notification_logs_event_sent" json:"sent_at"`
}

func (NotificationLog) TableName() string { return "notification_logs" }

// NotificationCooldown 跨重启持久化的通知冷却记录。
//
// 业务键 (ChannelID, Event)：标记某渠道某类事件最近一次发送时间。
// Dispatcher 在发送 cooldown-aware 事件（如 balance_low）前查这张表，
// 命中且未过 cooldown 就跳过。
//
// 不和 NotificationLog 合并是因为：
//   - NotificationLog 是审计/历史日志（用户可见、可清理）
//   - NotificationCooldown 是去抖控制平面（仅最新一条、原子 upsert）
//
// ChannelID 这里指的是**上游渠道**（storage.Channel），不是通知渠道。
type NotificationCooldown struct {
	ChannelID  uint              `gorm:"primaryKey" json:"channel_id"`
	Event      NotificationEvent `gorm:"primaryKey;size:64" json:"event"`
	LastSentAt time.Time         `gorm:"not null" json:"last_sent_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

func (NotificationCooldown) TableName() string { return "notification_cooldowns" }

// MonitorJob 监控任务类型。
type MonitorJob string

const (
	MonitorJobLogin   MonitorJob = "login"
	MonitorJobBalance MonitorJob = "balance"
	MonitorJobRates   MonitorJob = "rates"
)

// MonitorLog 每次扫描 / 登录尝试的结果，便于诊断失败。
type MonitorLog struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	ChannelID    uint       `gorm:"not null;index;index:idx_monitor_logs_ch_started" json:"channel_id"`
	Job          MonitorJob `gorm:"size:32;not null;index" json:"job"`
	Success      bool       `gorm:"not null" json:"success"`
	ErrorMessage string     `gorm:"type:text" json:"error_message,omitempty"`
	DurationMS   int64      `json:"duration_ms"`
	StartedAt    time.Time  `gorm:"not null;index;index:idx_monitor_logs_ch_started" json:"started_at"`
	FinishedAt   time.Time  `json:"finished_at"`
}

func (MonitorLog) TableName() string { return "monitor_logs" }
