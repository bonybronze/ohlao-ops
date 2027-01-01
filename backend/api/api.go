// Package api 注册所有 HTTP 路由，组装各业务 handler。
//
// 单用户场景下走 HMAC token 鉴权：账号密码写在 config 里，登录后下发 token。
package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ohlao/ohlao-ops/backend/auth"
	"github.com/ohlao/ohlao-ops/backend/channel"
	"github.com/ohlao/ohlao-ops/backend/config"
	"github.com/ohlao/ohlao-ops/backend/connector"
	"github.com/ohlao/ohlao-ops/backend/cpuguard"
	"github.com/ohlao/ohlao-ops/backend/crypto"
	"github.com/ohlao/ohlao-ops/backend/jobs"
	"github.com/ohlao/ohlao-ops/backend/notify"
	"github.com/ohlao/ohlao-ops/backend/runtimeconfig"
	"github.com/ohlao/ohlao-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type monitorService interface {
	RefreshBalance(ctx context.Context, c *storage.Channel) error
	RefreshRates(ctx context.Context, c *storage.Channel) error
	CheckSubscriptionUsageAlerts(ctx context.Context, c *storage.Channel) error
}

type channelService interface {
	channel.ConnectorAccess
	Create(in channel.CreateInput) (*storage.Channel, error)
	Update(id uint, in channel.UpdateInput) (*storage.Channel, error)
	Delete(id uint) error
	ClearLoginInfo(id uint) (*storage.Channel, error)
	TestLogin(ctx context.Context, channelID uint) error
	TestLoginCandidate(ctx context.Context, in channel.CreateInput) error
	RedeemCode(ctx context.Context, channelID uint, code string) (*connector.RedeemResult, error)
	GetRechargeInfo(ctx context.Context, channelID uint) (*connector.RechargeInfo, error)
	CreateRecharge(ctx context.Context, channelID uint, req connector.RechargeRequest) (*connector.RechargeLaunch, error)
	GetSubscriptionInfo(ctx context.Context, channelID uint) (*connector.SubscriptionInfo, error)
	CreateSubscription(ctx context.Context, channelID uint, req connector.SubscriptionRequest) (*connector.SubscriptionLaunch, error)
	GetSubscriptionUsage(ctx context.Context, channelID uint) (*connector.SubscriptionUsageInfo, error)
	ListAPIKeys(ctx context.Context, channelID uint, query connector.APIKeyQuery) (*connector.APIKeyPage, error)
	ListAPIKeyGroups(ctx context.Context, channelID uint) ([]connector.APIKeyGroup, error)
	CreateAPIKey(ctx context.Context, channelID uint, req connector.APIKeyCreateRequest) (*connector.APIKey, error)
	UpdateAPIKey(ctx context.Context, channelID uint, keyID int64, req connector.APIKeyUpdateRequest) (*connector.APIKey, error)
	DeleteAPIKey(ctx context.Context, channelID uint, keyID int64) error
	RevealAPIKey(ctx context.Context, channelID uint, keyID int64) (string, error)
}

type groupStatusWindowCacheEntry struct {
	at   time.Time
	data []ohlaoGroupStatus
}

// Deps 把所有 handler 需要的依赖打包传入。
type Deps struct {
	channelSyncMu            sync.Mutex
	rateMonitorMu            sync.Mutex
	rateMonitorJobs          map[string]*rateMonitorRefresh
	groupStatusMu            sync.Mutex
	groupStatusCacheAt       time.Time
	groupStatusCacheData     []ohlaoGroupStatus
	groupStatusWindowCache   map[string]groupStatusWindowCacheEntry
	cashflowMu               sync.Mutex
	cashflowCache            map[string]ohlaoCashflowCacheEntry
	securityOverviewMu       sync.Mutex
	securityOverviewCache    map[string]securityOverviewCacheEntry
	securityOverviewInflight map[string]*securityOverviewFlight
	asyncWG                  sync.WaitGroup
	defaultLimiter           *auth.LoginRateLimiter
	defaultLimiterOnce       sync.Once
	ShutdownCtx              context.Context
	JobRunner                *jobs.Runner
	LoginLimiter             *auth.LoginRateLimiter
	DB                       *gorm.DB
	Cipher                   *crypto.Cipher
	Runtime                  *runtimeconfig.Manager
	Channels                 *storage.Channels
	OwnedSites               *storage.OwnedSites
	ProxyPools               *storage.ProxyPools
	Sessions                 *storage.AuthSessions
	Captchas                 *storage.Captchas
	Notifies                 *storage.Notifications
	Announcements            *storage.UpstreamAnnouncements
	Rates                    *storage.Rates
	MonLogs                  *storage.MonitorLogs
	UpstreamModels           *storage.UpstreamModels
	AdminSec                 *storage.AdminSecurityStore
	adminSecOnce             sync.Once
	ChannelSvc               channelService
	Monitor                  monitorService
	Dispatcher               *notify.Dispatcher
	CPUGuard                 *cpuguard.Service
	Log                      *slog.Logger

	// Frontend 可选：传入嵌入的前端 dist 文件系统。nil 表示不挂载（本地开发用 vite dev server）。
	Frontend fs.FS
}

// BindRuntime attaches the runtime configuration manager once scheduler
// initialization completes, avoiding circular construction in appserver.
func (d *Deps) BindRuntime(r *runtimeconfig.Manager) {
	if d != nil {
		d.Runtime = r
	}
}

func (d *Deps) adminSec() *storage.AdminSecurityStore {
	if d == nil {
		return nil
	}
	if d.AdminSec != nil {
		return d.AdminSec
	}
	if d.DB == nil {
		return nil
	}
	d.adminSecOnce.Do(func() {
		if d.AdminSec == nil {
			d.AdminSec = storage.NewAdminSecurityStore(d.DB)
		}
	})
	return d.AdminSec
}

// Register 把所有路由挂到给定 gin engine。
func Register(r *gin.Engine, d *Deps) {
	r.Use(securityHeadersMiddleware(), gzipMiddleware(), maxRequestBodyMiddleware(10<<20))
	if d != nil && d.Runtime != nil {
		if cfg, err := config.LoadFile(d.Runtime.ConfigPath()); err == nil {
			accounting := effectiveMainAccountingSourceConfig(*cfg)
			configureSub2APIDSN(cfg.Instances.Main.DatabaseDSN)
			configureSub2APIEndpoint(accounting.Sub2APIHost, accounting.Sub2APIPort)
			configureSub2APIAdminCredentials(cfg.Instances.Main.APIBaseURL, cfg.Instances.Main.AdminAPIKey)
			configureInternalUserEmails(accounting.InternalUserEmails, accounting.InternalUserEmailsConfigured)
			configureQuotaExchangeRates(accounting.DefaultQuotaCNYRate, accounting.LocalQuotaCNYRate, accounting.OfficialUSDCNYRate)
		}
	}
	healthzHandler := func(c *gin.Context) {
		if d == nil || d.DB == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "down", "err": "database unavailable"})
			return
		}
		sqlDB, err := d.DB.DB()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "down", "err": err.Error()})
			return
		}
		if err := sqlDB.Ping(); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "db_down", "err": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
	r.GET("/healthz", healthzHandler)
	r.GET("/ops/healthz", healthzHandler)
	r.GET("/monitor/healthz", healthzHandler)

	registerAPIGroup := func(api *gin.RouterGroup) {
		api.Use(operationAuditMiddleware(d), guardChannelInstance(d), guardInstanceWrites(d))
		registerVersion(api, d)
		registerCapabilities(api, d)
		registerAuth(api, d)
		registerAuditLogs(api, d)
		registerOwnedSites(api, d)
		registerInstanceConfig(api, d)
		registerProxyPools(api, d)
		registerChannels(api, d)
		registerCaptchas(api, d)
		registerNotifications(api, d)
		registerAnnouncements(api, d)
		registerRates(api, d)
		registerMonitorLogs(api, d)
		registerDashboard(api, d)
		registerSettings(api, d)
		registerOHLao(api, d)
	}
	api := r.Group("/api")
	if d.Runtime != nil {
		api.Use(d.Runtime.AuthMiddleware())
	}
	registerAPIGroup(api)

	monitorAPI := r.Group("/monitor/api")
	if d.Runtime != nil {
		monitorAPI.Use(d.Runtime.AuthMiddleware())
	}
	registerAPIGroup(monitorAPI)

	if d.Frontend != nil {
		registerFrontend(r, d.Frontend)
	}
}

// registerFrontend 把嵌入的前端 dist 挂在根路径，并支持任意运行时子路径（/、/ops/ 等）：
//
//   - GET /assets/* 或 <prefix>/assets/* → 直接返回静态资源并设置长缓存
//   - GET / 或 SPA 客户端路由            → 动态注入 <prefix> 与 window.__OPS_BASE_PATH__ 后返回 index.html
//
// /api/*、/healthz 都已被前面的具体路由占了，不会走到这里。
// 安全起见仍然做一次前缀拦截，避免任何意外情况下"未鉴权读 index.html"压到 /api 上。
func registerFrontend(r *gin.Engine, dist fs.FS) {
	fileServer := http.FileServer(http.FS(dist))
	indexCache := newSPAIndexCache(dist)

	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path

		// 永远不让 SPA fallback 覆盖 API / 健康检查路径。
		if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/monitor/api/") || path == "/healthz" || path == "/ops/healthz" || path == "/monitor/healthz" {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}

		prefix := resolveFrontendBasePath(c.Request)
		clean := strings.TrimPrefix(path, "/")
		if prefix != "" {
			prefixTrimmed := strings.TrimPrefix(prefix, "/")
			if clean == prefixTrimmed {
				clean = ""
			} else if strings.HasPrefix(clean, prefixTrimmed+"/") {
				clean = strings.TrimPrefix(clean, prefixTrimmed+"/")
			}
		}
		clean = strings.TrimPrefix(clean, "monitor/")
		clean = strings.TrimPrefix(clean, "ops/")

		if clean != "" && clean != "index.html" {
			if info, err := fs.Stat(dist, clean); err == nil && !info.IsDir() {
				if strings.HasPrefix(clean, "assets/") {
					c.Header("Cache-Control", "public, max-age=31536000, immutable")
				}
				c.Request.URL.Path = "/" + clean
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}

		if indexCache.serve(c, prefix) {
			return
		}
		c.Request.URL.Path = "/"
		fileServer.ServeHTTP(c.Writer, c.Request)
	})
}

const maxSPAIndexCacheEntries = 16

type compiledSPAIndex struct {
	html []byte
	etag string
	csp  string
}

type spaIndexCache struct {
	rawTemplate string
	hasTemplate bool
	mu          sync.RWMutex
	entries     map[string]compiledSPAIndex
}

func newSPAIndexCache(dist fs.FS) *spaIndexCache {
	raw, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		return &spaIndexCache{}
	}
	return &spaIndexCache{
		rawTemplate: string(raw),
		hasTemplate: true,
		entries:     make(map[string]compiledSPAIndex),
	}
}

func (sc *spaIndexCache) getOrCompile(prefix string) (compiledSPAIndex, bool) {
	if sc == nil || !sc.hasTemplate {
		return compiledSPAIndex{}, false
	}
	normPrefix := normalizeFrontendBasePath(prefix)

	sc.mu.RLock()
	if entry, ok := sc.entries[normPrefix]; ok {
		sc.mu.RUnlock()
		return entry, true
	}
	sc.mu.RUnlock()

	entry := compileSPAIndexHTML(sc.rawTemplate, normPrefix)

	sc.mu.Lock()
	if existing, ok := sc.entries[normPrefix]; ok {
		sc.mu.Unlock()
		return existing, true
	}
	if len(sc.entries) < maxSPAIndexCacheEntries {
		sc.entries[normPrefix] = entry
	}
	sc.mu.Unlock()
	return entry, true
}

func (sc *spaIndexCache) serve(c *gin.Context, prefix string) bool {
	entry, ok := sc.getOrCompile(prefix)
	if !ok {
		return false
	}

	c.Header("Cache-Control", "no-cache")
	c.Header("ETag", entry.etag)
	if entry.csp != "" {
		c.Header("Content-Security-Policy", entry.csp)
	}

	if (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) &&
		matchIfNoneMatch(c.GetHeader("If-None-Match"), entry.etag) {
		c.Status(http.StatusNotModified)
		return true
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusOK)
	if c.Request.Method != http.MethodHead {
		_, _ = c.Writer.Write(entry.html)
	}
	return true
}

func compileSPAIndexHTML(rawTemplate, prefix string) compiledSPAIndex {
	html := rawTemplate
	assetBase := prefix + "/assets/"
	rootAssetPrefix := prefix + "/"
	html = strings.ReplaceAll(html, `src="./assets/`, `src="`+assetBase)
	html = strings.ReplaceAll(html, `href="./assets/`, `href="`+assetBase)
	html = strings.ReplaceAll(html, `"./assets/`, `"`+assetBase)
	html = strings.ReplaceAll(html, `href="./icon`, `href="`+rootAssetPrefix+`icon`)

	encodedPrefix, err := json.Marshal(prefix)
	if err != nil {
		encodedPrefix = []byte(`""`)
	}
	inject := `<script>window.__OPS_BASE_PATH__=` + string(encodedPrefix) + `;</script>`
	if idx := strings.Index(strings.ToLower(html), "<head>"); idx >= 0 {
		insertAt := idx + len("<head>")
		html = html[:insertAt] + "\n    " + inject + html[insertAt:]
	} else {
		html = inject + html
	}

	htmlBytes := []byte(html)
	sum := sha256.Sum256(htmlBytes)
	etag := `W/"` + hex.EncodeToString(sum[:16]) + `"`
	return compiledSPAIndex{
		html: htmlBytes,
		etag: etag,
		csp:  buildSPACSP(html),
	}
}

var inlineScriptTagRe = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)
var scriptSrcAttrRe = regexp.MustCompile(`(?i)\bsrc\s*=`)

func buildSPACSP(html string) string {
	scriptSources := []string{"'self'"}
	seen := map[string]bool{}
	for _, m := range inlineScriptTagRe.FindAllStringSubmatch(html, -1) {
		if len(m) < 3 {
			continue
		}
		attrs, body := m[1], m[2]
		if scriptSrcAttrRe.MatchString(attrs) || body == "" {
			continue
		}
		sum := sha256.Sum256([]byte(body))
		token := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !seen[token] {
			seen[token] = true
			scriptSources = append(scriptSources, token)
		}
	}
	return fmtCSPPolicy(strings.Join(scriptSources, " "))
}

func fmtCSPPolicy(scriptSrc string) string {
	return "default-src 'self'; script-src " + scriptSrc + "; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'self'; object-src 'none'; base-uri 'self'"
}

func matchIfNoneMatch(headerVal, etag string) bool {
	if strings.TrimSpace(headerVal) == "" || etag == "" {
		return false
	}
	targetOpaque := stripWeakETagPrefix(etag)
	for _, item := range strings.Split(headerVal, ",") {
		candidate := strings.TrimSpace(item)
		if candidate == "" {
			continue
		}
		if candidate == "*" {
			return true
		}
		if stripWeakETagPrefix(candidate) == targetOpaque {
			return true
		}
	}
	return false
}

func stripWeakETagPrefix(tag string) string {
	tag = strings.TrimSpace(tag)
	if strings.HasPrefix(tag, "W/") || strings.HasPrefix(tag, "w/") {
		return strings.TrimSpace(tag[2:])
	}
	return tag
}

func resolveFrontendBasePath(r *http.Request) string {
	if raw := config.OpsBasePathEnv(); raw != "" {
		return normalizeFrontendBasePath(raw)
	}
	if raw := config.ServerBaseURLEnv(); raw != "" {
		if u, err := url.Parse(raw); err == nil {
			if p := normalizeFrontendBasePath(u.Path); p != "" {
				return p
			}
		}
	}
	if r != nil {
		if headerPrefix := strings.TrimSpace(r.Header.Get("X-Forwarded-Prefix")); headerPrefix != "" {
			first := strings.TrimSpace(strings.Split(headerPrefix, ",")[0])
			if p := normalizeFrontendBasePath(first); p != "" {
				return p
			}
		}
		reqPath := r.URL.Path
		for _, builtin := range []string{"/ops", "/monitor"} {
			if reqPath == builtin || strings.HasPrefix(reqPath, builtin+"/") {
				return builtin
			}
		}
	}
	return ""
}

func normalizeFrontendBasePath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "/" || s == "." || s == "./" || s == "/." {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	s = strings.TrimRight(s, "/")
	if s == "" || s == "/" {
		return ""
	}
	// Reject suspicious characters (e.g. quotes, angle brackets, backslashes, whitespace)
	// before rewriting HTML attributes or scripts.
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '/' || ch == '-' || ch == '_' {
			continue
		}
		return ""
	}
	if strings.Contains(s, "..") {
		return ""
	}
	return s
}

// fail 统一错误响应。
func fail(c *gin.Context, status int, err error) {
	msg := http.StatusText(status)
	if msg == "" {
		msg = "internal error"
	}
	if err != nil {
		msg = err.Error()
	}
	c.JSON(status, gin.H{"error": msg})
}

// WaitAsync waits for any in-flight background handler tasks (e.g. async rate monitor refreshes).
func (d *Deps) WaitAsync(ctx context.Context) error {
	if d == nil {
		return nil
	}
	done := make(chan struct{})
	go func() {
		d.asyncWG.Wait()
		close(done)
	}()
	if ctx == nil {
		<-done
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// launchAsync tracks a bounded background side-effect under d.ShutdownCtx and d.asyncWG.
func (d *Deps) launchAsync(timeout time.Duration, fn func(context.Context)) {
	if d == nil || fn == nil {
		return
	}
	d.asyncWG.Add(1)
	go func() {
		defer d.asyncWG.Done()
		parent := d.ShutdownCtx
		if parent == nil {
			parent = context.Background()
		}
		if timeout > 0 {
			ctx, cancel := context.WithTimeout(parent, timeout)
			defer cancel()
			fn(ctx)
			return
		}
		fn(parent)
	}()
}

func (d *Deps) loginLimiter() *auth.LoginRateLimiter {
	if d != nil && d.LoginLimiter != nil {
		return d.LoginLimiter
	}
	if d == nil {
		return auth.NewLoginRateLimiter(10, 10*time.Minute)
	}
	d.defaultLimiterOnce.Do(func() {
		d.defaultLimiter = auth.NewLoginRateLimiter(10, 10*time.Minute)
	})
	return d.defaultLimiter
}

func securityHeadersMiddleware() gin.HandlerFunc {
	defaultCSP := fmtCSPPolicy("'self'")
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", defaultCSP)
		c.Next()
	}
}

func maxRequestBodyMiddleware(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil && limit > 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	}
}
