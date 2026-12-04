package api

import (
	"context"
	"database/sql"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/security"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

var sub2DBPool = sub2api.NewDBPool(func(oldDB *sql.DB) {
	security.ClearSub2TableCache(oldDB)
})

func openSub2DB(ctx context.Context) (*sql.DB, error) {
	return sub2DBPool.Open(ctx, effectiveSub2APIDSN())
}

// OpenSub2Database exposes the shared, health-checked connection opener to
// OPS background services without making those services depend on this API
// package's handlers.
func OpenSub2Database(ctx context.Context) (*sql.DB, error) {
	return openSub2DB(ctx)
}

// CloseExternalDatabases closes cached external PostgreSQL pools during shutdown.
func CloseExternalDatabases() {
	sub2DBPool.Close()
	security.ClearSub2TableCache(nil)

	newAPIDBCache.Lock()
	if newAPIDBCache.db != nil {
		_ = newAPIDBCache.db.Close()
		newAPIDBCache.db = nil
		newAPIDBCache.dsn = ""
	}
	newAPIDBCache.Unlock()
}

// NewSub2APIWriter constructs the Sub2API account/group writer respecting
// API vs DB mode configuration.
func NewSub2APIWriter() sub2api.Writer {
	return newSub2APIWriter()
}

func newSub2APIWriter() sub2api.Writer {
	cfg := sub2api.WriterConfigFromEnv(openSub2DB, func(ctx context.Context, tx *sql.Tx, accountID int64, payload any) error {
		return enqueueOHLaoSchedulerAccountChanged(ctx, tx, accountID, payload)
	})
	cfg.FullRebuildOutbox = func(ctx context.Context, tx *sql.Tx, payload any) error {
		return enqueueOHLaoSchedulerFullRebuild(ctx, tx, payload)
	}
	return sub2api.NewWriter(cfg)
}

const (
	ohlaoRateMonitorTodayCacheTTL      = 15 * time.Second
	ohlaoRateMonitorMonthCacheTTL      = 5 * time.Minute
	ohlaoRateMonitorHistoricalCacheTTL = 5 * time.Minute
)

type ohlaoSourceState struct {
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
}

type ohlaoBillingSummary struct {
	GeneratedAt          time.Time        `json:"generated_at"`
	Source               ohlaoSourceState `json:"source"`
	TodayCustomerRevenue float64          `json:"today_customer_revenue"`
	TodayInternalRevenue float64          `json:"today_internal_revenue"`
	TodayRequests        int64            `json:"today_requests"`
}

type ohlaoPlatformCount struct {
	Platform      string `json:"platform"`
	Total         int64  `json:"total"`
	Active        int64  `json:"active"`
	Schedulable   int64  `json:"schedulable"`
	Unschedulable int64  `json:"unschedulable"`
}

type ohlaoAccountPool struct {
	Total         int64                `json:"total"`
	Active        int64                `json:"active"`
	Schedulable   int64                `json:"schedulable"`
	Unschedulable int64                `json:"unschedulable"`
	Abnormal      int64                `json:"abnormal"`
	Cooling       int64                `json:"cooling"`
	ByPlatform    []ohlaoPlatformCount `json:"by_platform"`
}

type ohlaoTrafficStats struct {
	Requests            int64    `json:"requests"`
	Errors              int64    `json:"errors"`
	RawErrors           int64    `json:"raw_errors"`
	IgnoredErrors       int64    `json:"ignored_errors"`
	IgnoredClasses      []string `json:"ignored_classes,omitempty"`
	Stream              int64    `json:"stream"`
	NonStream           int64    `json:"non_stream"`
	ImageRequests       int64    `json:"image_requests"`
	CacheReadTokens     int64    `json:"cache_read_tokens"`
	CacheCreateTokens   int64    `json:"cache_create_tokens"`
	ErrorRate           float64  `json:"error_rate"`
	Requests5m          int64    `json:"requests_5m"`
	Requests1h          int64    `json:"requests_1h"`
	Errors5m            int64    `json:"errors_5m"`
	Errors1h            int64    `json:"errors_1h"`
	Stream1h            int64    `json:"stream_1h"`
	NonStream1h         int64    `json:"non_stream_1h"`
	ImageRequests1h     int64    `json:"image_requests_1h"`
	CacheReadTokens1h   int64    `json:"cache_read_tokens_1h"`
	CacheCreateTokens1h int64    `json:"cache_create_tokens_1h"`
	TTFTP50Ms           *int64   `json:"ttft_p50_ms,omitempty"`
	TTFTP90Ms           *int64   `json:"ttft_p90_ms,omitempty"`
	ErrorRate1h         float64  `json:"error_rate_1h"`
}

type ohlaoRuntimeTimelinePoint struct {
	BucketStart time.Time `json:"bucket_start"`
	Label       string    `json:"label"`
	Requests    int64     `json:"requests"`
	Errors      int64     `json:"errors"`
	RawErrors   int64     `json:"raw_errors"`
	ErrorRate   float64   `json:"error_rate"`
	TTFTP90Ms   *int64    `json:"ttft_p90_ms,omitempty"`
}

type ohlaoErrorFingerprint struct {
	Key                string    `json:"key"`
	Category           string    `json:"category"`
	Ignored            bool      `json:"ignored"`
	ErrorOwner         string    `json:"error_owner,omitempty"`
	ErrorType          string    `json:"error_type,omitempty"`
	StatusCode         int64     `json:"status_code,omitempty"`
	UpstreamStatusCode int64     `json:"upstream_status_code,omitempty"`
	Count              int64     `json:"count"`
	AffectedAccounts   int64     `json:"affected_accounts"`
	SampleMessage      string    `json:"sample_message,omitempty"`
	LatestAt           time.Time `json:"latest_at"`
}

type ohlaoRuntimeWindow struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Minutes  int       `json:"minutes"`
	Start    time.Time `json:"-"`
	End      time.Time `json:"-"`
	IsCustom bool      `json:"-"`
}

type ohlaoGroupStat struct {
	GroupID           *int64  `json:"group_id,omitempty"`
	GroupName         string  `json:"group_name"`
	Platform          string  `json:"platform,omitempty"`
	HasSample         bool    `json:"has_sample"`
	Requests          int64   `json:"requests"`
	Errors            int64   `json:"errors"`
	ErrorRate         float64 `json:"error_rate"`
	TTFTP50Ms         *int64  `json:"ttft_p50_ms,omitempty"`
	TTFTP90Ms         *int64  `json:"ttft_p90_ms,omitempty"`
	NonStreamRequests int64   `json:"non_stream_requests"`
	ImageRequests     int64   `json:"image_requests"`
	CacheReadTokens   int64   `json:"cache_read_tokens"`
	CacheCreateTokens int64   `json:"cache_create_tokens"`
}

type ohlaoErrorLog struct {
	ID          int64     `json:"id"`
	AccountID   *int64    `json:"account_id,omitempty"`
	AccountName string    `json:"account_name,omitempty"`
	GroupID     *int64    `json:"group_id,omitempty"`
	GroupName   string    `json:"group_name,omitempty"`
	Platform    string    `json:"platform,omitempty"`
	Model       string    `json:"model,omitempty"`
	StatusCode  *int64    `json:"status_code,omitempty"`
	ErrorType   string    `json:"error_type,omitempty"`
	ErrorOwner  string    `json:"error_owner,omitempty"`
	Severity    string    `json:"severity,omitempty"`
	Message     string    `json:"message,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type ohlaoHotAccount struct {
	AccountID     int64      `json:"account_id"`
	Name          string     `json:"name"`
	Platform      string     `json:"platform"`
	Status        string     `json:"status"`
	Schedulable   bool       `json:"schedulable"`
	Groups        []string   `json:"groups"`
	Channels      []string   `json:"channels"`
	Requests      int64      `json:"requests"`
	Errors        int64      `json:"errors"`
	ErrorRate     float64    `json:"error_rate"`
	TTFTP50Ms     *int64     `json:"ttft_p50_ms,omitempty"`
	LatestError   string     `json:"latest_error,omitempty"`
	LatestErrorAt *time.Time `json:"latest_error_at,omitempty"`
}

type ohlaoOpsStats struct {
	Samples                   int64      `json:"samples"`
	WindowStart               *time.Time `json:"window_start,omitempty"`
	WindowEnd                 *time.Time `json:"window_end,omitempty"`
	SuccessCount              int64      `json:"success_count"`
	ErrorCountTotal           int64      `json:"error_count_total"`
	BusinessLimitedCount      int64      `json:"business_limited_count"`
	UpstreamErrorCountExcl429 int64      `json:"upstream_error_count_excl_429_529"`
	Upstream429Count          int64      `json:"upstream_429_count"`
	Upstream529Count          int64      `json:"upstream_529_count"`
	TokenConsumed             int64      `json:"token_consumed"`
	AccountSwitchCount        int64      `json:"account_switch_count"`
	AvgQPS                    *float64   `json:"avg_qps,omitempty"`
	MaxQPS                    *float64   `json:"max_qps,omitempty"`
	AvgTPS                    *float64   `json:"avg_tps,omitempty"`
	MaxTPS                    *float64   `json:"max_tps,omitempty"`
	DurationP50Ms             *int64     `json:"duration_p50_ms,omitempty"`
	DurationP90Ms             *int64     `json:"duration_p90_ms,omitempty"`
	TTFTP50Ms                 *int64     `json:"ttft_p50_ms,omitempty"`
	TTFTP90Ms                 *int64     `json:"ttft_p90_ms,omitempty"`
	ErrorRate                 float64    `json:"error_rate"`
}

type ohlaoServerStatus struct {
	SampledAt             *time.Time `json:"sampled_at,omitempty"`
	Healthy               bool       `json:"healthy"`
	Stale                 bool       `json:"stale"`
	CPUUsagePercent       *float64   `json:"cpu_usage_percent,omitempty"`
	MemoryUsedMB          *int64     `json:"memory_used_mb,omitempty"`
	MemoryTotalMB         *int64     `json:"memory_total_mb,omitempty"`
	MemoryUsagePercent    *float64   `json:"memory_usage_percent,omitempty"`
	DBOK                  *bool      `json:"db_ok,omitempty"`
	RedisOK               *bool      `json:"redis_ok,omitempty"`
	DBConnActive          *int64     `json:"db_conn_active,omitempty"`
	DBConnIdle            *int64     `json:"db_conn_idle,omitempty"`
	DBConnWaiting         *int64     `json:"db_conn_waiting,omitempty"`
	GoroutineCount        *int64     `json:"goroutine_count,omitempty"`
	ConcurrencyQueueDepth *int64     `json:"concurrency_queue_depth,omitempty"`
	RedisConnTotal        *int64     `json:"redis_conn_total,omitempty"`
	RedisConnIdle         *int64     `json:"redis_conn_idle,omitempty"`
}

type ohlaoJobHeartbeat struct {
	JobName        string     `json:"job_name"`
	LastRunAt      *time.Time `json:"last_run_at,omitempty"`
	LastSuccessAt  *time.Time `json:"last_success_at,omitempty"`
	LastErrorAt    *time.Time `json:"last_error_at,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	LastDurationMs *int64     `json:"last_duration_ms,omitempty"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
	LastResult     string     `json:"last_result,omitempty"`
}

type ohlaoRuntimeSnapshot struct {
	GeneratedAt         time.Time                   `json:"generated_at"`
	Window              ohlaoRuntimeWindow          `json:"window"`
	Source              ohlaoSourceState            `json:"source"`
	AccountPool         ohlaoAccountPool            `json:"account_pool"`
	Traffic             ohlaoTrafficStats           `json:"traffic"`
	Groups              []ohlaoGroupStat            `json:"groups"`
	Errors              []ohlaoErrorLog             `json:"errors"`
	HotAccounts         []ohlaoHotAccount           `json:"hot_accounts"`
	Ops                 ohlaoOpsStats               `json:"ops"`
	Server              ohlaoServerStatus           `json:"server"`
	Heartbeats          []ohlaoJobHeartbeat         `json:"heartbeats"`
	Timeline            []ohlaoRuntimeTimelinePoint `json:"timeline"`
	ErrorFingerprints   []ohlaoErrorFingerprint     `json:"error_fingerprints"`
	IgnoredErrorClasses []string                    `json:"ignored_error_classes"`
}

type ohlaoSchedulerAccount struct {
	ID                      int64                     `json:"id"`
	Name                    string                    `json:"name"`
	Platform                string                    `json:"platform"`
	BaseURL                 string                    `json:"base_url,omitempty"`
	Status                  string                    `json:"status"`
	Schedulable             bool                      `json:"schedulable"`
	Concurrency             int64                     `json:"concurrency"`
	Priority                int64                     `json:"priority"`
	RateGuardExempt         bool                      `json:"rate_guard_exempt"`
	Groups                  []string                  `json:"groups"`
	GroupRates              []ohlaoSchedulerGroupRate `json:"group_rates"`
	Channels                []string                  `json:"channels"`
	ErrorMessage            string                    `json:"error_message,omitempty"`
	TempUnschedulableUntil  *time.Time                `json:"temp_unschedulable_until,omitempty"`
	TempUnschedulableReason string                    `json:"temp_unschedulable_reason,omitempty"`
	RateLimitResetAt        *time.Time                `json:"rate_limit_reset_at,omitempty"`
	OverloadUntil           *time.Time                `json:"overload_until,omitempty"`
	Requests1h              int64                     `json:"requests_1h"`
	Errors1h                int64                     `json:"errors_1h"`
	ErrorRate1h             float64                   `json:"error_rate_1h"`
	TTFTP50Ms               *int64                    `json:"ttft_p50_ms,omitempty"`
	TTFTP90Ms               *int64                    `json:"ttft_p90_ms,omitempty"`
	StreamRequests1h        int64                     `json:"stream_requests_1h"`
	SlowTTFT1h              int64                     `json:"slow_ttft_1h"`
	LatestErrorStatus       *int64                    `json:"latest_error_status,omitempty"`
	LatestErrorType         string                    `json:"latest_error_type,omitempty"`
	LatestErrorMessage      string                    `json:"latest_error_message,omitempty"`
	LatestErrorAt           *time.Time                `json:"latest_error_at,omitempty"`
	EWMAErrorRate           float64                   `json:"ewma_error_rate,omitempty"`
	EWMATTFTMs              float64                   `json:"ewma_ttft_ms,omitempty"`
	NativeCooldownUntil     *time.Time                `json:"native_cooldown_until,omitempty"`
	NativeCooldownReason    string                    `json:"native_cooldown_reason,omitempty"`
	GroupTTFTBaselineMs     int64                     `json:"group_ttft_baseline_ms,omitempty"`
	QuotaRemainingPct       *float64                  `json:"quota_remaining_pct,omitempty"`
	QuotaResetAt            *time.Time                `json:"quota_reset_at,omitempty"`
	ChannelKey              string                    `json:"channel_key,omitempty"`
	ChannelDegraded         bool                      `json:"channel_degraded,omitempty"`
	UpdatedAt               time.Time                 `json:"updated_at"`
}

type ohlaoSchedulerGroupRate struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	RateMultiplier float64 `json:"rate_multiplier"`
	GuardPaused    bool    `json:"guard_paused,omitempty"`
}

type ohlaoSchedulerGroup struct {
	ID                     int64    `json:"id"`
	Name                   string   `json:"name"`
	Platform               string   `json:"platform"`
	Status                 string   `json:"status"`
	RateMultiplier         float64  `json:"rate_multiplier"`
	DefaultMappedModel     string   `json:"default_mapped_model,omitempty"`
	AvailableBalanceUSD    *float64 `json:"available_balance_usd,omitempty"`
	BalanceChannelCount    int      `json:"balance_channel_count,omitempty"`
	LowBalanceChannelCount int      `json:"low_balance_channel_count,omitempty"`
	QuotaAccountCount      int      `json:"quota_account_count,omitempty"`
	AvgQuotaRemainingPct   *float64 `json:"avg_quota_remaining_pct,omitempty"`
	PriorityMin            *int64   `json:"priority_min,omitempty"`
	PriorityMax            *int64   `json:"priority_max,omitempty"`
	SchedulingMode         string   `json:"scheduling_mode,omitempty"`
}

type ohlaoGroupStatus struct {
	GroupID                int64                     `json:"group_id"`
	GroupName              string                    `json:"group_name"`
	Platform               string                    `json:"platform,omitempty"`
	RateMultiplier         float64                   `json:"rate_multiplier"`
	TotalAccounts          int64                     `json:"total_accounts"`
	AvailableAccounts      int64                     `json:"available_accounts"`
	AvailableBalanceUSD    *float64                  `json:"available_balance_usd,omitempty"`
	BalanceChannelCount    int                       `json:"balance_channel_count,omitempty"`
	LowBalanceChannelCount int                       `json:"low_balance_channel_count,omitempty"`
	QuotaAccountCount      int                       `json:"quota_account_count,omitempty"`
	AvgQuotaRemainingPct   *float64                  `json:"avg_quota_remaining_pct,omitempty"`
	Status                 string                    `json:"status"`
	StatusSource      string                    `json:"status_source"`
	StatusReason      string                    `json:"status_reason,omitempty"`
	MonitorCheckedAt  *time.Time                `json:"monitor_checked_at,omitempty"`
	MonitorWindowMin  int                       `json:"monitor_window_minutes,omitempty"`
	MonitorRequests   int64                     `json:"monitor_requests,omitempty"`
	MonitorErrorRate  *float64                  `json:"monitor_error_rate,omitempty"`
	P90TTFTMs         *int64                    `json:"p90_ttft_ms,omitempty"`
	WindowKey         string                    `json:"window_key,omitempty"`
	BucketSeconds     int64                     `json:"bucket_seconds,omitempty"`
	WindowErrors      int64                     `json:"window_errors,omitempty"`
	Timeline          []ohlaoGroupTimelinePoint `json:"timeline,omitempty"`
	ObservedAt        time.Time                 `json:"observed_at"`
}

type ohlaoGroupTimelinePoint struct {
	Status      string     `json:"status"`
	CheckedAt   *time.Time `json:"checked_at,omitempty"`
	BucketStart *time.Time `json:"bucket_start,omitempty"`
	Requests    int64      `json:"requests,omitempty"`
	Errors      int64      `json:"errors,omitempty"`
	ErrorRate   *float64   `json:"error_rate,omitempty"`
	P90TTFTMs   *int64     `json:"p90_ttft_ms,omitempty"`
}

type ohlaoV2Thresholds struct {
	MinimumSample     int64
	WarningErrorRate  float64
	CriticalErrorRate float64
}

type ohlaoV2Config struct {
	Enabled         bool
	RefreshInterval time.Duration
	GroupIDs        map[int64]struct{}
	Thresholds      ohlaoV2Thresholds
}

type ohlaoV2MetricPoint struct {
	BucketStart time.Time
	Requests    int64
	Errors      int64
}

type ohlaoSchedulerSnapshot struct {
	GeneratedAt time.Time               `json:"generated_at"`
	Source      ohlaoSourceState        `json:"source"`
	Total       int64                   `json:"total"`
	Strategy    ohlaoSchedulerStrategy  `json:"strategy"`
	Items       []ohlaoSchedulerAccount `json:"items"`
	Groups      []ohlaoSchedulerGroup   `json:"groups"`
	CanWrite    bool                    `json:"can_write"`
}

type ohlaoSchedulerStrategy struct {
	AdvancedEnabled             bool                             `json:"advanced_enabled"`
	StickyWeightedEnabled       bool                             `json:"sticky_weighted_enabled"`
	SubscriptionPriorityEnabled bool                             `json:"subscription_priority_enabled"`
	AllowUngroupedKeyScheduling bool                             `json:"allow_ungrouped_key_scheduling"`
	DefaultConcurrency          *int64                           `json:"default_concurrency,omitempty"`
	LBTopK                      *int64                           `json:"lb_top_k,omitempty"`
	Weights                     []ohlaoSchedulerWeight           `json:"weights"`
	PriorityPresets             []config.SchedulerPriorityPreset `json:"priority_presets"`
	OutboxBacklog               int64                            `json:"outbox_backlog"`
	LatestOutboxAt              *time.Time                       `json:"latest_outbox_at,omitempty"`
	Runtime                     ohlaoSchedulerRuntimeStrategy    `json:"runtime"`
	OpenAIFastPolicy            ohlaoOpenAIFastPolicy            `json:"openai_fast_policy"`
	RateGuardCron               string                           `json:"rate_guard_cron"`
}

type ohlaoSchedulerWeight struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	Value *float64 `json:"value,omitempty"`
}

type ohlaoOpenAIFastPolicy struct {
	Enabled       bool                        `json:"enabled"`
	ForcePriority bool                        `json:"force_priority"`
	RuleCount     int                         `json:"rule_count"`
	Summary       string                      `json:"summary"`
	Error         string                      `json:"error,omitempty"`
	Rules         []ohlaoOpenAIFastPolicyRule `json:"rules"`
}

type ohlaoOpenAIFastPolicyRule struct {
	ServiceTier    string   `json:"service_tier"`
	Action         string   `json:"action"`
	Scope          string   `json:"scope"`
	ModelWhitelist []string `json:"model_whitelist,omitempty"`
	FallbackAction string   `json:"fallback_action,omitempty"`
}

type ohlaoSchedulerRuntimeStrategy struct {
	SampledAt             *time.Time `json:"sampled_at,omitempty"`
	ConcurrencyQueueDepth *int64     `json:"concurrency_queue_depth,omitempty"`
	AccountSwitchCount    *int64     `json:"account_switch_count,omitempty"`
}

type ohlaoSchedulerStrategyUpdateResult struct {
	Strategy ohlaoSchedulerStrategy `json:"strategy"`
	Updated  []string               `json:"updated"`
}

type ohlaoAccountKeyBaseline struct {
	ID              int64
	Name            string
	Platform        string
	BaseURL         string
	APIKey          string
	Status          string
	Schedulable     bool
	RateGuardExempt bool
	GroupRates      []ohlaoSchedulerGroupRate
}

type ohlaoRateMonitorSnapshot struct {
	GeneratedAt      time.Time               `json:"generated_at"`
	Source           ohlaoSourceState        `json:"source"`
	Billing          ohlaoRateMonitorBilling `json:"billing"`
	Business         []ohlaoBusinessAnalysis `json:"business"`
	BusinessChannels []ohlaoBusinessAnalysis `json:"business_channels"`
	Items            []ohlaoRateMonitorItem  `json:"items"`
	Errors           []ohlaoRateMonitorError `json:"errors,omitempty"`
	CanWrite         bool                    `json:"can_write"`
	CacheStatus      string                  `json:"cache_status,omitempty"`
	CachedAt         *time.Time              `json:"cached_at,omitempty"`
	CacheToken       string                  `json:"cache_token,omitempty"`
	ReconcileDiff    *ohlaoReconcileDiff     `json:"reconcile_diff,omitempty"`
	HasSnapshot      bool                    `json:"has_snapshot"`
	Refreshing       bool                    `json:"refreshing"`
	RefreshError     string                  `json:"refresh_error,omitempty"`
	NextRetryAt      *time.Time              `json:"next_retry_at,omitempty"`
}

type ohlaoReconcileDiff struct {
	PreviousCachedAt      *time.Time `json:"previous_cached_at,omitempty"`
	UserBilledDelta       float64    `json:"user_billed_delta"`
	ChannelCostDelta      float64    `json:"channel_cost_delta"`
	LocalPoolBilledDelta  float64    `json:"local_pool_billed_delta"`
	RequestsDelta         int64      `json:"requests_delta"`
	BusinessRowsDelta     int        `json:"business_rows_delta"`
	BusinessChannelsDelta int        `json:"business_channels_delta"`
}

type ohlaoRateMonitorBilling struct {
	ProfitVerified           bool     `json:"profit_verified"`
	UnverifiedCostChannels   int      `json:"unverified_cost_channels"`
	TodayActualCost          float64  `json:"today_actual_cost"`
	TodayBilledCost          float64  `json:"today_billed_cost"`
	TodayStandardCost        float64  `json:"today_standard_cost"`
	TodayUserBilledCost      float64  `json:"today_user_billed_cost"`
	TodayInternalBilledCost  float64  `json:"today_internal_billed_cost"`
	TodayUpstreamCost        float64  `json:"today_upstream_cost"`
	TodayExternalCost        float64  `json:"today_external_cost"`
	TodayLocalPoolBilledCost float64  `json:"today_local_pool_billed_cost"`
	TodayLocalPoolCost       float64  `json:"today_local_pool_cost"`
	TodayLocalPoolRequests   int64    `json:"today_local_pool_requests"`
	TodayProfit              float64  `json:"today_profit"`
	TodayProfitRate          *float64 `json:"today_profit_rate,omitempty"`
	TodayRequests            int64    `json:"today_requests"`
	TotalActualCost          float64  `json:"total_actual_cost"`
	TotalBilledCost          float64  `json:"total_billed_cost"`
	TotalStandardCost        float64  `json:"total_standard_cost"`
	TotalUserBilledCost      float64  `json:"total_user_billed_cost"`
	TotalInternalBilledCost  float64  `json:"total_internal_billed_cost"`
	TotalUpstreamCost        float64  `json:"total_upstream_cost"`
	TotalExternalCost        float64  `json:"total_external_cost"`
	TotalLocalPoolBilledCost float64  `json:"total_local_pool_billed_cost"`
	TotalLocalPoolCost       float64  `json:"total_local_pool_cost"`
	TotalLocalPoolRequests   int64    `json:"total_local_pool_requests"`
	TotalProfit              float64  `json:"total_profit"`
	TotalProfitRate          *float64 `json:"total_profit_rate,omitempty"`
	TotalRequests            int64    `json:"total_requests"`
	RangeUserBilledCost      float64  `json:"range_user_billed_cost"`
	RangeChannelBalanceCost  float64  `json:"range_channel_balance_cost"`
	RangeLocalPoolBilledCost float64  `json:"range_local_pool_billed_cost"`
	RangeProfit              float64  `json:"range_profit"`
	RangeProfitRate          *float64 `json:"range_profit_rate,omitempty"`
	RangeRequests            int64    `json:"range_requests"`
	RangeKey                 string   `json:"range_key"`
	RangeLabel               string   `json:"range_label"`
	RangeStart               string   `json:"range_start"`
	RangeEnd                 string   `json:"range_end"`
}

type ohlaoBusinessAnalysis struct {
	ChannelID                        uint       `json:"channel_id"`
	ChannelName                      string     `json:"channel_name"`
	ChannelType                      string     `json:"channel_type"`
	AccountID                        int64      `json:"account_id"`
	AccountName                      string     `json:"account_name"`
	BaseURL                          string     `json:"base_url,omitempty"`
	AccountKind                      string     `json:"account_kind,omitempty"`
	IsLocalPool                      bool       `json:"is_local_pool"`
	UserEmail                        string     `json:"user_email,omitempty"`
	InternalUser                     bool       `json:"internal_user,omitempty"`
	Platform                         string     `json:"platform"`
	Schedulable                      bool       `json:"schedulable"`
	Requests                         int64      `json:"requests"`
	ImageRequests                    int64      `json:"image_requests"`
	Images                           int64      `json:"images"`
	OutputTokens                     int64      `json:"output_tokens"`
	AvgFirstTokenMs                  *float64   `json:"avg_first_token_ms,omitempty"`
	AvgDurationMs                    *float64   `json:"avg_duration_ms,omitempty"`
	TokensPerSecond                  *float64   `json:"tokens_per_second,omitempty"`
	ActualCost                       float64    `json:"actual_cost"`
	BilledCost                       float64    `json:"billed_cost"`
	StandardCost                     float64    `json:"standard_cost"`
	CostSource                       string     `json:"cost_source,omitempty"`
	LedgerCategory                   string     `json:"ledger_category,omitempty"`
	CostCategory                     string     `json:"cost_category,omitempty"`
	EntityKind                       string     `json:"entity_kind,omitempty"`
	EntityKey                        string     `json:"entity_key,omitempty"`
	CostAllocated                    bool       `json:"cost_allocated,omitempty"`
	CostCoverageStart                *time.Time `json:"cost_coverage_start,omitempty"`
	CostCoverageEnd                  *time.Time `json:"cost_coverage_end,omitempty"`
	CostCoverageIncomplete           bool       `json:"cost_coverage_incomplete,omitempty"`
	UpstreamReportedCost             float64    `json:"upstream_reported_cost,omitempty"`
	InternalCost                     float64    `json:"internal_cost,omitempty"`
	InternalBilledCost               float64    `json:"internal_billed_cost,omitempty"`
	UnclassifiedCost                 float64    `json:"unclassified_cost,omitempty"`
	LocalUsageCost                   float64    `json:"local_usage_cost,omitempty"`
	CostDiscrepancy                  float64    `json:"cost_discrepancy,omitempty"`
	CostDisputed                     bool       `json:"cost_disputed,omitempty"`
	ProfitComparable                 bool       `json:"profit_comparable"`
	ReconciliationID                 *uint      `json:"reconciliation_id,omitempty"`
	ReconciliationCost               *float64   `json:"reconciliation_cost,omitempty"`
	ReconciliationUpstreamCost       *float64   `json:"reconciliation_recorded_upstream_cost,omitempty"`
	ReconciliationExternalBilledCost *float64   `json:"reconciliation_recorded_external_billed_cost,omitempty"`
	ReconciliationInternalBilledCost *float64   `json:"reconciliation_recorded_internal_billed_cost,omitempty"`
	ReconciliationNote               string     `json:"reconciliation_note,omitempty"`
	ReconciliationUpdatedAt          *time.Time `json:"reconciliation_updated_at,omitempty"`
	Profit                           float64    `json:"profit"`
	ProfitRate                       *float64   `json:"profit_rate,omitempty"`
	CostPerRequest                   *float64   `json:"cost_per_request,omitempty"`
	ProfitPerRequest                 *float64   `json:"profit_per_request,omitempty"`
	LastUsedAt                       *time.Time `json:"last_used_at,omitempty"`
	Unclassified                     bool       `json:"unclassified,omitempty"`
	AttributionSignature             string     `json:"attribution_signature,omitempty"`
	AttributionSignatures            []string   `json:"attribution_signatures,omitempty"`
	AttributionKind                  string     `json:"attribution_kind,omitempty"`
	AttributionLabel                 string     `json:"attribution_label,omitempty"`
	AttributionChannelID             *uint      `json:"attribution_channel_id,omitempty"`
	AttributionNote                  string     `json:"attribution_note,omitempty"`
}

type ohlaoBusinessAccountMeta struct {
	ChannelID   uint
	ChannelName string
	ChannelType string
	Account     ohlaoAccountKeyBaseline
}

type ohlaoBillingRange struct {
	Key        string
	Label      string
	Start      time.Time
	End        time.Time
	StartLabel string
	EndLabel   string
}

type ohlaoRateMonitorItem struct {
	ChannelID                uint     `json:"channel_id"`
	ChannelName              string   `json:"channel_name"`
	ChannelType              string   `json:"channel_type"`
	ChannelURL               string   `json:"channel_url"`
	ChannelMonitorEnabled    bool     `json:"channel_monitor_enabled"`
	AccountID                int64    `json:"account_id"`
	AccountName              string   `json:"account_name"`
	AccountStatus            string   `json:"account_status,omitempty"`
	Schedulable              bool     `json:"schedulable"`
	RateGuardExempt          bool     `json:"rate_guard_exempt"`
	GuardPaused              bool     `json:"guard_paused"`
	Platform                 string   `json:"platform"`
	BaseURL                  string   `json:"base_url,omitempty"`
	LocalGroupID             int64    `json:"local_group_id,omitempty"`
	LocalGroup               string   `json:"local_group"`
	LocalRatio               float64  `json:"local_ratio"`
	KeyTail                  string   `json:"key_tail,omitempty"`
	UpstreamKeyID            int64    `json:"upstream_key_id,omitempty"`
	UpstreamKeyName          string   `json:"upstream_key_name,omitempty"`
	UpstreamGroup            string   `json:"upstream_group,omitempty"`
	UpstreamGroupDescription string   `json:"upstream_group_description,omitempty"`
	UpstreamRatio            *float64 `json:"upstream_ratio,omitempty"`
	Margin                   *float64 `json:"margin,omitempty"`
	ChannelDiscountRate      float64  `json:"channel_discount_rate"`
	ChannelQuotaCNYRate      float64  `json:"channel_quota_cny_rate"`
	EffectiveUpstreamRatio   *float64 `json:"effective_upstream_ratio,omitempty"`
	EffectiveMargin          *float64 `json:"effective_margin,omitempty"`
	Matched                  bool     `json:"matched"`
	MatchSource              string   `json:"match_source"`
}

type ohlaoRateMonitorError struct {
	ChannelID   uint   `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	Message     string `json:"message"`
}


func registerOHLao(g *gin.RouterGroup, d *Deps) {
	g.GET("/ohlao/runtime", ohlaoRuntime)
	g.GET("/ohlao/runtime-hot-state", ohlaoRuntimeHotState)
	g.GET("/ohlao/system/cpu-guard", func(c *gin.Context) {
		if d == nil || d.CPUGuard == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "cpu guard is unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": d.CPUGuard.Status()})
	})
	g.GET("/ohlao/group-status", func(c *gin.Context) { ohlaoGroupStatuses(c, d) })
	g.GET("/ohlao/admin/group-status", func(c *gin.Context) { ohlaoAdminGroupStatuses(c, d) })
	g.GET("/ohlao/affiliate/summary", ohlaoAffiliateSummary)
	g.GET("/ohlao/scheduler/accounts", func(c *gin.Context) { ohlaoSchedulerAccounts(c, d) })
	g.GET("/ohlao/scheduler/adaptive", func(c *gin.Context) { ohlaoAdaptiveDispatch(c, d) })
	g.PATCH("/ohlao/scheduler/adaptive", func(c *gin.Context) { ohlaoSetAdaptiveDispatch(c, d) })
	g.POST("/ohlao/scheduler/adaptive/run", func(c *gin.Context) { ohlaoRunAdaptiveDispatch(c, d) })
	g.POST("/ohlao/scheduler/adaptive/rollback", func(c *gin.Context) { ohlaoRollbackAdaptiveDispatch(c, d) })
	g.POST("/ohlao/scheduler/adaptive/recalibrate", func(c *gin.Context) { ohlaoRecalibrateAdaptiveDispatch(c, d) })
	g.GET("/ohlao/scheduler/ai-advisor", func(c *gin.Context) { ohlaoAIAdvisorConfig(c, d) })
	g.PUT("/ohlao/scheduler/ai-advisor", func(c *gin.Context) { ohlaoSaveAIAdvisorConfig(c, d) })
	g.POST("/ohlao/scheduler/ai-advisor/test", func(c *gin.Context) { ohlaoTestAIAdvisor(c, d) })
	g.POST("/ohlao/scheduler/ai-advisor/evaluate", func(c *gin.Context) { ohlaoRunAIAdvisor(c, d) })
	g.POST("/ohlao/scheduler/ai-advisor/apply", func(c *gin.Context) { ohlaoApplyAIAdvisorRecommendation(c, d) })
	g.PATCH("/ohlao/scheduler/strategy", ohlaoSetSchedulerStrategy)
	g.GET("/ohlao/billing-summary", func(c *gin.Context) { ohlaoBillingSummaryView(c, d) })
	g.GET("/ohlao/rate-monitor", func(c *gin.Context) { ohlaoRateMonitor(c, d) })
	g.GET("/ohlao/real-model-pricing", func(c *gin.Context) { ohlaoRealModelPricing(c, d) })
	g.GET("/ohlao/auto-pricing/overview", func(c *gin.Context) { ohlaoGetAutoPricingOverview(c, d) })
	g.PUT("/ohlao/auto-pricing/policy", func(c *gin.Context) { ohlaoSaveAutoPricingPolicy(c, d) })
	g.POST("/ohlao/auto-pricing/run", func(c *gin.Context) { ohlaoRunAutoPricing(c, d) })
	g.POST("/ohlao/auto-pricing/groups/:id/restore-baseline", func(c *gin.Context) { ohlaoRestoreAutoPricingBaseline(c, d) })
	g.POST("/ohlao/quick-bootstrap", func(c *gin.Context) { ohlaoQuickBootstrap(c, d) })
	g.GET("/ohlao/rate-guard/status", func(c *gin.Context) { getOHLaoRateGuardStatus(c, d) })
	g.GET("/ohlao/recharge-ledger", func(c *gin.Context) { ohlaoRechargeLedger(c, d) })
	g.POST("/ohlao/recharge-ledger/sync", func(c *gin.Context) { ohlaoRechargeLedgerSync(c, d) })
	g.GET("/ohlao/subscription-ledger", func(c *gin.Context) { ohlaoSubscriptionLedger(c, d) })
	g.GET("/ohlao/cashflow-summary", func(c *gin.Context) { ohlaoCashflowSummary(c, d) })
	g.GET("/ohlao/business-attributions", func(c *gin.Context) { ohlaoListBusinessAttributions(c, d) })
	g.POST("/ohlao/business-attributions", func(c *gin.Context) { ohlaoSaveBusinessAttribution(c, d) })
	g.DELETE("/ohlao/business-attributions", func(c *gin.Context) { ohlaoDeleteBusinessAttribution(c, d) })
	g.GET("/ohlao/business-external-costs", func(c *gin.Context) { ohlaoListBusinessExternalCosts(c, d) })
	g.POST("/ohlao/business-external-costs", func(c *gin.Context) { ohlaoCreateBusinessExternalCost(c, d) })
	g.DELETE("/ohlao/business-external-costs/:id", func(c *gin.Context) { ohlaoDeleteBusinessExternalCost(c, d) })
	g.POST("/ohlao/channel-profit-reconciliations", func(c *gin.Context) { ohlaoSaveChannelProfitReconciliation(c, d) })
	g.DELETE("/ohlao/channel-profit-reconciliations/:id", func(c *gin.Context) { ohlaoDeleteChannelProfitReconciliation(c, d) })
	g.GET("/ohlao/daily-accounting-closures", func(c *gin.Context) { ohlaoListDailyAccountingClosures(c, d) })
	g.GET("/ohlao/daily-accounting-closures.xlsx", func(c *gin.Context) { ohlaoExportDailyAccountingClosures(c, d) })
	g.GET("/ohlao/daily-accounting-closures/:id", func(c *gin.Context) { ohlaoGetDailyAccountingClosure(c, d) })
	g.POST("/ohlao/daily-accounting/upstream-stats", func(c *gin.Context) { ohlaoCollectDailyAccountingUpstreamStats(c, d) })
	g.POST("/ohlao/daily-accounting/retry", func(c *gin.Context) { ohlaoRetryDailyAccounting(c, d) })
	g.POST("/ohlao/daily-accounting-closures", func(c *gin.Context) { ohlaoCreateDailyAccountingClosure(c, d) })
	g.PUT("/ohlao/daily-accounting-closures/:id", func(c *gin.Context) { ohlaoUpdateDailyAccountingClosure(c, d) })
	g.POST("/ohlao/daily-accounting-closures/:id/raw-snapshot", func(c *gin.Context) { ohlaoSaveDailyAccountingRawSnapshot(c, d) })
	g.POST("/ohlao/daily-accounting-closures/:id/adopt-raw", func(c *gin.Context) { ohlaoAdoptDailyAccountingRawSnapshot(c, d) })
	g.PATCH("/ohlao/groups/rate", ohlaoSetGroupRate)
	g.PATCH("/ohlao/scheduler/accounts/:id/priority", ohlaoSetAccountPriority)
	g.PATCH("/ohlao/scheduler/accounts/:id/active", ohlaoSetAccountActive)
	g.POST("/ohlao/scheduler/groups/:id/check-accounts", func(c *gin.Context) { ohlaoCheckSchedulerGroupAccounts(c, d) })
	g.PATCH("/ohlao/scheduler/accounts/:id/rate-guard-exemption", func(c *gin.Context) {
		ohlaoSetAccountRateGuardExemption(c, d)
	})
	g.POST("/ohlao/scheduler/accounts/:id/pause", func(c *gin.Context) {
		ohlaoSetAccountSchedulable(c, false)
	})
	g.POST("/ohlao/scheduler/accounts/:id/resume", func(c *gin.Context) {
		ohlaoSetAccountSchedulable(c, true)
	})
	g.GET("/ohlao/security/overview", func(c *gin.Context) { ohlaoSecurityOverview(c, d) })
	g.GET("/ohlao/security/events", func(c *gin.Context) { ohlaoSecurityEvents(c, d) })
	g.POST("/ohlao/security/events/:id/ack", func(c *gin.Context) { ohlaoAckSecurityEvent(c, d) })
	g.POST("/ohlao/security/scan", func(c *gin.Context) { ohlaoScanSecurity(c, d) })
	g.GET("/ohlao/security/policy", func(c *gin.Context) { ohlaoGetSecurityPolicy(c, d) })
	g.PUT("/ohlao/security/policy", func(c *gin.Context) { ohlaoSaveSecurityPolicy(c, d) })
}


func formatOHLaoRateRatio(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func formatOHLaoRateRatioPtr(value *float64) string {
	if value == nil {
		return "-"
	}
	return formatOHLaoRateRatio(*value)
}

func formatOHLaoRateMargin(value *float64) string {
	if value == nil {
		return "-"
	}
	rounded := math.Round(*value*1_000_000) / 1_000_000
	if math.Abs(rounded) < 0.0000005 {
		rounded = 0
	}
	prefix := ""
	if rounded > 0 {
		prefix = "+"
	}
	return prefix + formatOHLaoRateRatio(rounded)
}

func emptyAsDash(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "-"
	}
	return value
}

func profitRate(profit, revenue float64) *float64 {
	if revenue <= 0 {
		return nil
	}
	v := profit / revenue
	return &v
}

func perRequest(value float64, requests int64) *float64 {
	if requests <= 0 {
		return nil
	}
	v := value / float64(requests)
	return &v
}

func secretTail(secret string) string {
	secret = strings.TrimSpace(secret)
	if len(secret) <= 4 {
		return ""
	}
	return secret[len(secret)-4:]
}

func extractOHLaoHost(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	parseValue := value
	if !strings.Contains(parseValue, "://") {
		parseValue = "https://" + parseValue
	}
	if u, err := url.Parse(parseValue); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return strings.Split(value, "/")[0]
}

func normalizeOHLaoHost(host string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www."), "/")
}

func compactOHLaoText(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (r >= '\u4e00' && r <= '\u9fa5') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func queryInt(c *gin.Context, name string, fallback int) int {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func nullIntPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

func nullBoolPtr(v sql.NullBool) *bool {
	if !v.Valid {
		return nil
	}
	return &v.Bool
}

func nullTimePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	return &v.Time
}

func boolPtrTrue(v *bool) bool {
	return v != nil && *v
}

func rate(numerator, denominator int64) float64 {
	if denominator <= 0 {
		if numerator > 0 {
			return 1
		}
		return 0
	}
	value := float64(numerator) / float64(denominator)
	return math.Round(value*10000) / 10000
}

func splitGroups(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func splitGroupRates(raw string) []ohlaoSchedulerGroupRate {
	if strings.TrimSpace(raw) == "" {
		return []ohlaoSchedulerGroupRate{}
	}
	lines := strings.Split(raw, "\n")
	out := make([]ohlaoSchedulerGroupRate, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 2 && len(parts) != 3 {
			continue
		}
		offset := 0
		var groupID int64
		if len(parts) == 3 {
			parsedID, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
			if err != nil || parsedID <= 0 {
				continue
			}
			groupID = parsedID
			offset = 1
		}
		name := strings.TrimSpace(parts[offset])
		if name == "" {
			continue
		}
		rateMultiplier, err := strconv.ParseFloat(strings.TrimSpace(parts[offset+1]), 64)
		if err != nil {
			continue
		}
		out = append(out, ohlaoSchedulerGroupRate{
			ID:             groupID,
			Name:           name,
			RateMultiplier: rateMultiplier,
		})
	}
	return out
}
