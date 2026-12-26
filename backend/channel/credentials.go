package channel

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
)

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
