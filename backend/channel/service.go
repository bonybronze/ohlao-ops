// Package channel 提供渠道领域服务：把存储层的加密字段解开成 connector.Channel，
// 处理登录会话的复用与刷新、手动测试登录、手动刷新余额 / 倍率等。
package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/captcha"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
)

// SessionRefreshThreshold 距离过期还有多久就提前刷新登录。
const SessionRefreshThreshold = 5 * time.Minute

// tokenSessionTTL token 模式下给用户提供的 access_token 一个兜底有效期。
// 真正失效检测靠 connector.CheckAuth；若凭据里有 refresh_token，会优先尝试刷新并回写。
const tokenSessionTTL = 365 * 24 * time.Hour

// Service 渠道领域服务。
var (
	ErrInvalidInput  = errors.New("invalid channel input")
	ErrDuplicateName = errors.New("channel name already exists")
)

type Service struct {
	Channels     *storage.Channels
	AuthSessions *storage.AuthSessions
	Captchas     *storage.Captchas
	Rates        *storage.Rates
	MonitorLogs  *storage.MonitorLogs
	Cipher       *crypto.Cipher

	mu              sync.RWMutex
	proxyConfig     config.ProxyConfig
	upstream        config.UpstreamConfig
	sessionAttempts sync.Map
}

func NewService(
	channels *storage.Channels,
	authSessions *storage.AuthSessions,
	captchas *storage.Captchas,
	rates *storage.Rates,
	monitorLogs *storage.MonitorLogs,
	cipher *crypto.Cipher,
) *Service {
	return &Service{
		Channels:     channels,
		AuthSessions: authSessions,
		Captchas:     captchas,
		Rates:        rates,
		MonitorLogs:  monitorLogs,
		Cipher:       cipher,
	}
}

func (s *Service) UpdateProxyConfig(cfg config.ProxyConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.proxyConfig = cfg
}

func (s *Service) UpdateUpstreamConfig(cfg config.UpstreamConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upstream = cfg.WithDefaults()
}

func (s *Service) proxyURL() (string, error) {
	s.mu.RLock()
	cfg := s.proxyConfig
	s.mu.RUnlock()
	return cfg.ActiveURL()
}

func (s *Service) upstreamConfig() config.UpstreamConfig {
	s.mu.RLock()
	cfg := s.upstream
	s.mu.RUnlock()
	return cfg.WithDefaults()
}

func applyProxy(conn connector.Connector, resolved *connector.Channel) {
	if resolved == nil || strings.TrimSpace(resolved.ProxyURL) == "" {
		return
	}
	if setter, ok := conn.(connector.ProxySetter); ok {
		setter.SetProxy(resolved.ProxyURL)
	}
}

func (s *Service) ApplyProxy(conn connector.Connector, resolved *connector.Channel) {
	applyProxy(conn, resolved)
}

func applyHTTPConfig(conn any, cfg config.UpstreamConfig) {
	if setter, ok := conn.(connector.HTTPConfigSetter); ok {
		cfg = cfg.WithDefaults()
		setter.SetHTTPConfig(connector.HTTPConfig{
			Timeout:   time.Duration(cfg.TimeoutSeconds) * time.Second,
			UserAgent: cfg.UserAgent,
		})
	}
}

func (s *Service) applyHTTPConfig(conn any) {
	applyHTTPConfig(conn, s.upstreamConfig())
}

func (s *Service) ApplyHTTPConfig(conn any) {
	s.applyHTTPConfig(conn)
}

// NewAPITokenCredential token / API Key 模式下 NewAPI 的凭据 JSON 结构。
//
// 三种鉴权方式三选一：
//   - Cookie：浏览器 DevTools 里拷出来的整条 Cookie 头（典型形如 session=xxxxx; ...）
//   - AccessToken：NewAPI「个人设置 / 生成的系统访问令牌」即 user.access_token（32 位字符串）
//   - APIKey：NewAPI 网关令牌 sk-...（免登录、0 会话、无需 UserID）
//
// UserID：Cookie 与系统访问令牌模式下作为 New-Api-User 请求头必填；纯 APIKey 模式下可选。
type NewAPITokenCredential struct {
	Cookie      string `json:"cookie,omitempty"`
	AccessToken string `json:"access_token,omitempty"`
	APIKey      string `json:"api_key,omitempty"`
	UserID      string `json:"user_id,omitempty"`
}

// Sub2APITokenCredential token / API Key 模式下 Sub2API 的凭据。
// 支持 AccessToken（JWT）或 APIKey（sk-... 网关令牌）二选一。
type Sub2APITokenCredential struct {
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	APIKey       string `json:"api_key,omitempty"`
}

// ThirdPartyMediaTokenCredential 第三方媒体开放 API 密钥。
type ThirdPartyMediaTokenCredential struct {
	APIKey string `json:"api_key,omitempty"`
}

// OllamaTokenCredential Ollama Cloud 官方 API Key（Authorization: Bearer）。
type OllamaTokenCredential struct {
	APIKey string `json:"api_key,omitempty"`
}

// APICompatTokenCredential 通用标准协议渠道凭据（支持 OpenAI / Anthropic / Gemini 模型目录 + 可选自定义 JSON 余额接口）。
type APICompatTokenCredential struct {
	APIKey            string `json:"api_key,omitempty"`
	Protocol          string `json:"protocol,omitempty"`
	ModelsPath        string `json:"models_path,omitempty"`
	BalancePath       string `json:"balance_path,omitempty"`
	BalanceMethod     string `json:"balance_method,omitempty"`
	BalanceJSONPath   string `json:"balance_json_path,omitempty"`
	BalanceAuthHeader string `json:"balance_auth_header,omitempty"`
	BalanceCookie     string `json:"balance_cookie,omitempty"`
	BalanceBody       string `json:"balance_body,omitempty"`
}

// ThirdPartyRelayTokenCredential 第三方中转 Open API 凭据：
//   - APIKey（必填，sk-...）：查询余额、消费明细、模型目录与完整定价
//   - ManagementKey（选填，sk-mgmt-...）：管理 /v1/keys 列表、创建、修改与删除
type ThirdPartyRelayTokenCredential struct {
	APIKey        string `json:"api_key,omitempty"`
	ManagementKey string `json:"management_key,omitempty"`
}

// CreateInput 新建渠道使用的明文输入。
//
// CredentialMode 决定字段语义：
//   - password: Password 必填；Username 为登录账号
//   - token:    TokenCredential 必填（已序列化为 JSON 字符串）；Username 仅作展示备注
type CreateInput struct {
	AssignedKeyIDs         []int64
	InstanceID             string
	Name                   string
	Type                   storage.ChannelType
	SiteURL                string
	ExternalRechargeURL    string
	UsageStatsPath         string
	URLAliases             []string
	Username               string
	SortOrder              int
	Password               string
	CredentialMode         storage.CredentialMode
	TokenCredential        string // JSON：password 模式时为空
	LoginExtraParams       string
	TurnstileEnabled       bool
	IgnoreAnnouncements    bool
	SubscriptionEnabled    bool
	ProxyEnabled           bool
	CaptchaConfigID        *uint
	BalanceThreshold       float64
	RechargeMultiplier     *float64
	RechargeMultiplierMode string
	DiscountRate           *float64
	QuotaCNYRate           *float64
	NonBeijingDayReset     bool
	MonitorEnabled         bool
	// ReuseCredentialChannelID is used only by the unsaved login dry-run.
	// A blank draft credential may reuse the saved encrypted credential after
	// the channel type and credential mode have been verified.
	ReuseCredentialChannelID uint
}

func (s *Service) Create(in CreateInput) (*storage.Channel, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: 渠道名称不能为空", ErrInvalidInput)
	}
	if existing, err := s.Channels.ForInstance(in.InstanceID).FindByName(name); err != nil {
		return nil, err
	} else if existing != nil {
		return nil, duplicateChannelNameError(name, existing)
	}

	mode := in.CredentialMode
	if mode == "" {
		mode = storage.CredentialModePassword
	}
	rawCred, err := selectRawCredential(mode, in.Password, in.TokenCredential)
	if err != nil {
		return nil, err
	}
	if err := validateCredential(in.Type, mode, rawCred); err != nil {
		return nil, err
	}
	loginExtraParams, err := normalizeLoginExtraParams(in.LoginExtraParams)
	if err != nil {
		return nil, err
	}
	usageStatsPath, err := normalizeUsageStatsPath(in.Type, in.UsageStatsPath)
	if err != nil {
		return nil, err
	}
	externalRechargeURL, err := normalizeExternalRechargeURL(in.ExternalRechargeURL)
	if err != nil {
		return nil, err
	}
	discountRate, err := normalizeCreateDiscountRate(in.DiscountRate)
	if err != nil {
		return nil, err
	}
	quotaCNYRate, err := normalizeCreateQuotaCNYRate(in.QuotaCNYRate)
	if err != nil {
		return nil, err
	}

	enc, err := s.Cipher.Encrypt(rawCred)
	if err != nil {
		return nil, fmt.Errorf("encrypt credential: %w", err)
	}
	c := &storage.Channel{
		InstanceID:             in.InstanceID,
		AssignedKeyIDs:         in.AssignedKeyIDs,
		Name:                   name,
		Type:                   in.Type,
		SiteURL:                in.SiteURL,
		ExternalRechargeURL:    externalRechargeURL,
		UsageStatsPath:         usageStatsPath,
		URLAliasesJSON:         storage.EncodeChannelURLAliases(in.URLAliases),
		Username:               in.Username,
		SortOrder:              normalizeSortOrder(in.SortOrder),
		PasswordCipher:         enc,
		CredentialMode:         mode,
		LoginExtraParams:       loginExtraParams,
		TurnstileEnabled:       in.TurnstileEnabled && mode == storage.CredentialModePassword, // token 模式不需要打码
		IgnoreAnnouncements:    in.IgnoreAnnouncements,
		SubscriptionEnabled:    in.SubscriptionEnabled,
		ProxyEnabled:           in.ProxyEnabled,
		CaptchaConfigID:        in.CaptchaConfigID,
		BalanceThreshold:       in.BalanceThreshold,
		RechargeMultiplier:     normalizeRechargeMultiplier(in.RechargeMultiplier),
		RechargeMultiplierMode: connector.NormalizeRechargeMultiplierMode(in.RechargeMultiplierMode),
		DiscountRate:           discountRate,
		QuotaCNYRate:           quotaCNYRate,
		NonBeijingDayReset:     in.NonBeijingDayReset,
		MonitorEnabled:         in.MonitorEnabled,
	}
	if mode == storage.CredentialModeToken {
		// token 模式不依赖打码 provider
		c.CaptchaConfigID = nil
	}
	if err := s.saveAssignment(c); err != nil {
		if isDuplicateChannelNameError(err) {
			return nil, fmt.Errorf("%w: 渠道名称 %q 已存在，请直接编辑现有渠道或换一个名称", ErrDuplicateName, name)
		}
		return nil, err
	}
	return c, nil
}

// UpdateInput 编辑渠道的可选字段。Password / TokenCredential 为空表示不修改凭据。
type UpdateInput struct {
	AssignedKeyIDs         *[]int64
	Name                   *string
	Type                   *storage.ChannelType
	SiteURL                *string
	ExternalRechargeURL    *string
	UsageStatsPath         *string
	URLAliases             *[]string
	Username               *string
	SortOrder              *int
	Password               *string
	CredentialMode         *storage.CredentialMode
	TokenCredential        *string // JSON
	LoginExtraParams       *string
	TurnstileEnabled       *bool
	IgnoreAnnouncements    *bool
	SubscriptionEnabled    *bool
	ProxyEnabled           *bool
	CaptchaConfigID        *uint
	BalanceThreshold       *float64
	RechargeMultiplier     *float64
	RechargeMultiplierMode *string
	DiscountRate           *float64
	QuotaCNYRate           *float64
	NonBeijingDayReset     *bool
	MonitorEnabled         *bool
}

func (s *Service) Update(id uint, in UpdateInput) (*storage.Channel, error) {
	c, err := s.Channels.FindByID(id)
	if err != nil {
		return nil, err
	}
	finalType := c.Type
	if in.Type != nil {
		finalType = *in.Type
	}
	switch finalType {
	case storage.ChannelTypeNewAPI, storage.ChannelTypeSub2API, storage.ChannelTypeThirdPartyMedia, storage.ChannelTypeOllama, storage.ChannelTypeAPICompat, storage.ChannelTypeThirdPartyRelay:
	default:
		return nil, fmt.Errorf("unknown channel type: %s", finalType)
	}
	typeChanged := finalType != c.Type
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: 渠道名称不能为空", ErrInvalidInput)
		}
		if existing, err := s.Channels.ForInstance(c.InstanceID).FindByName(name); err != nil {
			return nil, err
		} else if existing != nil && existing.ID != id {
			return nil, duplicateChannelNameError(name, existing)
		}
		c.Name = name
	}
	siteURLChanged := false
	if in.SiteURL != nil {
		if *in.SiteURL != c.SiteURL {
			siteURLChanged = true
		}
		c.SiteURL = *in.SiteURL
	}
	if in.ExternalRechargeURL != nil {
		externalRechargeURL, err := normalizeExternalRechargeURL(*in.ExternalRechargeURL)
		if err != nil {
			return nil, err
		}
		c.ExternalRechargeURL = externalRechargeURL
	}
	if in.UsageStatsPath != nil {
		usageStatsPath, err := normalizeUsageStatsPath(finalType, *in.UsageStatsPath)
		if err != nil {
			return nil, err
		}
		c.UsageStatsPath = usageStatsPath
	}
	if in.URLAliases != nil {
		c.URLAliasesJSON = storage.EncodeChannelURLAliases(*in.URLAliases)
	}
	if in.Username != nil {
		c.Username = *in.Username
	}
	if in.SortOrder != nil {
		c.SortOrder = normalizeSortOrder(*in.SortOrder)
	}

	// 决定本次更新后的最终凭据模式。
	finalMode := c.CredentialMode
	if in.CredentialMode != nil && *in.CredentialMode != "" {
		finalMode = *in.CredentialMode
	}
	if finalMode == "" {
		finalMode = storage.CredentialModePassword
	}

	// 切换平台或凭据模式时，旧凭据结构不能复用。
	modeChanged := finalMode != c.CredentialMode

	var rawCred string
	switch finalMode {
	case storage.CredentialModePassword:
		if in.Password != nil && *in.Password != "" {
			rawCred = *in.Password
		} else if modeChanged || typeChanged {
			return nil, errors.New("切换平台或账号密码模式时必须填写密码")
		}
	case storage.CredentialModeToken:
		if in.TokenCredential != nil && *in.TokenCredential != "" {
			rawCred = *in.TokenCredential
		} else if modeChanged || typeChanged {
			return nil, errors.New("切换平台或 token 模式时必须填写凭据")
		}
	default:
		return nil, fmt.Errorf("unknown credential mode: %s", finalMode)
	}

	credentialChanged := rawCred != ""
	if credentialChanged {
		// Preserve stored API key on partial api_compat edits (e.g. changing protocol or balance_path
		// without re-pasting the secret).
		if finalType == storage.ChannelTypeAPICompat && finalMode == storage.CredentialModeToken && !typeChanged && !modeChanged && c.PasswordCipher != "" {
			var incoming APICompatTokenCredential
			if err := json.Unmarshal([]byte(rawCred), &incoming); err == nil && strings.TrimSpace(incoming.APIKey) == "" {
				if existingPlain, decErr := s.Cipher.Decrypt(c.PasswordCipher); decErr == nil {
					var existing APICompatTokenCredential
					if json.Unmarshal([]byte(existingPlain), &existing) == nil && strings.TrimSpace(existing.APIKey) != "" {
						incoming.APIKey = existing.APIKey
						if mergedRaw, mErr := json.Marshal(incoming); mErr == nil {
							rawCred = string(mergedRaw)
						}
					}
				}
			}
		}
		if err := validateCredential(finalType, finalMode, rawCred); err != nil {
			return nil, err
		}
		enc, err := s.Cipher.Encrypt(rawCred)
		if err != nil {
			return nil, fmt.Errorf("encrypt credential: %w", err)
		}
		c.PasswordCipher = enc
		c.CredentialMode = finalMode
		// 凭据或模式变了，强制下次重新构造 session
		_ = s.AuthSessions.Delete(c.ID)
		s.invalidateSessionAttempt(c.ID)
		c.LoginFailCount = 0
		c.LoginFailureKind = ""
		c.LoginRetryAt = nil
		c.LoginBackoffFp = ""
	} else if modeChanged || typeChanged {
		// 理论上面已挡住，这里兜底
		return nil, errors.New("平台或凭据模式变更必须同时提供新凭据")
	}
	c.Type = finalType
	if typeChanged {
		// 采集聚合字段属于旧连接器，切换后必须等待新连接器重新采集。
		c.LastBalance = nil
		c.LastBalanceAt = nil
		c.LastBalanceDetail = ""
		c.TodayCost = nil
		c.TotalCost = nil
		c.LastError = ""
		if finalType != storage.ChannelTypeNewAPI {
			c.UsageStatsPath = ""
		}
	}
	if in.LoginExtraParams != nil {
		loginExtraParams, err := normalizeLoginExtraParams(*in.LoginExtraParams)
		if err != nil {
			return nil, err
		}
		if loginExtraParams != c.LoginExtraParams {
			c.LoginExtraParams = loginExtraParams
			_ = s.AuthSessions.Delete(c.ID)
			s.invalidateSessionAttempt(c.ID)
		}
	}

	if in.TurnstileEnabled != nil {
		c.TurnstileEnabled = *in.TurnstileEnabled && finalMode == storage.CredentialModePassword
	}
	if in.IgnoreAnnouncements != nil {
		c.IgnoreAnnouncements = *in.IgnoreAnnouncements
	}
	if in.SubscriptionEnabled != nil {
		c.SubscriptionEnabled = finalType == storage.ChannelTypeSub2API && *in.SubscriptionEnabled
	} else if finalType != storage.ChannelTypeSub2API {
		c.SubscriptionEnabled = false
	}
	if in.ProxyEnabled != nil {
		c.ProxyEnabled = *in.ProxyEnabled
	}
	if in.CaptchaConfigID != nil {
		if finalMode == storage.CredentialModePassword {
			c.CaptchaConfigID = in.CaptchaConfigID
		} else {
			c.CaptchaConfigID = nil
		}
	} else if finalMode == storage.CredentialModeToken {
		// token 模式强制清空打码绑定
		c.CaptchaConfigID = nil
	}
	if in.BalanceThreshold != nil {
		c.BalanceThreshold = *in.BalanceThreshold
	}
	if in.RechargeMultiplier != nil {
		c.RechargeMultiplier = normalizeRechargeMultiplier(in.RechargeMultiplier)
	}
	if in.RechargeMultiplierMode != nil {
		c.RechargeMultiplierMode = connector.NormalizeRechargeMultiplierMode(*in.RechargeMultiplierMode)
	}
	if in.DiscountRate != nil {
		discountRate, err := normalizeDiscountRateValue(*in.DiscountRate)
		if err != nil {
			return nil, err
		}
		c.DiscountRate = discountRate
	}
	if in.QuotaCNYRate != nil {
		quotaCNYRate, err := normalizeUpdateQuotaCNYRate(*in.QuotaCNYRate)
		if err != nil {
			return nil, err
		}
		c.QuotaCNYRate = quotaCNYRate
	}
	if in.NonBeijingDayReset != nil {
		c.NonBeijingDayReset = *in.NonBeijingDayReset
	}
	if in.MonitorEnabled != nil {
		c.MonitorEnabled = *in.MonitorEnabled
	}
	if in.AssignedKeyIDs != nil {
		c.AssignedKeyIDs = *in.AssignedKeyIDs
	}
	if err := s.saveAssignment(c); err != nil {
		if isDuplicateChannelNameError(err) {
			return nil, fmt.Errorf("%w: 渠道名称 %q 已存在，请换一个名称", ErrDuplicateName, c.Name)
		}
		return nil, err
	}
	if typeChanged {
		_ = s.Channels.ResetChannelTelemetry(c.ID)
	}
	if credentialChanged || siteURLChanged {
		_ = s.AuthSessions.Delete(c.ID)
		s.invalidateSessionAttempt(c.ID)
		_ = s.Channels.ClearLoginBackoff(c.ID)
	}
	return c, nil
}

func duplicateChannelNameError(name string, existing *storage.Channel) error {
	if existing == nil {
		return fmt.Errorf("%w: 渠道名称 %q 已存在", ErrDuplicateName, name)
	}
	if existing.ArchivedAt != nil {
		return fmt.Errorf("%w: 渠道名称 %q 已被归档渠道 #%d 占用，请先恢复或重命名该渠道", ErrDuplicateName, name, existing.ID)
	}
	return fmt.Errorf("%w: 渠道名称 %q 已存在（渠道 #%d），请直接编辑现有渠道或换一个名称", ErrDuplicateName, name, existing.ID)
}

func isDuplicateChannelNameError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "idx_channels_name") || (strings.Contains(msg, "SQLSTATE 23505") && strings.Contains(msg, "channels"))
}

func normalizeRechargeMultiplier(v *float64) *float64 {
	if v == nil || *v <= 0 {
		return nil
	}
	return v
}

func normalizeCreateDiscountRate(v *float64) (float64, error) {
	if v == nil {
		return 1, nil
	}
	return normalizeDiscountRateValue(*v)
}

func normalizeDiscountRateValue(v float64) (float64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0.01 || v > 2.0 {
		return 0, fmt.Errorf("%w: discount_rate must be between 0.01 and 2.0", ErrInvalidInput)
	}
	return v, nil
}

func normalizeCreateQuotaCNYRate(v *float64) (*float64, error) {
	if v == nil || *v == 0 {
		return nil, nil
	}
	return normalizeUpdateQuotaCNYRate(*v)
}

func normalizeUpdateQuotaCNYRate(v float64) (*float64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 || (v > 0 && v < 0.001) {
		return nil, fmt.Errorf("%w: quota_cny_rate must be between 0.001 and 100 (or 0 to reset)", ErrInvalidInput)
	}
	if v == 0 {
		return nil, nil
	}
	rounded := math.Round(v*1_000_000) / 1_000_000
	return &rounded, nil
}

func normalizeExternalRechargeURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("%w: 外部充值地址必须是有效的 http(s):// 链接", ErrInvalidInput)
	}
	return value, nil
}

func normalizeUsageStatsPath(channelType storage.ChannelType, raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if channelType != storage.ChannelTypeNewAPI {
		return "", errors.New("usage_stats_path is only supported for NewAPI channels")
	}
	if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.ContainsAny(value, "?#") {
		return "", errors.New("usage_stats_path must be a relative path beginning with /")
	}
	return value, nil
}

func normalizeSortOrder(v int) int {
	if v == 0 {
		return 1
	}
	return v
}

func normalizeLoginExtraParams(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return "", fmt.Errorf("解析附加表单参数 JSON 失败：%w", err)
	}
	if obj == nil {
		return "", errors.New("附加表单参数必须是 JSON 对象")
	}
	return raw, nil
}

func parseLoginExtraParams(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return nil, fmt.Errorf("解析附加表单参数 JSON 失败：%w", err)
	}
	if obj == nil {
		return nil, errors.New("附加表单参数必须是 JSON 对象")
	}
	return obj, nil
}

// selectRawCredential 在 Create 时根据 mode 决定要落库的明文凭据字符串。
func selectRawCredential(mode storage.CredentialMode, password, tokenCredential string) (string, error) {
	switch mode {
	case storage.CredentialModePassword:
		if password == "" {
			return "", errors.New("账号密码模式下密码不能为空")
		}
		return password, nil
	case storage.CredentialModeToken:
		if tokenCredential == "" {
			return "", errors.New("token 模式下必须提供凭据")
		}
		return tokenCredential, nil
	default:
		return "", fmt.Errorf("unknown credential mode: %s", mode)
	}
}

func (s *Service) resolveTestCredential(in CreateInput, mode storage.CredentialMode) (string, error) {
	raw, err := selectRawCredential(mode, in.Password, in.TokenCredential)
	if in.ReuseCredentialChannelID == 0 {
		return raw, err
	}
	if s == nil || s.Channels == nil || s.Cipher == nil {
		return "", errors.New("cannot reuse saved credential: channel service is not configured")
	}
	saved, findErr := s.Channels.ForInstance(in.InstanceID).FindByID(in.ReuseCredentialChannelID)
	if findErr != nil {
		return "", fmt.Errorf("load saved channel credential: %w", findErr)
	}
	if saved.Type != in.Type {
		return "", errors.New("channel type changed; provide a new credential before testing")
	}
	if err == nil {
		return raw, nil
	}
	savedMode := saved.CredentialMode
	if savedMode == "" {
		savedMode = storage.CredentialModePassword
	}
	if savedMode != mode {
		return "", errors.New("credential mode changed; provide a new credential before testing")
	}

	raw, decryptErr := s.Cipher.Decrypt(saved.PasswordCipher)
	if decryptErr != nil {
		return "", fmt.Errorf("decrypt saved credential: %w", decryptErr)
	}
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("saved credential is empty; provide a new credential before testing")
	}
	return raw, nil
}

// validateCredential 在保存前对凭据做语法 / 必填字段校验，能尽早把无效输入挡在 connector 外。
//
// 注意：这里只做语法层校验，不做"凭据是否真的有效"的网络验证——
// 那个交给后续 TestLogin / 第一次同步去发现。
func validateCredential(channelType storage.ChannelType, mode storage.CredentialMode, raw string) error {
	if mode != storage.CredentialModeToken {
		if channelType == storage.ChannelTypeThirdPartyMedia || channelType == storage.ChannelTypeOllama || channelType == storage.ChannelTypeAPICompat || channelType == storage.ChannelTypeThirdPartyRelay {
			return errors.New("该渠道类型仅支持 API Key 免登录模式")
		}
		return nil
	}
	switch channelType {
	case storage.ChannelTypeNewAPI:
		var cred NewAPITokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return fmt.Errorf("解析 NewAPI 凭据 JSON 失败：%w", err)
		}
		cookie := strings.TrimSpace(cred.Cookie)
		accessToken := strings.TrimSpace(cred.AccessToken)
		apiKey := strings.TrimSpace(cred.APIKey)
		provided := 0
		if cookie != "" {
			provided++
		}
		if accessToken != "" {
			provided++
		}
		if apiKey != "" {
			provided++
		}
		if provided == 0 {
			return errors.New("NewAPI 免登录模式需要 API Key、Cookie 或系统访问令牌（三选一）")
		}
		if provided > 1 {
			return errors.New("NewAPI 免登录模式 API Key、Cookie 与系统访问令牌只能三选一")
		}
		if apiKey == "" && strings.TrimSpace(cred.UserID) == "" {
			return errors.New("NewAPI Cookie / 系统访问令牌模式需要 User ID（在 NewAPI 个人设置页查看）")
		}
	case storage.ChannelTypeSub2API:
		var cred Sub2APITokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return fmt.Errorf("解析 Sub2API 凭据 JSON 失败：%w", err)
		}
		if strings.TrimSpace(cred.AccessToken) == "" && strings.TrimSpace(cred.APIKey) == "" {
			return errors.New("Sub2API 免登录模式需要 API Key 或 access_token")
		}
		if strings.TrimSpace(cred.AccessToken) != "" && strings.TrimSpace(cred.APIKey) != "" {
			return errors.New("Sub2API 免登录模式 API Key 与 access_token 只能二选一")
		}
	case storage.ChannelTypeThirdPartyMedia:
		var cred ThirdPartyMediaTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return fmt.Errorf("解析第三方媒体凭据 JSON 失败：%w", err)
		}
		if strings.TrimSpace(cred.APIKey) == "" {
			return errors.New("第三方媒体免登录模式需要开放 API Key")
		}
	case storage.ChannelTypeOllama:
		var cred OllamaTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return fmt.Errorf("解析 Ollama Cloud 凭据 JSON 失败：%w", err)
		}
		if strings.TrimSpace(cred.APIKey) == "" {
			return errors.New("Ollama Cloud 免登录模式需要官方 API Key")
		}
	case storage.ChannelTypeAPICompat:
		var cred APICompatTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return fmt.Errorf("解析通用协议凭据 JSON 失败：%w", err)
		}
		if strings.TrimSpace(cred.APIKey) == "" {
			return errors.New("通用协议模式需要 API Key")
		}
		proto := strings.ToLower(strings.TrimSpace(cred.Protocol))
		switch proto {
		case "", "auto", "openai", "anthropic", "claude", "gemini", "google":
		default:
			return fmt.Errorf("不支持的协议类型：%s（支持 auto / openai / anthropic / gemini）", cred.Protocol)
		}
		if mp := strings.TrimSpace(cred.ModelsPath); mp != "" {
			if !strings.HasPrefix(mp, "/") || strings.Contains(mp, "://") || strings.ContainsAny(mp, " \t\r\n") {
				return errors.New("自定义模型目录路径必须以 / 开头且不能包含空白字符")
			}
		}
		if bp := strings.TrimSpace(cred.BalancePath); bp != "" {
			if strings.ContainsAny(bp, " \t\r\n") {
				return errors.New("自定义余额接口路径不能包含空白字符")
			}
			if !strings.HasPrefix(bp, "/") && !strings.HasPrefix(bp, "http://") && !strings.HasPrefix(bp, "https://") {
				return errors.New("自定义余额接口需以 / 开头，或填写完整 http(s):// 地址")
			}
			if strings.TrimSpace(cred.BalanceJSONPath) == "" {
				return errors.New("填写自定义余额接口时，必须同时指定余额 JSON 字段路径（例如 data.balance）")
			}
			method := strings.ToUpper(strings.TrimSpace(cred.BalanceMethod))
			if method != "" && method != "GET" && method != "POST" {
				return errors.New("自定义余额接口请求方法仅支持 GET 或 POST")
			}
			if strings.ContainsAny(cred.BalanceAuthHeader, "\r\n") || strings.ContainsAny(cred.BalanceCookie, "\r\n") {
				return errors.New("认证头或 Cookie 不能包含换行符")
			}
		}
	case storage.ChannelTypeThirdPartyRelay:
		var cred ThirdPartyRelayTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return fmt.Errorf("解析第三方中转凭据 JSON 失败：%w", err)
		}
		if strings.TrimSpace(cred.APIKey) == "" {
			return errors.New("第三方中转免登录模式需要 API Key（sk-...）")
		}
	default:
		return fmt.Errorf("unknown channel type: %s", channelType)
	}
	return nil
}

// DetectTokenKind returns a non-secret label ("api_key", "access_token", "cookie")
// describing the saved token credential for safe UI pre-selection.
func (s *Service) DetectTokenKind(c *storage.Channel) string {
	if s == nil || s.Cipher == nil || c == nil || c.CredentialMode != storage.CredentialModeToken || c.PasswordCipher == "" {
		return ""
	}
	raw, err := s.Cipher.Decrypt(c.PasswordCipher)
	if err != nil {
		return ""
	}
	switch c.Type {
	case storage.ChannelTypeNewAPI:
		var cred NewAPITokenCredential
		if json.Unmarshal([]byte(raw), &cred) != nil {
			return ""
		}
		if strings.TrimSpace(cred.APIKey) != "" {
			return "api_key"
		}
		if strings.TrimSpace(cred.AccessToken) != "" {
			return "access_token"
		}
		if strings.TrimSpace(cred.Cookie) != "" {
			return "cookie"
		}
	case storage.ChannelTypeSub2API:
		var cred Sub2APITokenCredential
		if json.Unmarshal([]byte(raw), &cred) != nil {
			return ""
		}
		if strings.TrimSpace(cred.APIKey) != "" {
			return "api_key"
		}
		if strings.TrimSpace(cred.AccessToken) != "" {
			return "access_token"
		}
	case storage.ChannelTypeThirdPartyMedia:
		var cred ThirdPartyMediaTokenCredential
		if json.Unmarshal([]byte(raw), &cred) != nil {
			return ""
		}
		if strings.TrimSpace(cred.APIKey) != "" {
			return "api_key"
		}
	case storage.ChannelTypeOllama:
		var cred OllamaTokenCredential
		if json.Unmarshal([]byte(raw), &cred) != nil {
			return ""
		}
		if strings.TrimSpace(cred.APIKey) != "" {
			return "api_key"
		}
	case storage.ChannelTypeAPICompat:
		var cred APICompatTokenCredential
		if json.Unmarshal([]byte(raw), &cred) != nil {
			return ""
		}
		if strings.TrimSpace(cred.APIKey) != "" {
			return "api_key"
		}
	case storage.ChannelTypeThirdPartyRelay:
		var cred ThirdPartyRelayTokenCredential
		if json.Unmarshal([]byte(raw), &cred) != nil {
			return ""
		}
		if strings.TrimSpace(cred.APIKey) != "" {
			return "api_key"
		}
	}
	return ""
}

func (s *Service) Delete(id uint) error {
	_ = s.AuthSessions.Delete(id)
	s.invalidateSessionAttempt(id)
	return s.Channels.Delete(id)
}

// ClearLoginInfo 清空渠道当前保存的登录信息。
//
// password 模式：只删除登录后缓存的 AuthSession（access_token / refresh_token / cookie / csrf）。
// token 模式：同时清空用户直接保存的 token/cookie JSON，避免继续复用旧凭据。
func (s *Service) ClearLoginInfo(id uint) (*storage.Channel, error) {
	c, err := s.Channels.FindByID(id)
	if err != nil {
		return nil, err
	}
	if err := s.AuthSessions.Delete(c.ID); err != nil {
		return nil, err
	}
	s.invalidateSessionAttempt(c.ID)
	c.LoginFailCount = 0
	c.LoginFailureKind = ""
	c.LoginRetryAt = nil
	c.LoginBackoffFp = ""
	if c.CredentialMode == storage.CredentialModeToken {
		c.PasswordCipher = ""
		if err := s.Channels.UpdatePasswordCipher(c.ID, ""); err != nil {
			return nil, err
		}
	}
	c.LastError = ""
	if err := s.Channels.ClearLoginBackoff(c.ID); err != nil {
		return nil, err
	}
	if err := s.Channels.SetLastError(c.ID, ""); err != nil {
		return nil, err
	}
	return c, nil
}

// Resolve 把存储层的加密渠道解密成 connector 可用的 Channel。
//
// 注意：这一步**不**求解 Turnstile —— 打码只在真正要登录时做（见 prepareTurnstile），
// 复用现有 session 的路径无需任何打码消耗。
//
// token 模式下 connector.Channel.Password 留空——connector 永远不会读到它。
func (s *Service) Resolve(ctx context.Context, c *storage.Channel) (*connector.Channel, error) {
	_ = ctx
	raw, err := s.Cipher.Decrypt(c.PasswordCipher)
	if err != nil {
		return nil, fmt.Errorf("decrypt credential: %w", err)
	}
	resolved := &connector.Channel{
		ID:                     c.ID,
		Name:                   c.Name,
		Type:                   connector.ChannelType(c.Type),
		SiteURL:                c.SiteURL,
		UsageStatsPath:         c.UsageStatsPath,
		Username:               c.Username,
		LoginExtraParams:       nil,
		TurnstileEnabled:       c.TurnstileEnabled,
		RechargeMultiplier:     c.RechargeMultiplier,
		RechargeMultiplierMode: connector.NormalizeRechargeMultiplierMode(c.RechargeMultiplierMode),
	}
	loginExtraParams, err := parseLoginExtraParams(c.LoginExtraParams)
	if err != nil {
		return nil, err
	}
	resolved.LoginExtraParams = loginExtraParams
	if c.ProxyEnabled {
		proxyURL, err := s.proxyURL()
		if err != nil {
			return nil, err
		}
		resolved.ProxyURL = proxyURL
	}
	if c.CredentialMode == storage.CredentialModeToken {
		// token 模式：raw 是 JSON，Password 留空避免被 connector 误用
		resolved.Password = ""
	} else {
		resolved.Password = raw
	}
	return resolved, nil
}

// buildSessionFromToken 在 token 模式下，把用户提供的凭据 JSON 解析成 AuthSession。
// 不发任何 HTTP 请求——失效检测留给 connector.CheckAuth + 后续 GetBalance / GetRates。
func (s *Service) buildSessionFromToken(c *storage.Channel) (*connector.AuthSession, error) {
	raw, err := s.Cipher.Decrypt(c.PasswordCipher)
	if err != nil {
		return nil, fmt.Errorf("decrypt credential: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("登录信息已清空，请重新编辑渠道填写凭据")
	}
	switch c.Type {
	case storage.ChannelTypeNewAPI:
		var cred NewAPITokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return nil, fmt.Errorf("parse newapi token credential: %w", err)
		}
		return &connector.AuthSession{
			UserID:      cred.UserID,
			Cookie:      cred.Cookie,
			AccessToken: cred.AccessToken,
			APIKey:      strings.TrimSpace(cred.APIKey),
			ExpiresAt:   time.Now().Add(tokenSessionTTL),
		}, nil
	case storage.ChannelTypeSub2API:
		var cred Sub2APITokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return nil, fmt.Errorf("parse sub2api token credential: %w", err)
		}
		return &connector.AuthSession{
			AccessToken:  strings.TrimSpace(cred.AccessToken),
			RefreshToken: strings.TrimSpace(cred.RefreshToken),
			APIKey:       strings.TrimSpace(cred.APIKey),
			ExpiresAt:    time.Now().Add(tokenSessionTTL),
		}, nil
	case storage.ChannelTypeThirdPartyMedia:
		var cred ThirdPartyMediaTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return nil, fmt.Errorf("parse third_party_media token credential: %w", err)
		}
		return &connector.AuthSession{
			APIKey:    strings.TrimSpace(cred.APIKey),
			ExpiresAt: time.Now().Add(tokenSessionTTL),
		}, nil
	case storage.ChannelTypeOllama:
		var cred OllamaTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return nil, fmt.Errorf("parse ollama token credential: %w", err)
		}
		return &connector.AuthSession{
			APIKey:    strings.TrimSpace(cred.APIKey),
			ExpiresAt: time.Now().Add(tokenSessionTTL),
		}, nil
	case storage.ChannelTypeAPICompat:
		var cred APICompatTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return nil, fmt.Errorf("parse api_compat token credential: %w", err)
		}
		return &connector.AuthSession{
			APIKey:            strings.TrimSpace(cred.APIKey),
			Protocol:          strings.TrimSpace(cred.Protocol),
			ModelsPath:        strings.TrimSpace(cred.ModelsPath),
			BalancePath:       strings.TrimSpace(cred.BalancePath),
			BalanceMethod:     strings.TrimSpace(cred.BalanceMethod),
			BalanceJSONPath:   strings.TrimSpace(cred.BalanceJSONPath),
			BalanceAuthHeader: strings.TrimSpace(cred.BalanceAuthHeader),
			BalanceCookie:     strings.TrimSpace(cred.BalanceCookie),
			BalanceBody:       strings.TrimSpace(cred.BalanceBody),
			ExpiresAt:         time.Now().Add(tokenSessionTTL),
		}, nil
	case storage.ChannelTypeThirdPartyRelay:
		var cred ThirdPartyRelayTokenCredential
		if err := json.Unmarshal([]byte(raw), &cred); err != nil {
			return nil, fmt.Errorf("parse third_party_relay token credential: %w", err)
		}
		return &connector.AuthSession{
			APIKey:      strings.TrimSpace(cred.APIKey),
			AccessToken: strings.TrimSpace(cred.ManagementKey),
			ExpiresAt:   time.Now().Add(tokenSessionTTL),
		}, nil
	default:
		return nil, fmt.Errorf("unknown channel type: %s", c.Type)
	}
}

// prepareTurnstile 在调用 conn.Login 之前求解 Turnstile token。
// 没启用 turnstile 或者上游 site 公开接口说"未开启 Turnstile"时是空操作。
func (s *Service) prepareTurnstile(
	ctx context.Context,
	c *storage.Channel,
	resolved *connector.Channel,
	conn connector.Connector,
) error {
	if !c.TurnstileEnabled || c.CaptchaConfigID == nil {
		return nil
	}
	progress.Start(ctx, progress.StageCaptcha, "求解 Turnstile…")
	siteKey, err := conn.GetTurnstileSiteKey(ctx, resolved)
	if err != nil {
		progress.Fail(ctx, progress.StageCaptcha, err.Error())
		return fmt.Errorf("fetch turnstile site key: %w", err)
	}
	if siteKey == "" {
		progress.OK(ctx, progress.StageCaptcha, "上游未开启 Turnstile，跳过")
		return nil
	}
	token, err := s.solveCaptcha(ctx, *c.CaptchaConfigID, siteKey, c.SiteURL)
	if err != nil {
		progress.Fail(ctx, progress.StageCaptcha, err.Error())
		return fmt.Errorf("solve captcha: %w", err)
	}
	resolved.TurnstileToken = token
	progress.OK(ctx, progress.StageCaptcha, "打码完成")
	return nil
}

func (s *Service) solveCaptcha(ctx context.Context, captchaID uint, siteKey, pageURL string) (string, error) {
	cfg, err := s.Captchas.FindByID(captchaID)
	if err != nil {
		return "", err
	}
	if !cfg.Enabled {
		return "", errors.New("captcha config disabled")
	}
	apiKey, err := s.Cipher.Decrypt(cfg.APIKeyCipher)
	if err != nil {
		return "", err
	}
	proxyURL := ""
	if cfg.ProxyEnabled {
		var proxyErr error
		proxyURL, proxyErr = s.proxyURL()
		if proxyErr != nil {
			return "", proxyErr
		}
	}
	provider, err := captcha.BuildWithProxy(cfg, apiKey, proxyURL)
	if err != nil {
		return "", err
	}
	return provider.SolveTurnstile(ctx, siteKey, pageURL)
}

// EnsureSession 优先复用未过期的 session，否则重新登录并加密回写。
//
// token 模式：
//   - 跳过 AuthSessions 表与 Login 调用
//   - 每次构造一个临时 AuthSession（基于用户提供的凭据）返回
//   - CheckAuth 用来发现 token 是否还有效；失效会在 last_error 显示
func (s *Service) EnsureSession(
	ctx context.Context,
	c *storage.Channel,
	resolved *connector.Channel,
	conn connector.Connector,
) (*connector.AuthSession, error) {
	return s.attemptSession(ctx, c, resolved, false, func() (*connector.AuthSession, error) {
		return s.ensureSession(ctx, c, resolved, conn)
	})
}

func (s *Service) ensureSession(ctx context.Context, c *storage.Channel, resolved *connector.Channel, conn connector.Connector) (*connector.AuthSession, error) {
	now := time.Now()
	if c.CredentialMode == storage.CredentialModeToken {
		progress.Start(ctx, progress.StageSession, "使用用户提供的凭据…")
		session, err := s.buildSessionFromToken(c)
		if err != nil {
			progress.Fail(ctx, progress.StageSession, err.Error())
			_ = s.Channels.SetLastError(c.ID, err.Error())
			return nil, err
		}
		if s.sessionRecentlyVerified(c.ID, session, now) {
			progress.OK(ctx, progress.StageSession, "凭据近期已验证，复用跳过登录")
			return session, nil
		}
		// 走一次 CheckAuth 确认 token/APIKey 仍有效。仅当明确鉴权失败且有 refresh_token 时尝试刷新。
		if err := conn.CheckAuth(ctx, resolved, session); err != nil {
			if !connector.IsAuthRejectedError(err) {
				progress.Fail(ctx, progress.StageSession, err.Error())
				_ = s.Channels.SetLastError(c.ID, err.Error())
				return nil, err
			}
			if refreshed, ok, refreshErr := s.refreshProvidedTokenSession(ctx, c, resolved, conn, session); refreshErr != nil {
				progress.Fail(ctx, progress.StageSession, refreshErr.Error())
				_ = s.Channels.SetLastError(c.ID, refreshErr.Error())
				return nil, refreshErr
			} else if ok {
				s.markSessionVerified(c.ID, refreshed, time.Now())
				return refreshed, nil
			}
			msg := "凭据已失效，请重新粘贴凭据：" + err.Error()
			progress.Fail(ctx, progress.StageSession, msg)
			_ = s.Channels.SetLastError(c.ID, msg)
			return nil, errors.New(msg)
		}
		s.markSessionVerified(c.ID, session, time.Now())
		_ = s.Channels.SetLastError(c.ID, "")
		progress.OK(ctx, progress.StageSession, "凭据有效，跳过登录")
		return session, nil
	}

	saved, err := s.AuthSessions.FindByChannel(c.ID)
	if err != nil {
		return nil, err
	}
	if saved != nil {
		session, err := s.decryptSession(saved)
		if err != nil {
			return nil, err
		}
		if saved.ExpiresAt != nil && time.Until(*saved.ExpiresAt) > SessionRefreshThreshold {
			if s.sessionRecentlyVerified(c.ID, session, now) {
				progress.OK(ctx, progress.StageSession, "复用最近验证通过的会话")
				return session, nil
			}
			// 轻量校验现有 session；若遇 429/5xx/超时等非认证失败，直接透传退避，严禁重登制造新会话。
			progress.Start(ctx, progress.StageSession, "校验已有会话…")
			checkErr := conn.CheckAuth(ctx, resolved, session)
			if checkErr == nil {
				s.markSessionVerified(c.ID, session, time.Now())
				progress.OK(ctx, progress.StageSession, "复用现有会话")
				return session, nil
			}
			if !connector.IsAuthRejectedError(checkErr) {
				progress.Fail(ctx, progress.StageSession, checkErr.Error())
				return nil, checkErr
			}
			progress.OK(ctx, progress.StageSession, "会话已失效，尝试刷新")
		}
		if refreshed, ok, err := s.refreshStoredSession(ctx, c, resolved, conn, session); err != nil {
			return nil, err
		} else if ok {
			s.markSessionVerified(c.ID, refreshed, time.Now())
			return refreshed, nil
		}
	}
	return s.login(ctx, c, resolved, conn)
}

func (s *Service) refreshStoredSession(
	ctx context.Context,
	c *storage.Channel,
	resolved *connector.Channel,
	conn connector.Connector,
	session *connector.AuthSession,
) (*connector.AuthSession, bool, error) {
	if strings.TrimSpace(session.RefreshToken) == "" {
		return nil, false, nil
	}
	progress.Start(ctx, progress.StageSession, "使用 refresh_token 刷新会话…")
	refreshed, err := refreshSession(ctx, resolved, conn, session)
	if err != nil {
		if errors.Is(err, connector.ErrUnsupported) || connector.IsAuthRejectedError(err) {
			progress.OK(ctx, progress.StageSession, "刷新凭据已失效，转入重新登录")
			return nil, false, nil
		}
		// 409/429/5xx/WAF/超时等非鉴权拒绝错误必须保留现有会话并交由退避控制，
		// 严禁落入密码重登白烧 Turnstile 打码额度。
		progress.Fail(ctx, progress.StageSession, err.Error())
		return nil, false, err
	}
	if err := s.persistSession(c.ID, refreshed); err != nil {
		progress.Fail(ctx, progress.StageSession, err.Error())
		return nil, false, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	progress.OK(ctx, progress.StageSession, "会话刷新成功")
	return refreshed, true, nil
}

func (s *Service) refreshProvidedTokenSession(
	ctx context.Context,
	c *storage.Channel,
	resolved *connector.Channel,
	conn connector.Connector,
	session *connector.AuthSession,
) (*connector.AuthSession, bool, error) {
	if strings.TrimSpace(session.RefreshToken) == "" {
		return nil, false, nil
	}
	progress.Start(ctx, progress.StageSession, "使用 refresh_token 刷新 token…")
	refreshed, err := refreshSession(ctx, resolved, conn, session)
	if err != nil {
		return nil, false, err
	}
	if err := conn.CheckAuth(ctx, resolved, refreshed); err != nil {
		return nil, false, fmt.Errorf("刷新后的 token 校验失败：%w", err)
	}
	if err := s.persistTokenCredential(c, refreshed); err != nil {
		return nil, false, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	progress.OK(ctx, progress.StageSession, "token 刷新成功")
	return refreshed, true, nil
}

func refreshSession(
	ctx context.Context,
	resolved *connector.Channel,
	conn connector.Connector,
	session *connector.AuthSession,
) (*connector.AuthSession, error) {
	refresher, ok := conn.(connector.SessionRefresher)
	if !ok {
		return nil, errors.New("connector does not support refresh_token")
	}
	refreshed, err := refresher.RefreshSession(ctx, resolved, session)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(refreshed.AccessToken) == "" {
		return nil, errors.New("refresh token returned empty access_token")
	}
	if strings.TrimSpace(refreshed.RefreshToken) == "" {
		refreshed.RefreshToken = session.RefreshToken
	}
	return refreshed, nil
}

func (s *Service) persistTokenCredential(c *storage.Channel, session *connector.AuthSession) error {
	switch c.Type {
	case storage.ChannelTypeSub2API:
		cred := Sub2APITokenCredential{
			AccessToken:  strings.TrimSpace(session.AccessToken),
			RefreshToken: strings.TrimSpace(session.RefreshToken),
		}
		if cred.AccessToken == "" {
			return errors.New("Sub2API token 模式需要 access_token")
		}
		raw, err := json.Marshal(cred)
		if err != nil {
			return fmt.Errorf("marshal sub2api token credential: %w", err)
		}
		enc, err := s.Cipher.Encrypt(string(raw))
		if err != nil {
			return fmt.Errorf("encrypt token credential: %w", err)
		}
		c.PasswordCipher = enc
		return s.Channels.UpdatePasswordCipher(c.ID, enc)
	default:
		return fmt.Errorf("%s token 模式不支持 refresh_token", c.Type)
	}
}

func (s *Service) login(
	ctx context.Context,
	c *storage.Channel,
	resolved *connector.Channel,
	conn connector.Connector,
) (*connector.AuthSession, error) {
	if err := s.prepareTurnstile(ctx, c, resolved, conn); err != nil {
		return nil, err
	}
	progress.Start(ctx, progress.StageLogin, "登录上游…")
	started := time.Now()
	session, err := conn.Login(ctx, resolved)
	finished := time.Now()
	_ = s.MonitorLogs.Append(&storage.MonitorLog{
		ChannelID:    c.ID,
		Job:          storage.MonitorJobLogin,
		Success:      err == nil,
		ErrorMessage: errString(err),
		StartedAt:    started,
		FinishedAt:   finished,
	})
	if err != nil {
		progress.Fail(ctx, progress.StageLogin, err.Error())
		_ = s.Channels.SetLastError(c.ID, err.Error())
		return nil, err
	}
	if err := s.persistSession(c.ID, session); err != nil {
		progress.Fail(ctx, progress.StageLogin, err.Error())
		return nil, err
	}
	s.markSessionVerified(c.ID, session, time.Now())
	_ = s.Channels.SetLastError(c.ID, "")
	progress.OK(ctx, progress.StageLogin, "登录成功")
	return session, nil
}

func (s *Service) persistSession(channelID uint, session *connector.AuthSession) error {
	acc, err := s.Cipher.Encrypt(session.AccessToken)
	if err != nil {
		return fmt.Errorf("encrypt access token: %w", err)
	}
	refresh, err := s.Cipher.Encrypt(session.RefreshToken)
	if err != nil {
		return fmt.Errorf("encrypt refresh token: %w", err)
	}
	cookie, err := s.Cipher.Encrypt(session.Cookie)
	if err != nil {
		return fmt.Errorf("encrypt cookie: %w", err)
	}
	csrf, err := s.Cipher.Encrypt(session.CSRFToken)
	if err != nil {
		return fmt.Errorf("encrypt csrf: %w", err)
	}
	now := time.Now()
	expires := session.ExpiresAt
	return s.AuthSessions.Upsert(&storage.AuthSession{
		ChannelID:          channelID,
		UserID:             session.UserID,
		AccessTokenCipher:  acc,
		RefreshTokenCipher: refresh,
		CookieCipher:       cookie,
		CSRFTokenCipher:    csrf,
		ExpiresAt:          &expires,
		LastLoginAt:        &now,
	})
}

func (s *Service) decryptSession(saved *storage.AuthSession) (*connector.AuthSession, error) {
	acc, err := s.Cipher.Decrypt(saved.AccessTokenCipher)
	if err != nil {
		return nil, fmt.Errorf("decrypt access token: %w", err)
	}
	refresh, err := s.Cipher.Decrypt(saved.RefreshTokenCipher)
	if err != nil {
		return nil, fmt.Errorf("decrypt refresh token: %w", err)
	}
	cookie, err := s.Cipher.Decrypt(saved.CookieCipher)
	if err != nil {
		return nil, fmt.Errorf("decrypt cookie: %w", err)
	}
	csrf, err := s.Cipher.Decrypt(saved.CSRFTokenCipher)
	if err != nil {
		return nil, fmt.Errorf("decrypt csrf: %w", err)
	}
	expires := time.Time{}
	if saved.ExpiresAt != nil {
		expires = *saved.ExpiresAt
	}
	return &connector.AuthSession{
		UserID:       saved.UserID,
		AccessToken:  acc,
		RefreshToken: refresh,
		Cookie:       cookie,
		CSRFToken:    csrf,
		ExpiresAt:    expires,
	}, nil
}

// TestLogin 手动测试登录：
//   - password 模式：复用 login() 的完整流程（打码 → 登录 → 持久化）
//   - token 模式：直接走 EnsureSession，等同于检查 CheckAuth 是否通过
func (s *Service) TestLogin(ctx context.Context, channelID uint) error {
	c, err := s.Channels.FindByID(channelID)
	if err != nil {
		return err
	}
	resolved, err := s.Resolve(ctx, c)
	if err != nil {
		return err
	}
	conn, err := connector.For(connector.ChannelType(c.Type))
	if err != nil {
		return err
	}
	s.applyHTTPConfig(conn)
	applyProxy(conn, resolved)
	_, err = s.attemptSession(ctx, c, resolved, true, func() (*connector.AuthSession, error) {
		if c.CredentialMode == storage.CredentialModeToken {
			return s.ensureSession(ctx, c, resolved, conn)
		}
		return s.login(ctx, c, resolved, conn)
	})
	return err
}

// TestLoginCandidate tests credentials from an unsaved form without writing a
// channel, auth session, monitor log, or last_error.
func (s *Service) TestLoginCandidate(ctx context.Context, in CreateInput) error {
	mode := in.CredentialMode
	if mode == "" {
		mode = storage.CredentialModePassword
	}
	rawCred, err := s.resolveTestCredential(in, mode)
	if err != nil {
		return err
	}
	if err := validateCredential(in.Type, mode, rawCred); err != nil {
		return err
	}
	loginExtraParams, err := normalizeLoginExtraParams(in.LoginExtraParams)
	if err != nil {
		return err
	}
	enc, err := s.Cipher.Encrypt(rawCred)
	if err != nil {
		return fmt.Errorf("encrypt credential: %w", err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "未保存渠道"
	}
	c := &storage.Channel{
		Name:                   name,
		Type:                   in.Type,
		SiteURL:                in.SiteURL,
		Username:               in.Username,
		SortOrder:              normalizeSortOrder(in.SortOrder),
		PasswordCipher:         enc,
		CredentialMode:         mode,
		LoginExtraParams:       loginExtraParams,
		TurnstileEnabled:       in.TurnstileEnabled && mode == storage.CredentialModePassword,
		IgnoreAnnouncements:    in.IgnoreAnnouncements,
		SubscriptionEnabled:    in.SubscriptionEnabled,
		ProxyEnabled:           in.ProxyEnabled,
		CaptchaConfigID:        in.CaptchaConfigID,
		BalanceThreshold:       in.BalanceThreshold,
		RechargeMultiplier:     normalizeRechargeMultiplier(in.RechargeMultiplier),
		RechargeMultiplierMode: connector.NormalizeRechargeMultiplierMode(in.RechargeMultiplierMode),
		DiscountRate: func() float64 {
			if v, err := normalizeCreateDiscountRate(in.DiscountRate); err == nil {
				return v
			}
			return 1
		}(),
		QuotaCNYRate: func() *float64 {
			if v, err := normalizeCreateQuotaCNYRate(in.QuotaCNYRate); err == nil {
				return v
			}
			return nil
		}(),
		MonitorEnabled: in.MonitorEnabled,
	}
	if mode == storage.CredentialModeToken {
		c.CaptchaConfigID = nil
	}

	resolved, err := s.Resolve(ctx, c)
	if err != nil {
		return err
	}
	conn, err := connector.For(connector.ChannelType(c.Type))
	if err != nil {
		return err
	}
	s.applyHTTPConfig(conn)
	applyProxy(conn, resolved)

	if c.CredentialMode == storage.CredentialModeToken {
		progress.Start(ctx, progress.StageSession, "使用表单 token 校验…")
		session, err := s.buildSessionFromToken(c)
		if err != nil {
			progress.Fail(ctx, progress.StageSession, err.Error())
			return err
		}
		if err := conn.CheckAuth(ctx, resolved, session); err != nil {
			if strings.TrimSpace(session.RefreshToken) != "" {
				progress.Start(ctx, progress.StageSession, "使用 refresh_token 刷新 token…")
				refreshed, refreshErr := refreshSession(ctx, resolved, conn, session)
				if refreshErr == nil {
					if checkErr := conn.CheckAuth(ctx, resolved, refreshed); checkErr == nil {
						progress.OK(ctx, progress.StageSession, "token 有效，刷新验证通过")
						return nil
					} else {
						err = checkErr
					}
				} else {
					err = refreshErr
				}
			}
			msg := "token 校验失败：" + err.Error()
			progress.Fail(ctx, progress.StageSession, msg)
			return errors.New(msg)
		}
		progress.OK(ctx, progress.StageSession, "token 有效，跳过登录")
		return nil
	}

	if err := s.prepareTurnstile(ctx, c, resolved, conn); err != nil {
		return err
	}
	progress.Start(ctx, progress.StageLogin, "使用表单凭据登录上游…")
	if _, err := conn.Login(ctx, resolved); err != nil {
		progress.Fail(ctx, progress.StageLogin, err.Error())
		return err
	}
	progress.OK(ctx, progress.StageLogin, "登录成功")
	return nil
}

func (s *Service) RedeemCode(ctx context.Context, channelID uint, code string) (*connector.RedeemResult, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errors.New("兑换码不能为空")
	}

	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}

	result, err := conn.RedeemCode(ctx, resolved, session, code)
	if err != nil {
		// 仅当上游明确返回 401（会话过期）时清理近期验证缓存并刷新会话重试一次；
		// 403（如 Personal API Key 禁止写操作）属于权限边界，直接透传不触发无效重登。
		var statusErr *connector.HTTPStatusErr
		if errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusUnauthorized {
			if refreshedSession, refreshErr := s.refreshRejectedSession(ctx, c, resolved, conn, session); refreshErr == nil && refreshedSession != nil {
				session = refreshedSession
				result, err = conn.RedeemCode(ctx, resolved, session, code)
			} else if refreshErr != nil {
				return nil, fmt.Errorf("兑换会话刷新失败：%w", refreshErr)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")

	if result != nil && result.NewBalance != nil {
		sampledAt := time.Now()
		_ = s.Channels.UpdateBalance(c.ID, *result.NewBalance, &sampledAt, "")
		if s.Rates != nil {
			_ = s.Rates.AppendBalance(&storage.BalanceSnapshot{
				ChannelID: c.ID,
				Balance:   *result.NewBalance,
				SampledAt: sampledAt,
			})
		}
		return result, nil
	}

	if result != nil && result.Type == "balance" && s.Rates != nil {
		bal, balErr := conn.GetBalance(ctx, resolved, session)
		if balErr == nil && bal != nil {
			sampledAt := bal.SampledAt
			if sampledAt.IsZero() {
				sampledAt = time.Now()
			}
			_ = s.Channels.UpdateBalance(c.ID, bal.Balance, &sampledAt, "")
			if s.Rates != nil {
				_ = s.Rates.AppendBalance(&storage.BalanceSnapshot{
					ChannelID: c.ID,
					Balance:   bal.Balance,
					SampledAt: sampledAt,
				})
			}
			result.NewBalance = &bal.Balance
		}
	}

	return result, nil
}

// A write endpoint's 401 invalidates the credential even if CheckAuth still
// accepts it. Serialize recovery with collectors and reuse a concurrently rotated
// credential so a single-use refresh token is never replayed after rotation.
func (s *Service) refreshRejectedSession(ctx context.Context, c *storage.Channel, resolved *connector.Channel, conn connector.Connector, rejected *connector.AuthSession) (*connector.AuthSession, error) {
	return s.attemptSession(ctx, c, resolved, false, func() (*connector.AuthSession, error) {
		latest, err := s.Channels.FindByID(c.ID)
		if err != nil {
			return nil, err
		}
		if latest.Type != c.Type || latest.SiteURL != c.SiteURL || latest.Username != c.Username || latest.CredentialMode != c.CredentialMode {
			return nil, errors.New("渠道配置已变更，请核对配置后重新提交")
		}
		var current *connector.AuthSession
		if latest.CredentialMode == storage.CredentialModeToken {
			current, err = s.buildSessionFromToken(latest)
		} else {
			var saved *storage.AuthSession
			saved, err = s.AuthSessions.FindByChannel(c.ID)
			if err == nil && saved != nil {
				current, err = s.decryptSession(saved)
			}
		}
		if err != nil {
			return nil, err
		}
		if current != nil && sessionCredentialHash(current) != sessionCredentialHash(rejected) {
			return s.ensureSession(ctx, latest, resolved, conn)
		}
		var refreshed *connector.AuthSession
		var ok bool
		if latest.CredentialMode == storage.CredentialModeToken {
			refreshed, ok, err = s.refreshProvidedTokenSession(ctx, latest, resolved, conn, rejected)
			if err == nil && !ok {
				err = errors.New("凭据已失效，请更新渠道登录凭据")
			}
		} else {
			refreshed, ok, err = s.refreshStoredSession(ctx, latest, resolved, conn, rejected)
			if err == nil && !ok {
				refreshed, err = s.login(ctx, latest, resolved, conn)
			}
		}
		if err == nil {
			s.markSessionVerified(c.ID, refreshed, time.Now())
		}
		return refreshed, err
	})
}

func (s *Service) GetRechargeInfo(ctx context.Context, channelID uint) (*connector.RechargeInfo, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	info, err := conn.GetRechargeInfo(ctx, resolved, session)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return info, nil
}

func (s *Service) CreateRecharge(ctx context.Context, channelID uint, req connector.RechargeRequest) (*connector.RechargeLaunch, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	launch, err := conn.CreateRecharge(ctx, resolved, session, req)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return launch, nil
}

func (s *Service) GetSubscriptionInfo(ctx context.Context, channelID uint) (*connector.SubscriptionInfo, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if c.Type != storage.ChannelTypeSub2API {
		return nil, errors.New("仅 Sub2API 支持订阅购买")
	}
	info, err := conn.GetSubscriptionInfo(ctx, resolved, session)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return info, nil
}

func (s *Service) CreateSubscription(ctx context.Context, channelID uint, req connector.SubscriptionRequest) (*connector.SubscriptionLaunch, error) {
	req.PlanID = strings.TrimSpace(req.PlanID)
	req.PaymentMethod = strings.TrimSpace(req.PaymentMethod)
	if req.PlanID == "" {
		return nil, errors.New("请选择订阅套餐")
	}
	if req.PaymentMethod == "" {
		return nil, errors.New("请选择支付方式")
	}
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if c.Type != storage.ChannelTypeSub2API {
		return nil, errors.New("仅 Sub2API 支持订阅购买")
	}
	launch, err := conn.CreateSubscription(ctx, resolved, session, req)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return launch, nil
}

func (s *Service) GetSubscriptionUsage(ctx context.Context, channelID uint) (*connector.SubscriptionUsageInfo, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if c.Type != storage.ChannelTypeSub2API {
		return nil, errors.New("仅 Sub2API 支持订阅用量")
	}
	info, err := conn.GetSubscriptionUsage(ctx, resolved, session)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return info, nil
}

func (s *Service) ListAPIKeys(ctx context.Context, channelID uint, query connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if len(c.AssignedKeyIDs) > 0 {
		return assignedPage(c, query, func(q connector.APIKeyQuery) (*connector.APIKeyPage, error) {
			return conn.ListAPIKeys(ctx, resolved, session, q)
		})
	}
	page, err := conn.ListAPIKeys(ctx, resolved, session, query)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return page, nil
}

func (s *Service) ListAPIKeyGroups(ctx context.Context, channelID uint) ([]connector.APIKeyGroup, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	groups, err := conn.ListAPIKeyGroups(ctx, resolved, session)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return groups, nil
}

func (s *Service) QuotaCostFactor(ctx context.Context, channelID uint) (float64, error) {
	_, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return 0, err
	}
	if provider, ok := conn.(connector.QuotaCostFactorProvider); ok {
		return provider.QuotaCostFactor(ctx, resolved, session)
	}
	return connector.RechargeCostFactor(resolved.RechargeMultiplier, resolved.RechargeMultiplierMode), nil
}

func (s *Service) CreateAPIKey(ctx context.Context, channelID uint, req connector.APIKeyCreateRequest) (*connector.APIKey, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if len(c.AssignedKeyIDs) != 0 {
		return s.createAssignedKey(ctx, c, resolved, conn, session, req)
	}
	key, err := conn.CreateAPIKey(ctx, resolved, session, req)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return key, nil
}

func (s *Service) UpdateAPIKey(ctx context.Context, channelID uint, keyID int64, req connector.APIKeyUpdateRequest) (*connector.APIKey, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if !c.AllowsKey(keyID) {
		return nil, ErrUnassignedKey
	}
	key, err := conn.UpdateAPIKey(ctx, resolved, session, keyID, req)
	if err != nil {
		return nil, err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return key, nil
}

func (s *Service) DeleteAPIKey(ctx context.Context, channelID uint, keyID int64) error {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return err
	}
	if !c.AllowsKey(keyID) {
		return ErrUnassignedKey
	}
	if err := conn.DeleteAPIKey(ctx, resolved, session, keyID); err != nil {
		return err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return nil
}

func (s *Service) RevealAPIKey(ctx context.Context, channelID uint, keyID int64) (string, error) {
	c, resolved, conn, session, err := s.prepareConnectorCall(ctx, channelID)
	if err != nil {
		return "", err
	}
	if !c.AllowsKey(keyID) {
		return "", ErrUnassignedKey
	}
	key, err := conn.RevealAPIKey(ctx, resolved, session, keyID)
	if err != nil {
		return "", err
	}
	_ = s.Channels.SetLastError(c.ID, "")
	return key, nil
}

func (s *Service) prepareConnectorCall(ctx context.Context, channelID uint) (*storage.Channel, *connector.Channel, connector.Connector, *connector.AuthSession, error) {
	c, err := s.Channels.FindByID(channelID)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	resolved, conn, session, err := PrepareSession(ctx, s, c)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return c, resolved, conn, session, nil
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
