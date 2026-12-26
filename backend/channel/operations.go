package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/captcha"
	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/progress"
	"github.com/bejix/upstream-ops/backend/storage"
)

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
