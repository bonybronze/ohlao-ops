// Package auth 提供单管理员登录：账号密码写在 config 里，登录后下发 HMAC-SHA256 签名的短 token。
//
// Token 格式："<base64url(payload)>.<base64url(hmac)>"，payload 是 {"sub":"<user>","exp":<unix>}。
// 服务端无状态，AppSecret 不变的情况下重启 token 仍有效。
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	RoleAdmin  = "admin"
	RoleViewer = "viewer"
)

// Service 管理员与可选只读观察员登录服务。
type Service struct {
	username       string
	password       string
	viewerUsername string
	viewerPassword string
	secret         []byte
	tokenTTL       time.Duration
}

// New 构造单管理员 Service。secret 推荐 32 字节以上；若为空报错。
// 调用方应在 secret 为空时回退到 APP_SECRET。
// 内部使用 sha256(secret || username || password) 派生实际 HMAC 密钥，
// 从而在管理员账号或密码变更后自动吊销全部历史 Token。
func New(username, password, secret string, ttl time.Duration) (*Service, error) {
	return NewWithViewer(username, password, "", "", secret, ttl)
}

// NewWithViewer 构造支持可选只读观察员（RoleViewer）的认证服务。
// 当 viewerUsername 与 viewerPassword 均非空且与管理员账号不同时启用只读角色。
func NewWithViewer(username, password, viewerUsername, viewerPassword, secret string, ttl time.Duration) (*Service, error) {
	if username == "" || password == "" {
		return nil, errors.New("auth username / password are required")
	}
	if secret == "" {
		return nil, errors.New("auth token secret is empty")
	}
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	viewerUsername = strings.TrimSpace(viewerUsername)
	if viewerUsername == "" || viewerPassword == "" || viewerUsername == username {
		viewerUsername = ""
		viewerPassword = ""
	}
	keyInput := secret + "\x00" + username + "\x00" + password
	if viewerUsername != "" {
		keyInput += "\x00" + viewerUsername + "\x00" + viewerPassword
	}
	sum := sha256.Sum256([]byte(keyInput))
	derived := make([]byte, len(sum))
	copy(derived, sum[:])
	return &Service{
		username:       username,
		password:       password,
		viewerUsername: viewerUsername,
		viewerPassword: viewerPassword,
		secret:         derived,
		tokenTTL:       ttl,
	}, nil
}

// claims 是签发到 token payload 里的最小必要字段。
type claims struct {
	Sub  string `json:"sub"`
	Role string `json:"role,omitempty"`
	Exp  int64  `json:"exp"`
}

// AuthenticateCredentials 恒定时间校验账号密码并返回主体名与角色，不签发 Token。
func (s *Service) AuthenticateCredentials(username, password string) (string, string, bool) {
	if subtle.ConstantTimeCompare([]byte(username), []byte(s.username)) == 1 &&
		subtle.ConstantTimeCompare([]byte(password), []byte(s.password)) == 1 {
		return s.username, RoleAdmin, true
	}
	if s.viewerUsername != "" &&
		subtle.ConstantTimeCompare([]byte(username), []byte(s.viewerUsername)) == 1 &&
		subtle.ConstantTimeCompare([]byte(password), []byte(s.viewerPassword)) == 1 {
		return s.viewerUsername, RoleViewer, true
	}
	return "", "", false
}

// VerifyAdminPassword 校验当前管理员密码（用于启用/关闭 TOTP 等高危确认）。
func (s *Service) VerifyAdminPassword(password string) bool {
	return subtle.ConstantTimeCompare([]byte(password), []byte(s.password)) == 1
}

// IssueToken 为已通过验证的主体与角色签发签名 Token。
func (s *Service) IssueToken(subject, role string, rememberMe bool) (string, time.Time, error) {
	if role != RoleAdmin && role != RoleViewer {
		return "", time.Time{}, errors.New("invalid role")
	}
	ttl := s.tokenTTL
	if rememberMe {
		ttl = 30 * 24 * time.Hour
	}
	expiresAt := time.Now().Add(ttl)
	c := claims{Sub: subject, Role: role, Exp: expiresAt.Unix()}
	tok, err := s.sign(c)
	if err != nil {
		return "", time.Time{}, err
	}
	return tok, expiresAt, nil
}

// Login 校验账号密码，返回新的 token 与过期时间。
func (s *Service) Login(username, password string) (string, time.Time, error) {
	return s.LoginWithRememberMe(username, password, false)
}

// LoginWithRememberMe 可为可信设备签发 30 天有效的登录凭证。
func (s *Service) LoginWithRememberMe(username, password string, rememberMe bool) (string, time.Time, error) {
	sub, role, ok := s.AuthenticateCredentials(username, password)
	if !ok {
		return "", time.Time{}, errors.New("invalid username or password")
	}
	return s.IssueToken(sub, role, rememberMe)
}

// Verify 校验 token 合法性并返回 subject。
func (s *Service) Verify(token string) (string, error) {
	sub, _, err := s.VerifyWithRole(token)
	return sub, err
}

// VerifyWithRole 校验 token 合法性并返回 subject 与 role（向下兼容无 role 旧 token）。
func (s *Service) VerifyWithRole(token string) (string, string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", "", errors.New("malformed token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", fmt.Errorf("decode payload: %w", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", fmt.Errorf("decode sig: %w", err)
	}
	expectedSig := s.mac(payload)
	if subtle.ConstantTimeCompare(sig, expectedSig) != 1 {
		return "", "", errors.New("bad signature")
	}
	var c claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return "", "", fmt.Errorf("decode claims: %w", err)
	}
	if time.Now().Unix() > c.Exp {
		return "", "", errors.New("token expired")
	}
	role := strings.TrimSpace(c.Role)
	if role == "" {
		role = RoleAdmin
	}
	switch role {
	case RoleAdmin:
		if c.Sub != s.username {
			return "", "", errors.New("unknown subject")
		}
	case RoleViewer:
		if s.viewerUsername == "" || c.Sub != s.viewerUsername {
			return "", "", errors.New("unknown subject")
		}
	default:
		return "", "", errors.New("unknown role")
	}
	return c.Sub, role, nil
}

func (s *Service) sign(c claims) (string, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sig := s.mac(body)
	return base64.RawURLEncoding.EncodeToString(body) + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (s *Service) mac(payload []byte) []byte {
	m := hmac.New(sha256.New, s.secret)
	m.Write(payload)
	return m.Sum(nil)
}

// Username 返回当前 Service 绑定的管理员账号（前端展示用）。
func (s *Service) Username() string { return s.username }

// ViewerUsername 返回只读观察员账号名（未配置时为空）。
func (s *Service) ViewerUsername() string { return s.viewerUsername }

// ViewerConfigured 返回是否启用了只读观察员账号。
func (s *Service) ViewerConfigured() bool { return s.viewerUsername != "" }

// TokenTTL 返回登录 token 的有效期。
func (s *Service) TokenTTL() time.Duration { return s.tokenTTL }

// IsViewerBlockedRequest reports whether a read-only viewer must be denied access
// to the given HTTP method and path (all mutations except logout, plus secret/backup reads).
func IsViewerBlockedRequest(method, fullPath, rawPath string) bool {
	m := strings.ToUpper(strings.TrimSpace(method))
	p := normalizeAuthPath(rawPath)
	fp := normalizeAuthPath(fullPath)
	if p == "/api/auth/logout" || fp == "/api/auth/logout" {
		return false
	}
	if m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions {
		return true
	}
	for _, candidate := range []string{p, fp} {
		if strings.Contains(candidate, "/backup/export") ||
			strings.Contains(candidate, "/backup/download") ||
			strings.HasSuffix(candidate, "/reveal") ||
			strings.HasPrefix(candidate, "/api/auth/totp") {
			return true
		}
	}
	return false
}

var publicPathWhitelist = map[string]struct{}{
	"/healthz":                     {},
	"/ops/healthz":                 {},
	"/monitor/healthz":             {},
	"/api/version":                 {},
	"/api/auth/login":              {},
	"/api/ohlao/group-status":      {},
	"/api/ohlao/affiliate/summary": {},
}

func normalizeAuthPath(path string) string {
	if strings.HasPrefix(path, "/monitor/api/") {
		return "/api/" + strings.TrimPrefix(path, "/monitor/api/")
	}
	return path
}

// IsPublicPath reports whether a request path skips the global login middleware.
// Endpoints in this whitelist are responsible for their own access control if needed.
func IsPublicPath(fullPath, rawPath string) bool {
	if _, ok := publicPathWhitelist[normalizeAuthPath(fullPath)]; ok {
		return true
	}
	if _, ok := publicPathWhitelist[normalizeAuthPath(rawPath)]; ok {
		return true
	}
	return false
}

// Middleware 校验 Authorization 头或同源 Cookie。不通过返回 401/403。
func (s *Service) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if IsPublicPath(c.FullPath(), c.Request.URL.Path) {
			c.Next()
			return
		}
		token, source := ExtractTokenWithSource(c.Request)
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
			return
		}
		if source == "cookie" && isStateChangingMethod(c.Request.Method) && !ValidateSameOriginCSRF(c.Request) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "csrf origin validation failed"})
			return
		}
		sub, role, err := s.VerifyWithRole(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		if role == RoleViewer && IsViewerBlockedRequest(c.Request.Method, c.FullPath(), c.Request.URL.Path) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "当前为只读观察员角色，无权执行修改或读取敏感凭据"})
			return
		}
		c.Set("authSubject", sub)
		c.Set("authRole", role)
		c.Next()
	}
}

// ExtractToken extracts the bearer or cookie token from an HTTP request.
func ExtractToken(r *http.Request) string {
	token, _ := ExtractTokenWithSource(r)
	return token
}

// ExtractTokenWithSource extracts the bearer or cookie token along with its transport source.
func ExtractTokenWithSource(r *http.Request) (string, string) {
	if r == nil {
		return "", ""
	}
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		if tok := strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")); tok != "" {
			return tok, "bearer"
		}
	}
	if c, err := r.Cookie("uh_token"); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value), "cookie"
	}
	return "", ""
}

func isStateChangingMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// ValidateSameOriginCSRF verifies Origin/Referer/Sec-Fetch-Site headers for cookie-authenticated mutations.
func ValidateSameOriginCSRF(r *http.Request) bool {
	if r == nil {
		return false
	}
	secFetchSite := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if secFetchSite == "cross-site" {
		return false
	}
	allowedHosts := requestAllowedHosts(r)
	if len(allowedHosts) == 0 {
		return false
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if strings.EqualFold(origin, "null") {
			return false
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return false
		}
		return hostMatchesAny(u.Host, allowedHosts)
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		u, err := url.Parse(referer)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return false
		}
		return hostMatchesAny(u.Host, allowedHosts)
	}
	return secFetchSite == "same-origin"
}

func requestAllowedHosts(r *http.Request) []string {
	var hosts []string
	if h := strings.TrimSpace(r.Host); h != "" {
		hosts = append(hosts, h)
	}
	if xfHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); xfHost != "" {
		first := strings.TrimSpace(strings.Split(xfHost, ",")[0])
		if first != "" {
			hosts = append(hosts, first)
		}
	}
	return hosts
}

func hostMatchesAny(candidate string, allowed []string) bool {
	for _, target := range allowed {
		if strings.EqualFold(candidate, target) {
			return true
		}
	}
	return false
}
