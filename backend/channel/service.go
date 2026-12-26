// Package channel 提供渠道领域服务：把存储层的加密字段解开成 connector.Channel，
// 处理登录会话的复用与刷新、手动测试登录、手动刷新余额 / 倍率等。
package channel

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/crypto"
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
