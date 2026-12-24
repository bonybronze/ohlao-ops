// Package connector 定义上游渠道连接器接口与公共类型，由 newapi / sub2api 等子包注册具体实现。
//
// 使用方法：
//
//	import _ "github.com/bejix/upstream-ops/backend/connector/newapi"
//	import _ "github.com/bejix/upstream-ops/backend/connector/sub2api"
//
//	c, err := connector.For("newapi")
//	session, err := c.Login(ctx, channel)
package connector

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ChannelType 渠道类型枚举，与 storage.ChannelType 同步。
type ChannelType string

const (
	TypeNewAPI  ChannelType = "newapi"
	TypeSub2API ChannelType = "sub2api"
	// TypeThirdPartyMedia 第三方媒体 OpenAPI 连接器：提供开放 API + Bearer 密钥，
	// 支持直接采集型号清单（含单价）与钱包余额。
	TypeThirdPartyMedia ChannelType = "third_party_media"
	// TypeOllama Ollama Cloud 官方云余额接口（GET /api/balance + Bearer API Key）。
	TypeOllama ChannelType = "ollama"
	// TypeAPICompat 通用标准协议渠道（OpenAI / Anthropic / Gemini 模型目录 + 可选自定义 JSON 余额接口）。
	TypeAPICompat ChannelType = "api_compat"
	// TypeThirdPartyRelay 第三方中转 OpenAPI（Skills / Keys）连接器。
	TypeThirdPartyRelay ChannelType = "third_party_relay"
)

// Channel 已解密的渠道连接信息，由 channel 层负责构造。
type Channel struct {
	ID                     uint
	Name                   string
	Type                   ChannelType
	SiteURL                string
	UsageStatsPath         string
	Username               string
	Password               string
	LoginExtraParams       map[string]any
	TurnstileEnabled       bool
	ProxyURL               string
	RechargeMultiplier     *float64
	RechargeMultiplierMode string
	// TurnstileToken 由调用方在 Login 前预先求解打码后填入；为空则直接发起登录。
	TurnstileToken string
}

const (
	RechargeMultiplierModeDivide   = "divide"
	RechargeMultiplierModeMultiply = "multiply"
)

func NormalizeRechargeMultiplierMode(mode string) string {
	switch strings.TrimSpace(mode) {
	case RechargeMultiplierModeMultiply:
		return RechargeMultiplierModeMultiply
	default:
		return RechargeMultiplierModeDivide
	}
}

func ApplyRechargeMultiplier(value float64, multiplier *float64, mode string) float64 {
	if multiplier == nil || *multiplier <= 0 {
		return value
	}
	if NormalizeRechargeMultiplierMode(mode) == RechargeMultiplierModeMultiply {
		return round4(value * *multiplier)
	}
	return round4(value / *multiplier)
}

// QuotaCostFactorProvider uses the same conversion as balance/usage collection.
// Missing upstream conversion data must not be silently treated as a live cost.
type QuotaCostFactorProvider interface {
	QuotaCostFactor(context.Context, *Channel, *AuthSession) (float64, error)
}

func RechargeCostFactor(multiplier *float64, mode string) float64 {
	if multiplier == nil || *multiplier <= 0 {
		return 1
	}
	if NormalizeRechargeMultiplierMode(mode) == RechargeMultiplierModeMultiply {
		return *multiplier
	}
	return 1 / *multiplier
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// AuthSession 登录后产生的会话凭据。明文，由 channel 层负责加密落库。
type AuthSession struct {
	// UserID 上游账号 ID 字符串。NewAPI 必须在后续请求头里附带 `New-Api-User: <id>`。
	// 不是机密信息，channel 层按明文存。
	UserID       string
	APIKey       string
	AccessToken  string
	RefreshToken string
	Cookie       string
	CSRFToken    string
	ExpiresAt    time.Time

	// 以下可选字段仅供 api_compat 通用协议连接器使用（来自加密 TokenCredential，不单独明文落库）。
	Protocol          string
	ModelsPath        string
	BalancePath       string
	BalanceMethod     string
	BalanceJSONPath   string
	BalanceAuthHeader string
	BalanceCookie     string
	BalanceBody       string

	// VerifiedBalance is a transient, never-persisted balance fetched by a
	// CheckAuth implementation that validates credentials through GetBalance
	// (Ollama, api_compat with a custom balance path, third-party relay).
	// The balance collector consumes it once via TakeVerifiedBalance instead
	// of querying the same endpoint again, so a rate limit on a duplicate
	// request cannot discard the first success. It is only set during the
	// EnsureSession call that produced this session object.
	VerifiedBalance *BalanceResult
}

// TakeVerifiedBalance returns and clears the balance captured during
// CheckAuth, so a reused session object can never serve a stale balance twice.
func (s *AuthSession) TakeVerifiedBalance() *BalanceResult {
	if s == nil {
		return nil
	}
	res := s.VerifiedBalance
	s.VerifiedBalance = nil
	return res
}

// BalanceDetail 保存连接器返回的结构化余额拆分（如 Ollama Cloud 的套餐余额、充值包余额与周期剩余百分比）。
type BalanceDetail struct {
	PurchasedUSD        *float64 `json:"purchased_usd,omitempty"`
	IncludedUSD         *float64 `json:"included_usd,omitempty"`
	AllowanceUSD        *float64 `json:"allowance_usd,omitempty"`
	PeriodFrom          string   `json:"period_from,omitempty"`
	PeriodUntil         string   `json:"period_until,omitempty"`
	SessionRemainingPct *float64 `json:"session_remaining_pct,omitempty"`
	SessionResetsAt     string   `json:"session_resets_at,omitempty"`
	WeeklyRemainingPct  *float64 `json:"weekly_remaining_pct,omitempty"`
	WeeklyResetsAt      string   `json:"weekly_resets_at,omitempty"`
}

// BillingLocation is the business-day timezone shared with the operating
// page (ohlaoBillingLocation in backend/api). It lives in the connector
// package because api imports connector, so connectors cannot reference the
// api helper without an import cycle. Asia/Shanghai has no DST, so the
// fixed-zone fallback is equivalent for day-boundary purposes.
func BillingLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err == nil {
		return loc
	}
	return time.FixedZone("Asia/Shanghai", 8*60*60)
}

// BillingDayStart returns Beijing midnight at the start of the business day
// containing now, regardless of the process timezone (TZ).
func BillingDayStart(now time.Time) time.Time {
	loc := BillingLocation()
	inLoc := now.In(loc)
	return time.Date(inLoc.Year(), inLoc.Month(), inLoc.Day(), 0, 0, 0, 0, loc)
}

// BalanceResult 一次余额采集结果。Balance 已经换算成显示单位（一般是 USD 等值）。
type BalanceResult struct {
	Balance        float64
	TotalRecharged *float64
	Detail         *BalanceDetail
	SampledAt      time.Time
}

// CostResult 一次消费采集结果。单位统一为展示货币（通常是 USD）。
type CostResult struct {
	TodayCost         float64
	TotalCost         float64
	PreserveTotalCost bool
}

type CostDailyPoint struct {
	Date     string
	Cost     float64
	Observed bool
}

// CostRangeResult 是渠道侧按时间范围返回的真实扣款。
// Cost 已经统一换算为展示货币口径，通常是 USD。
type CostRangeResult struct {
	Cost      float64
	Daily     []CostDailyPoint
	SampledAt time.Time
}

// UsageRecord is an immutable upstream usage-log observation. It is persisted
// locally at the daily capture boundary and never overwritten by a recheck.
type UsageRecord struct {
	RequestID  string // Never the billing row ID.
	Model      string
	UpstreamID int64
	APIKeyID   int64
	ActualCost float64
	Cost       float64
	CreatedAt  time.Time
}

type UsageRecordResult struct {
	Records   []UsageRecord
	SampledAt time.Time
}

// UsagePageStatsResult mirrors the aggregate shown on the upstream usage page.
// It is intentionally separate from immutable usage records because some
// upstreams include billed items that are absent from the paginated detail API.
type UsagePageStatsResult struct {
	ActualCost float64 // Upstream wallet deduction, before recharge conversion.
	Cost       float64
	Requests   int64
	SampledAt  time.Time
	SourceURL  string
}

type RechargeLedgerResult struct {
	TotalCompletedAmount float64
	CompletedOrders      int
	ObservedItems        int
	Source               string
	Complete             bool
	FirstOccurredAt      *time.Time
	LastOccurredAt       *time.Time
	SampledAt            time.Time
}

// RateCollection describes whether rates are a complete group list or a scoped view.
type RateCollection struct {
	Items    []RateResult
	Complete bool
}

// RateResult 一条倍率记录。GroupID 在上游提供稳定 ID 时用于区分改名与删除。
type RateResult struct {
	GroupID         int64
	ModelName       string
	Description     string
	Ratio           float64
	CompletionRatio float64
}

// AnnouncementResult 一条从上游同步到的公告。
type AnnouncementResult struct {
	SourceKey       string
	Title           string
	Content         string
	Type            string
	Link            string
	PublishedAt     *time.Time
	SourceUpdatedAt *time.Time
}

// RedeemResult 一次兑换的统一结果。
type RedeemResult struct {
	Message        string   `json:"message"`
	Type           string   `json:"type"`
	Value          float64  `json:"value"`
	NewBalance     *float64 `json:"new_balance,omitempty"`
	NewConcurrency *int     `json:"new_concurrency,omitempty"`
	GroupName      *string  `json:"group_name,omitempty"`
	ValidityDays   *int     `json:"validity_days,omitempty"`
}

type RechargeMethod struct {
	Type      string  `json:"type"`
	Name      string  `json:"name"`
	MinAmount float64 `json:"min_amount"`
	MaxAmount float64 `json:"max_amount"`
}

type RechargeInfo struct {
	AmountLabel       string           `json:"amount_label"`
	AmountStep        float64          `json:"amount_step"`
	MinAmount         float64          `json:"min_amount"`
	MaxAmount         float64          `json:"max_amount"`
	PresetAmounts     []float64        `json:"preset_amounts"`
	HelpText          string           `json:"help_text,omitempty"`
	HelpImageURL      string           `json:"help_image_url,omitempty"`
	AlipayForceQRCode bool             `json:"alipay_force_qrcode"`
	Methods           []RechargeMethod `json:"methods"`
}

type RechargeRequest struct {
	Amount        float64 `json:"amount"`
	PaymentMethod string  `json:"payment_method"`
	IsMobile      bool    `json:"is_mobile"`
}

type RechargeLaunch struct {
	Mode       string            `json:"mode"`
	QRCode     string            `json:"qr_code,omitempty"`
	PayURL     string            `json:"pay_url,omitempty"`
	FormAction string            `json:"form_action,omitempty"`
	FormFields map[string]string `json:"form_fields,omitempty"`
	ExpiresAt  *time.Time        `json:"expires_at,omitempty"`
}

type SubscriptionMethod struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type SubscriptionPlan struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description,omitempty"`
	Price           float64  `json:"price"`
	Currency        string   `json:"currency,omitempty"`
	Validity        string   `json:"validity,omitempty"`
	GroupName       string   `json:"group_name,omitempty"`
	Quota           float64  `json:"quota,omitempty"`
	DailyLimitUSD   *float64 `json:"daily_limit_usd,omitempty"`
	WeeklyLimitUSD  *float64 `json:"weekly_limit_usd,omitempty"`
	MonthlyLimitUSD *float64 `json:"monthly_limit_usd,omitempty"`
	Features        []string `json:"features,omitempty"`
	PaymentMethods  []string `json:"payment_methods,omitempty"`
}

type SubscriptionInfo struct {
	Plans   []SubscriptionPlan   `json:"plans"`
	Methods []SubscriptionMethod `json:"methods"`
}

type SubscriptionRequest struct {
	PlanID        string `json:"plan_id"`
	PaymentMethod string `json:"payment_method"`
	IsMobile      bool   `json:"is_mobile"`
}

type SubscriptionLaunch = RechargeLaunch

type SubscriptionUsageWindow struct {
	LimitUSD         float64    `json:"limit_usd"`
	UsedUSD          float64    `json:"used_usd"`
	RemainingUSD     float64    `json:"remaining_usd"`
	RemainingPercent float64    `json:"remaining_percent"`
	UsedPercent      float64    `json:"used_percent"`
	WindowStart      *time.Time `json:"window_start,omitempty"`
	ResetsAt         *time.Time `json:"resets_at,omitempty"`
	ResetsInSeconds  int64      `json:"resets_in_seconds"`
}

type SubscriptionUsage struct {
	ID            int64                    `json:"id"`
	GroupID       int64                    `json:"group_id"`
	GroupName     string                   `json:"group_name"`
	Status        string                   `json:"status"`
	StartsAt      *time.Time               `json:"starts_at,omitempty"`
	ExpiresAt     *time.Time               `json:"expires_at,omitempty"`
	ExpiresInDays int                      `json:"expires_in_days"`
	Daily         *SubscriptionUsageWindow `json:"daily,omitempty"`
	Weekly        *SubscriptionUsageWindow `json:"weekly,omitempty"`
	Monthly       *SubscriptionUsageWindow `json:"monthly,omitempty"`
}

type SubscriptionUsageInfo struct {
	Items []SubscriptionUsage `json:"items"`
}

type APIKeyQuery struct {
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	Search   string `json:"search"`
	Status   string `json:"status"`
	GroupID  string `json:"group_id"`
}

type APIKeyPage struct {
	Items    []APIKey `json:"items"`
	Total    int64    `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"page_size"`
	Pages    int      `json:"pages"`
}

type APIKeyGroup struct {
	ID           *int64  `json:"id,omitempty"`
	Name         string  `json:"name"`
	Description  string  `json:"description,omitempty"`
	Ratio        float64 `json:"ratio"`
	RateVerified bool    `json:"rate_verified"`
	MaxRatio     float64 `json:"max_ratio"`
}

type APIKey struct {
	GroupFallbackEnabled bool       `json:"group_fallback_enabled,omitempty"`
	FallbackGroupIDs     []int64    `json:"fallback_group_ids,omitempty"`
	ID                   int64      `json:"id"`
	Key                  string     `json:"key"`
	KeyMasked            string     `json:"key_masked,omitempty"`
	KeyPrefix            string     `json:"key_prefix,omitempty"`
	Name                 string     `json:"name"`
	Status               string     `json:"status"`
	Group                string     `json:"group,omitempty"`
	GroupName            string     `json:"group_name,omitempty"`
	GroupDescription     string     `json:"group_description,omitempty"`
	GroupRatio           float64    `json:"group_ratio"`
	GroupRateVerified    bool       `json:"group_rate_verified"`
	GroupMaxRatio        float64    `json:"group_max_ratio"`
	GroupID              *int64     `json:"group_id,omitempty"`
	Quota                float64    `json:"quota"`
	QuotaUsed            float64    `json:"quota_used"`
	UnlimitedQuota       bool       `json:"unlimited_quota"`
	ExpiredTime          int64      `json:"expired_time"`
	ExpiresAt            *time.Time `json:"expires_at,omitempty"`
	CreatedAt            *time.Time `json:"created_at,omitempty"`
	UpdatedAt            *time.Time `json:"updated_at,omitempty"`
	LastUsedAt           *time.Time `json:"last_used_at,omitempty"`
	AllowIPs             string     `json:"allow_ips,omitempty"`
	IPWhitelist          []string   `json:"ip_whitelist,omitempty"`
	IPBlacklist          []string   `json:"ip_blacklist,omitempty"`
	ModelLimitsEnabled   bool       `json:"model_limits_enabled"`
	ModelLimits          string     `json:"model_limits,omitempty"`
	CrossGroupRetry      bool       `json:"cross_group_retry"`
	RateLimit5h          float64    `json:"rate_limit_5h"`
	RateLimit1d          float64    `json:"rate_limit_1d"`
	RateLimit7d          float64    `json:"rate_limit_7d"`
	Usage5h              float64    `json:"usage_5h"`
	Usage1d              float64    `json:"usage_1d"`
	Usage7d              float64    `json:"usage_7d"`
}

type APIKeyCreateRequest struct {
	Name               string   `json:"name"`
	CustomKey          string   `json:"custom_key,omitempty"`
	Group              string   `json:"group,omitempty"`
	GroupID            *int64   `json:"group_id,omitempty"`
	RemainQuota        *int     `json:"remain_quota,omitempty"`
	Quota              *float64 `json:"quota,omitempty"`
	UnlimitedQuota     *bool    `json:"unlimited_quota,omitempty"`
	ExpiredTime        *int64   `json:"expired_time,omitempty"`
	ExpiresInDays      *int     `json:"expires_in_days,omitempty"`
	ModelLimitsEnabled *bool    `json:"model_limits_enabled,omitempty"`
	ModelLimits        string   `json:"model_limits,omitempty"`
	AllowIPs           string   `json:"allow_ips,omitempty"`
	IPWhitelist        []string `json:"ip_whitelist,omitempty"`
	IPBlacklist        []string `json:"ip_blacklist,omitempty"`
	CrossGroupRetry    *bool    `json:"cross_group_retry,omitempty"`
	RateLimit5h        *float64 `json:"rate_limit_5h,omitempty"`
	RateLimit1d        *float64 `json:"rate_limit_1d,omitempty"`
	RateLimit7d        *float64 `json:"rate_limit_7d,omitempty"`
}

type APIKeyUpdateRequest struct {
	Name                *string  `json:"name,omitempty"`
	Group               *string  `json:"group,omitempty"`
	GroupID             *int64   `json:"group_id,omitempty"`
	Status              *string  `json:"status,omitempty"`
	RemainQuota         *int     `json:"remain_quota,omitempty"`
	Quota               *float64 `json:"quota,omitempty"`
	UnlimitedQuota      *bool    `json:"unlimited_quota,omitempty"`
	ExpiredTime         *int64   `json:"expired_time,omitempty"`
	ExpiresAt           *string  `json:"expires_at,omitempty"`
	ModelLimitsEnabled  *bool    `json:"model_limits_enabled,omitempty"`
	ModelLimits         *string  `json:"model_limits,omitempty"`
	AllowIPs            *string  `json:"allow_ips,omitempty"`
	IPWhitelist         []string `json:"ip_whitelist,omitempty"`
	IPBlacklist         []string `json:"ip_blacklist,omitempty"`
	CrossGroupRetry     *bool    `json:"cross_group_retry,omitempty"`
	RateLimit5h         *float64 `json:"rate_limit_5h,omitempty"`
	RateLimit1d         *float64 `json:"rate_limit_1d,omitempty"`
	RateLimit7d         *float64 `json:"rate_limit_7d,omitempty"`
	ResetQuota          *bool    `json:"reset_quota,omitempty"`
	ResetRateLimitUsage *bool    `json:"reset_rate_limit_usage,omitempty"`
}

// Connector 上游连接器统一接口。
//
//   - GetTurnstileSiteKey  从上游公开接口读取 Turnstile site key（无需鉴权）
//   - Login                登录获取 session
//   - CheckAuth            使用现有 session 做一次轻量校验，确认未过期
//   - GetBalance           拉取当前余额
//   - GetRates             拉取当前所有可见的倍率
//   - RedeemCode           在线兑换兑换码
type Connector interface {
	// GetTurnstileSiteKey 返回上游当前的 Turnstile site key。
	// 站点没有开启 Turnstile 时返回 ""（不视作错误）。
	GetTurnstileSiteKey(ctx context.Context, channel *Channel) (string, error)

	Login(ctx context.Context, channel *Channel) (*AuthSession, error)
	CheckAuth(ctx context.Context, channel *Channel, session *AuthSession) error
	GetBalance(ctx context.Context, channel *Channel, session *AuthSession) (*BalanceResult, error)
	GetCosts(ctx context.Context, channel *Channel, session *AuthSession) (*CostResult, error)
	GetRates(ctx context.Context, channel *Channel, session *AuthSession) (RateCollection, error)
	GetAnnouncements(ctx context.Context, channel *Channel, session *AuthSession) ([]AnnouncementResult, error)
	RedeemCode(ctx context.Context, channel *Channel, session *AuthSession, code string) (*RedeemResult, error)
	GetRechargeInfo(ctx context.Context, channel *Channel, session *AuthSession) (*RechargeInfo, error)
	CreateRecharge(ctx context.Context, channel *Channel, session *AuthSession, req RechargeRequest) (*RechargeLaunch, error)
	GetSubscriptionInfo(ctx context.Context, channel *Channel, session *AuthSession) (*SubscriptionInfo, error)
	CreateSubscription(ctx context.Context, channel *Channel, session *AuthSession, req SubscriptionRequest) (*SubscriptionLaunch, error)
	GetSubscriptionUsage(ctx context.Context, channel *Channel, session *AuthSession) (*SubscriptionUsageInfo, error)
	ListAPIKeys(ctx context.Context, channel *Channel, session *AuthSession, query APIKeyQuery) (*APIKeyPage, error)
	ListAPIKeyGroups(ctx context.Context, channel *Channel, session *AuthSession) ([]APIKeyGroup, error)
	CreateAPIKey(ctx context.Context, channel *Channel, session *AuthSession, req APIKeyCreateRequest) (*APIKey, error)
	UpdateAPIKey(ctx context.Context, channel *Channel, session *AuthSession, id int64, req APIKeyUpdateRequest) (*APIKey, error)
	DeleteAPIKey(ctx context.Context, channel *Channel, session *AuthSession, id int64) error
	RevealAPIKey(ctx context.Context, channel *Channel, session *AuthSession, id int64) (string, error)
}

// SessionRefresher 是支持 refresh_token 续期的 connector 可选能力。
type SessionRefresher interface {
	RefreshSession(ctx context.Context, channel *Channel, session *AuthSession) (*AuthSession, error)
}

// CostRangeGetter 是支持按自然时间范围拉取真实消费的 connector 可选能力。
// 经营核算优先使用它，避免用本地采样估算渠道成本。
type CostRangeGetter interface {
	GetCostForRange(ctx context.Context, channel *Channel, session *AuthSession, start, end time.Time) (*CostRangeResult, error)
}

// UsageRecordGetter exposes the raw usage-record page for immutable daily
// capture and read-only reconciliation.
type UsageRecordGetter interface {
	GetUsageRecordsForRange(ctx context.Context, channel *Channel, session *AuthSession, start, end time.Time) (*UsageRecordResult, error)
}

// UsageRecordCollector delivers validated pages for durable, idempotent capture.
type UsageRecordCollector interface {
	CollectUsageRecordsForRange(context.Context, *Channel, *AuthSession, time.Time, time.Time, func([]UsageRecord) error) error
}

type usageRecordResumeOffsetCtxKey struct{}

// WithUsageRecordResumeOffset attaches the already-captured record count for a
// date range so paginated collectors (with sort_order=asc over immutable rows)
// can resume near the tail instead of re-scanning from page 1 into rate limits.
func WithUsageRecordResumeOffset(ctx context.Context, capturedCount int64) context.Context {
	if ctx == nil || capturedCount <= 0 {
		return ctx
	}
	return context.WithValue(ctx, usageRecordResumeOffsetCtxKey{}, capturedCount)
}

// UsageRecordResumeOffsetFromContext returns the resume record count if present.
func UsageRecordResumeOffsetFromContext(ctx context.Context) int64 {
	if ctx == nil {
		return 0
	}
	v, _ := ctx.Value(usageRecordResumeOffsetCtxKey{}).(int64)
	if v <= 0 {
		return 0
	}
	return v
}

// RecentKeyUsageSampler fetches at most the newest `limit` billed consumption
// records for one upstream key after `since` (read-only spot sampling).
type RecentKeyUsageSampler interface {
	SampleRecentKeyUsage(ctx context.Context, channel *Channel, session *AuthSession, apiKeyID int64, tokenName string, since time.Time, limit int) ([]UsageRecord, error)
}

// UsagePageStatsGetter reads the same aggregate used by the upstream usage
// page for a selected date range.
type UsagePageStatsGetter interface {
	GetUsagePageStatsForRange(ctx context.Context, channel *Channel, session *AuthSession, start, end time.Time) (*UsagePageStatsResult, error)
}

type RechargeLedgerGetter interface {
	GetRechargeLedger(ctx context.Context, channel *Channel, session *AuthSession) (*RechargeLedgerResult, error)
}

type ProxySetter interface {
	SetProxy(proxyURL string)
}

type HTTPConfig struct {
	Timeout   time.Duration
	UserAgent string
}

type HTTPConfigSetter interface {
	SetHTTPConfig(cfg HTTPConfig)
}

// Factory 构造一个全新的 Connector 实例。
type Factory func() Connector

var (
	mu       sync.RWMutex
	registry = map[ChannelType]Factory{}
)

// Register 由子包在 init() 中调用，注册其类型对应的 Connector 构造器。
func Register(t ChannelType, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	registry[t] = f
}

// For 按 ChannelType 取一个新的 Connector。未注册返回错误。
func For(t ChannelType) (Connector, error) {
	mu.RLock()
	defer mu.RUnlock()
	f, ok := registry[t]
	if !ok {
		return nil, fmt.Errorf("connector %q is not registered (did you forget the blank import?)", t)
	}
	return f(), nil
}

var (
	pooledTransportOnce sync.Once
	pooledTransport     *http.Transport
)

// PooledTransport returns the shared connection-pooled Transport for upstream connectors.
// Callers that mutate per-client fields (such as Proxy) must use ClonePooledTransport.
func PooledTransport() *http.Transport {
	pooledTransportOnce.Do(func() {
		var t *http.Transport
		if dt, ok := http.DefaultTransport.(*http.Transport); ok && dt != nil {
			t = dt.Clone()
		} else {
			t = &http.Transport{
				Proxy: http.ProxyFromEnvironment,
			}
		}
		t.DialContext = (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext
		t.TLSHandshakeTimeout = 8 * time.Second
		t.ResponseHeaderTimeout = 25 * time.Second
		t.IdleConnTimeout = 90 * time.Second
		t.MaxIdleConns = 64
		t.MaxIdleConnsPerHost = 12
		t.MaxConnsPerHost = 16
		pooledTransport = t
	})
	return pooledTransport
}

// ClonePooledTransport returns a fresh transport copy safe for per-instance proxy configuration.
func ClonePooledTransport() *http.Transport {
	return PooledTransport().Clone()
}

type cachedProxyTransport struct {
	transport *http.Transport
	lastUsed  time.Time
}

var (
	proxyTransportMu    sync.Mutex
	proxyTransportCache = map[string]*cachedProxyTransport{}
)

const maxCachedProxyTransports = 32

// PooledProxyTransport returns a connection-pooled *http.Transport bound to proxyURL,
// reusing idle TCP/TLS connections across requests with LRU eviction and cleanup.
func PooledProxyTransport(proxyURL string) *http.Transport {
	raw := strings.TrimSpace(proxyURL)
	if raw == "" {
		return PooledTransport()
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return PooledTransport()
	}

	now := time.Now()
	proxyTransportMu.Lock()
	defer proxyTransportMu.Unlock()
	if entry, ok := proxyTransportCache[raw]; ok {
		entry.lastUsed = now
		return entry.transport
	}
	if len(proxyTransportCache) >= maxCachedProxyTransports {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range proxyTransportCache {
			if oldestKey == "" || v.lastUsed.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.lastUsed
			}
		}
		if oldestKey != "" {
			if evicted := proxyTransportCache[oldestKey]; evicted != nil && evicted.transport != nil {
				evicted.transport.CloseIdleConnections()
			}
			delete(proxyTransportCache, oldestKey)
		}
	}
	t := PooledTransport().Clone()
	t.Proxy = http.ProxyURL(parsed)
	proxyTransportCache[raw] = &cachedProxyTransport{
		transport: t,
		lastUsed:  now,
	}
	return t
}

const maxConcurrentPerUpstreamHost = 3

var (
	hostSlotMu  sync.Mutex
	hostSlotSem = map[string]chan struct{}{}
)

// AcquireHostSlot bounds concurrent in-flight requests to the same upstream host
// so parallel sampling/sync jobs do not burst a single upstream into 429 rate limits.
func AcquireHostSlot(ctx context.Context, rawURL string) (func(), error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || strings.TrimSpace(u.Host) == "" {
		return func() {}, nil
	}
	host := strings.ToLower(strings.TrimSpace(u.Host))
	hostSlotMu.Lock()
	sem := hostSlotSem[host]
	if sem == nil {
		sem = make(chan struct{}, maxConcurrentPerUpstreamHost)
		hostSlotSem[host] = sem
	}
	hostSlotMu.Unlock()

	select {
	case sem <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() { <-sem })
		}, nil
	case <-ctx.Done():
		return func() {}, ctx.Err()
	}
}

// SleepWithContext waits up to wait respecting ctx deadline and cancellation.
// Returns false if remaining context deadline is insufficient or context cancelled.
func SleepWithContext(ctx context.Context, wait time.Duration) bool {
	if wait <= 0 {
		return ctx.Err() == nil
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= wait+500*time.Millisecond {
		return false
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
