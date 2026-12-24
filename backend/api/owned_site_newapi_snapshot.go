package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
)

const newAPIQuotaPerUnit = 500000.0

var newAPIDBCache = struct {
	sync.Mutex
	pools map[string]*sql.DB
}{
	pools: make(map[string]*sql.DB),
}

type newAPICachedSession struct {
	AccessToken   string
	Cookie        string
	RefreshCookie string
	UserID        string
	ExpiresAt     time.Time
	RetryAt       time.Time
}

var newAPIAdminAuth singleflight.Group

var newAPISiteSessionCache = struct {
	sync.Mutex
	items map[string]newAPICachedSession
}{
	items: make(map[string]newAPICachedSession),
}

type newAPISiteCredential struct {
	Mode        string `json:"mode"`
	BaseURL     string `json:"base_url,omitempty"`
	UserID      string `json:"user_id,omitempty"`
	AccessToken string `json:"access_token,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	DSN         string `json:"dsn,omitempty"`
}

func (c newAPISiteCredential) HasAPIAuth() bool {
	return c.AccessToken != "" || (c.Username != "" && c.Password != "")
}

func (c newAPISiteCredential) HasAPI() bool {
	return c.BaseURL != "" && c.HasAPIAuth()
}

func (c newAPISiteCredential) HasDB() bool {
	return c.DSN != ""
}

func (c newAPISiteCredential) AuthKind() string {
	if c.AccessToken != "" {
		return "token"
	}
	if c.Username != "" && c.Password != "" {
		return "password"
	}
	return ""
}

const newAPIMinimalReadOnlyGrantSQL = `CREATE ROLE ops_readonly WITH LOGIN PASSWORD 'CHANGE_ME_STRONG_PASSWORD';
GRANT USAGE ON SCHEMA public TO ops_readonly;
GRANT SELECT ON TABLE channels, options, logs, users, tokens TO ops_readonly;
ALTER ROLE ops_readonly SET default_transaction_read_only = on;`

type newAPIDBPreflightResult struct {
	OK              bool     `json:"ok"`
	CheckedTables   int      `json:"checked_tables"`
	Issues          []string `json:"issues,omitempty"`
	MinimalGrantSQL string   `json:"minimal_grant_sql"`
}

type newAPIConnectionChannelCheck struct {
	Configured bool     `json:"configured"`
	OK         bool     `json:"ok"`
	Error      string   `json:"error,omitempty"`
	Version    string   `json:"version,omitempty"`
	TablesOK   int      `json:"tables_ok,omitempty"`
	Issues     []string `json:"issues,omitempty"`
}

type ownedSiteNewAPISnapshot struct {
	GeneratedAt         time.Time                    `json:"generated_at"`
	Source              ohlaoSourceState             `json:"source"`
	SourceMode          string                       `json:"source_mode"`
	Version             string                       `json:"version,omitempty"`
	CanWrite            bool                         `json:"can_write"`
	WriteDisabledReason string                       `json:"write_disabled_reason,omitempty"`
	SiteID              uint                         `json:"site_id"`
	SiteName            string                       `json:"site_name"`
	Summary             ownedSiteNewAPISummary       `json:"summary"`
	Channels            []ownedSiteNewAPIChannel     `json:"channels"`
	RecentUsage         []ownedSiteNewAPIRecentUsage `json:"recent_usage"`
	RecentErrors        []ownedSiteNewAPIRecentError `json:"recent_errors"`
}

type ownedSiteNewAPISummary struct {
	Customers            int64   `json:"customers"`
	ActiveCustomers      int64   `json:"active_customers"`
	TodayActiveCustomers int64   `json:"today_active_customers"`
	Channels             int64   `json:"channels"`
	ActiveChannels       int64   `json:"active_channels"`
	Tokens               int64   `json:"tokens"`
	TodayRequests        int64   `json:"today_requests"`
	TodayRevenue         float64 `json:"today_revenue"`
	TodayErrors          int64   `json:"today_errors"`
}

type ownedSiteNewAPIChannel struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Type         int64   `json:"type,omitempty"`
	Group        string  `json:"group,omitempty"`
	Status       int64   `json:"status"`
	Priority     int64   `json:"priority,omitempty"`
	Weight       int64   `json:"weight,omitempty"`
	Balance      float64 `json:"balance"`
	UsedQuota    float64 `json:"used_quota"`
	ResponseTime int64   `json:"response_time"`
	TestTime     int64   `json:"test_time,omitempty"`
	Models       string  `json:"models"`
	BaseURL      string  `json:"-"`
	Key          string  `json:"-"`
}

type ownedSiteNewAPIRecentUsage struct {
	ID          int64   `json:"id"`
	CreatedAt   int64   `json:"created_at"`
	Username    string  `json:"username"`
	Model       string  `json:"model"`
	ChannelName string  `json:"channel_name"`
	Amount      float64 `json:"amount"`
	DurationMS  int64   `json:"duration_ms"`
	Stream      bool    `json:"stream"`
}

type ownedSiteNewAPIRecentError struct {
	ID          int64  `json:"id"`
	CreatedAt   int64  `json:"created_at"`
	Username    string `json:"username"`
	Model       string `json:"model"`
	ChannelName string `json:"channel_name"`
	Content     string `json:"content"`
}

func isNewAPIFamilyOwnedSiteKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "newapi", "oneapi", "veloera":
		return true
	default:
		return false
	}
}

func normalizeNewAPISiteBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return strings.TrimRight(trimmed, "/")
	}
	path := strings.TrimRight(u.Path, "/")
	for _, suffix := range []string{"/api/status", "/api/channel", "/console/log", "/console", "/panel"} {
		if strings.HasSuffix(strings.ToLower(path), suffix) {
			path = strings.TrimRight(path[:len(path)-len(suffix)], "/")
		}
	}
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

func parseRawNewAPISiteCredential(secret string) newAPISiteCredential {
	trimmed := strings.TrimSpace(secret)
	cred := newAPISiteCredential{}
	if trimmed == "" {
		return cred
	}
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &cred); err == nil {
			cred.Mode = strings.ToLower(strings.TrimSpace(cred.Mode))
			cred.BaseURL = normalizeNewAPISiteBaseURL(cred.BaseURL)
			cred.UserID = strings.TrimSpace(cred.UserID)
			cred.AccessToken = strings.TrimSpace(cred.AccessToken)
			cred.Username = strings.TrimSpace(cred.Username)
			cred.Password = strings.TrimSpace(cred.Password)
			cred.DSN = strings.TrimSpace(cred.DSN)
		}
	} else if isLikelyNewAPIDatabaseDSN(trimmed) {
		cred.Mode = "db"
		cred.DSN = trimmed
	} else {
		cred.Mode = "api"
		if idx := strings.Index(trimmed, ":"); idx > 0 {
			left := strings.TrimSpace(trimmed[:idx])
			right := strings.TrimSpace(trimmed[idx+1:])
			if isAllDigits(left) && right != "" {
				cred.UserID = left
				cred.AccessToken = right
			} else {
				cred.AccessToken = trimmed
			}
		} else {
			cred.AccessToken = trimmed
		}
	}
	return normalizeNewAPICredentialMode(cred)
}

func normalizeNewAPICredentialMode(cred newAPISiteCredential) newAPISiteCredential {
	hasAPI := cred.HasAPIAuth()
	hasDB := cred.HasDB()
	switch {
	case hasAPI && hasDB:
		cred.Mode = "hybrid"
	case hasDB:
		cred.Mode = "db"
	case hasAPI:
		cred.Mode = "api"
	default:
		cred.Mode = ""
	}
	return cred
}

func mergeNewAPISiteSecret(existingRaw, incomingRaw string, clearAPI, clearDB bool) string {
	out := parseRawNewAPISiteCredential(existingRaw)
	if clearAPI {
		out.BaseURL = ""
		out.UserID = ""
		out.AccessToken = ""
		out.Username = ""
		out.Password = ""
	}
	if clearDB {
		out.DSN = ""
	}
	if strings.TrimSpace(incomingRaw) != "" {
		in := parseRawNewAPISiteCredential(incomingRaw)
		if in.BaseURL != "" {
			out.BaseURL = in.BaseURL
		}
		switch {
		case in.AccessToken != "":
			out.AccessToken = in.AccessToken
			if in.UserID != "" {
				out.UserID = in.UserID
			}
			out.Username = ""
			out.Password = ""
		case in.Username != "" && in.Password != "":
			out.Username = in.Username
			out.Password = in.Password
			out.AccessToken = ""
			out.UserID = ""
		case in.UserID != "" && out.AccessToken != "":
			out.UserID = in.UserID
		case in.Username != "" && out.Password != "":
			out.Username = in.Username
		}
		if in.DSN != "" {
			out.DSN = in.DSN
		}
	}
	out = normalizeNewAPICredentialMode(out)
	if out.Mode == "" {
		return ""
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return ""
	}
	return string(raw)
}

func populateOwnedSiteCredentialMeta(d *Deps, site *storage.OwnedSite) {
	if site == nil {
		return
	}
	site.CollectorSecretConfigured = site.CollectorSecretCipher != ""
	site.CollectorAPIConfigured = false
	site.CollectorDBConfigured = false
	site.CollectorAuthKind = ""
	site.CollectorUserID = ""
	site.CollectorUsername = ""
	if !isNewAPIFamilyOwnedSiteKind(site.SiteKind) || site.CollectorSecretCipher == "" || d == nil || d.Cipher == nil {
		return
	}
	decrypted, err := d.Cipher.Decrypt(site.CollectorSecretCipher)
	if err != nil {
		return
	}
	cred := parseRawNewAPISiteCredential(decrypted)
	site.CollectorAPIConfigured = cred.HasAPIAuth()
	site.CollectorDBConfigured = cred.HasDB()
	site.CollectorAuthKind = cred.AuthKind()
	site.CollectorUserID = cred.UserID
	site.CollectorUsername = cred.Username
}

func parseNewAPISiteCredential(site *storage.OwnedSite, secret string, overrideURL string) newAPISiteCredential {
	trimmed := strings.TrimSpace(secret)
	cred := parseRawNewAPISiteCredential(trimmed)

	// Backward compatibility: fallback to process-level NEWAPI_DATABASE_DSN only when per-site secret is empty.
	if cred.Mode == "" && trimmed == "" {
		if envDSN := strings.TrimSpace(os.Getenv("NEWAPI_DATABASE_DSN")); envDSN != "" {
			cred.Mode = "db"
			cred.DSN = envDSN
		}
	}

	// Precedence: explicit overrideURL (unsaved test) > site.CollectorURL > embedded secret base_url > site.URL.
	switch {
	case strings.TrimSpace(overrideURL) != "":
		cred.BaseURL = normalizeNewAPISiteBaseURL(overrideURL)
	case site != nil && strings.TrimSpace(site.CollectorURL) != "":
		cred.BaseURL = normalizeNewAPISiteBaseURL(site.CollectorURL)
	case cred.BaseURL != "":
		cred.BaseURL = normalizeNewAPISiteBaseURL(cred.BaseURL)
	case site != nil:
		cred.BaseURL = normalizeNewAPISiteBaseURL(site.URL)
	}
	return cred
}

func isLikelyPostgresDSN(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "postgres://") ||
		strings.HasPrefix(lower, "postgresql://") ||
		(strings.Contains(lower, "host=") && strings.Contains(lower, "dbname="))
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func resolveNewAPISiteCredential(d *Deps, site *storage.OwnedSite, overrideURL, overrideSecret string) (newAPISiteCredential, error) {
	secret := strings.TrimSpace(overrideSecret)
	if secret == "" && site != nil && site.CollectorSecretCipher != "" {
		if d == nil || d.Cipher == nil {
			return newAPISiteCredential{}, errors.New("cipher is not configured")
		}
		decrypted, err := d.Cipher.Decrypt(site.CollectorSecretCipher)
		if err != nil {
			return newAPISiteCredential{}, fmt.Errorf("decrypt owned site credential: %w", err)
		}
		secret = decrypted
	}
	if secret == "" && strings.TrimSpace(os.Getenv("NEWAPI_DATABASE_DSN")) != "" {
		if !activeNewAPISite(site) || d == nil || d.OwnedSites == nil {
			return newAPISiteCredential{}, errors.New("请为该站点单独配置凭据")
		}
		sites, err := d.OwnedSites.List()
		if err != nil {
			return newAPISiteCredential{}, err
		}
		for i := range sites {
			if sites[i].ID != site.ID && isNewAPIFamilyOwnedSiteKind(sites[i].SiteKind) && !ownedSiteIsPool(&sites[i]) {
				return newAPISiteCredential{}, errors.New("多 NewAPI 站点需要分别配置凭据")
			}
		}
	}
	cred := parseNewAPISiteCredential(site, secret, overrideURL)
	if cred.Mode == "" {
		return cred, errors.New("未配置该 NewAPI 实例的数据源凭据，请在编辑实例中填写 Admin API 令牌/账密或 PostgreSQL DSN")
	}
	if cred.HasAPIAuth() && cred.BaseURL == "" {
		return cred, errors.New("NewAPI 实例管理地址为空")
	}
	if (cred.Mode == "db" || cred.Mode == "hybrid") && cred.DSN == "" {
		return cred, errors.New("NewAPI 实例数据库 DSN 为空")
	}
	return cred, nil
}

func canWriteNewAPISite(cred newAPISiteCredential) (bool, string) {
	if sub2api.WriteDisabled() {
		return false, "已开启只读保护（SUB2API_SCHEDULER_WRITE_DISABLED），仅允许查看与扫描"
	}
	if !cred.HasAPIAuth() {
		return false, "当前仅配置了 PostgreSQL 只读直连；在编辑实例中补充 NewAPI Admin API 凭据后即可启用渠道启停、测速、余额刷新与推送入池"
	}
	if cred.BaseURL == "" {
		return false, "NewAPI 实例管理地址为空，无法执行管理写操作"
	}
	return true, ""
}

func runNewAPIDBPreflight(ctx context.Context, db *sql.DB) newAPIDBPreflightResult {
	grantSQL := newAPIMinimalReadOnlyGrantSQL
	if newAPIDBIsMySQL(db) {
		grantSQL = newAPIMinimalMySQLReadOnlyGrantSQL
	}
	res := newAPIDBPreflightResult{
		MinimalGrantSQL: grantSQL,
	}
	grpCol := newAPIQuoteIdent(db, "group")
	keyCol := newAPIQuoteIdent(db, "key")
	checks := []struct {
		name  string
		query string
	}{
		{name: "channels", query: fmt.Sprintf(`SELECT id, name, type, %s, status, base_url, %s, models FROM channels WHERE 1 = 0`, grpCol, keyCol)},
		{name: "options", query: fmt.Sprintf(`SELECT %s, value FROM options WHERE 1 = 0`, keyCol)},
		{name: "logs", query: `SELECT id, created_at, type, channel_id, quota, use_time FROM logs WHERE 1 = 0`},
		{name: "users", query: `SELECT id, username, status FROM users WHERE 1 = 0`},
		{name: "tokens", query: `SELECT id, status FROM tokens WHERE 1 = 0`},
	}
	for _, chk := range checks {
		rows, err := db.QueryContext(ctx, chk.query)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("表 %s 不可读：%s", chk.name, err.Error()))
			continue
		}
		_ = rows.Close()
		res.CheckedTables++
	}
	res.OK = len(res.Issues) == 0 && res.CheckedTables == len(checks)
	return res
}

func getOwnedSiteNewAPIInstanceSnapshot(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if !activeNewAPISite(site) {
		fail(c, http.StatusBadRequest, errors.New("selected site is not a NewAPI instance"))
		return
	}

	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	var snapshot ownedSiteNewAPISnapshot
	if cred.HasDB() {
		db, dbErr := openNewAPIInstanceDBForDSN(ctx, cred.DSN)
		if dbErr == nil {
			snapshot, err = loadOwnedSiteNewAPISnapshot(ctx, db, id, site.Name)
		} else {
			err = dbErr
		}
		if err == nil && cred.HasAPI() {
			snapshot.SourceMode = "hybrid"
		}
		if err != nil && cred.HasAPI() {
			client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
			snapshot, err = client.loadSnapshot(ctx, site.ID, site.Name)
		}
	} else {
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
		snapshot, err = client.loadSnapshot(ctx, site.ID, site.Name)
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return
	}
	canWrite, reason := canWriteNewAPISite(cred)
	snapshot.CanWrite = canWrite
	snapshot.WriteDisabledReason = reason
	c.JSON(http.StatusOK, gin.H{"data": snapshot})
}

type testNewAPIConnectionInput struct {
	SiteURL           string `json:"site_url"`
	CollectorURL      string `json:"collector_url"`
	CollectorSecret   string `json:"collector_secret"`
	ClearCollectorAPI bool   `json:"clear_collector_api"`
	ClearCollectorDB  bool   `json:"clear_collector_db"`
}

func testUnsavedNewAPIConnection(c *gin.Context, d *Deps) {
	var in testNewAPIConnectionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	tempSite := &storage.OwnedSite{
		Name:         "NewAPI",
		URL:          strings.TrimSpace(in.SiteURL),
		SiteKind:     "newapi",
		CollectorURL: strings.TrimSpace(in.CollectorURL),
	}
	merged := mergeNewAPISiteSecret("", in.CollectorSecret, in.ClearCollectorAPI, in.ClearCollectorDB)
	cred := parseNewAPISiteCredential(tempSite, merged, in.CollectorURL)
	if cred.Mode == "" {
		fail(c, http.StatusBadRequest, errors.New("请先填写 Admin API 凭据或 PostgreSQL 只读 DSN"))
		return
	}
	if cred.HasAPIAuth() && cred.BaseURL == "" {
		fail(c, http.StatusBadRequest, errors.New("请先填写站点域名或管理端地址"))
		return
	}
	executeNewAPIConnectionTest(c, tempSite, cred)
}

func testOwnedSiteNewAPIConnection(c *gin.Context, d *Deps) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return
	}
	if !isNewAPIFamilyOwnedSiteKind(site.SiteKind) {
		fail(c, http.StatusBadRequest, errors.New("selected site is not NewAPI"))
		return
	}
	var in testNewAPIConnectionInput
	if c.Request.ContentLength > 0 {
		_ = c.ShouldBindJSON(&in)
	}
	existingSecret := ""
	if site.CollectorSecretCipher != "" && d != nil && d.Cipher != nil {
		if decrypted, decErr := d.Cipher.Decrypt(site.CollectorSecretCipher); decErr == nil {
			existingSecret = decrypted
		}
	}
	mergedSecret := existingSecret
	if in.ClearCollectorAPI || in.ClearCollectorDB || strings.TrimSpace(in.CollectorSecret) != "" {
		mergedSecret = mergeNewAPISiteSecret(existingSecret, in.CollectorSecret, in.ClearCollectorAPI, in.ClearCollectorDB)
	}
	overrideURL := strings.TrimSpace(in.CollectorURL)
	if overrideURL == "" && strings.TrimSpace(in.SiteURL) != "" && strings.TrimSpace(site.CollectorURL) == "" {
		overrideURL = strings.TrimSpace(in.SiteURL)
	}
	cred, err := resolveNewAPISiteCredential(d, site, overrideURL, mergedSecret)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	executeNewAPIConnectionTest(c, site, cred)
}

func executeNewAPIConnectionTest(c *gin.Context, site *storage.OwnedSite, cred newAPISiteCredential) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()

	var (
		apiSnap  ownedSiteNewAPISnapshot
		dbSnap   ownedSiteNewAPISnapshot
		apiCheck = newAPIConnectionChannelCheck{Configured: cred.HasAPI()}
		dbCheck  = newAPIConnectionChannelCheck{Configured: cred.HasDB()}
	)

	if cred.HasAPI() {
		client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
		snap, apiErr := client.loadSnapshot(ctx, site.ID, site.Name)
		if apiErr != nil {
			apiCheck.Error = apiErr.Error()
		} else {
			apiCheck.OK = true
			apiCheck.Version = snap.Version
			apiSnap = snap
		}
	}
	if cred.HasDB() {
		db, dbErr := openNewAPIInstanceDBForDSN(ctx, cred.DSN)
		if dbErr != nil {
			dbCheck.Error = dbErr.Error()
		} else {
			preflight := runNewAPIDBPreflight(ctx, db)
			dbCheck.TablesOK = preflight.CheckedTables
			dbCheck.Issues = preflight.Issues
			snap, snapErr := loadOwnedSiteNewAPISnapshot(ctx, db, site.ID, site.Name)
			if snapErr != nil {
				dbCheck.Error = snapErr.Error()
			} else {
				dbCheck.OK = preflight.OK
				if !preflight.OK && len(preflight.Issues) > 0 {
					dbCheck.Error = strings.Join(preflight.Issues, "；")
				}
				dbSnap = snap
			}
		}
	}

	var primarySnap ownedSiteNewAPISnapshot
	switch {
	case dbCheck.OK && apiCheck.OK:
		primarySnap = dbSnap
		primarySnap.SourceMode = "hybrid"
		if primarySnap.Version == "" {
			primarySnap.Version = apiSnap.Version
		}
	case dbCheck.OK:
		primarySnap = dbSnap
		primarySnap.SourceMode = "db"
	case apiCheck.OK:
		primarySnap = apiSnap
		primarySnap.SourceMode = "api"
	case dbSnap.Summary.Channels > 0 || dbSnap.Summary.Customers > 0:
		primarySnap = dbSnap
		primarySnap.SourceMode = "db"
	default:
		errMsg := strings.TrimSpace(apiCheck.Error)
		if dbCheck.Error != "" {
			if errMsg != "" {
				errMsg = fmt.Sprintf("Admin API：%s；PostgreSQL：%s", errMsg, dbCheck.Error)
			} else {
				errMsg = dbCheck.Error
			}
		}
		if errMsg == "" {
			errMsg = "NewAPI 连接测试失败"
		}
		fail(c, http.StatusServiceUnavailable, errors.New(errMsg))
		return
	}

	canWrite, reason := canWriteNewAPISite(cred)
	if !apiCheck.OK {
		canWrite = false
		if apiCheck.Configured && apiCheck.Error != "" {
			reason = "Admin API 校验未通过：" + apiCheck.Error
		}
	}
	allConfiguredOK := (!apiCheck.Configured || apiCheck.OK) && (!dbCheck.Configured || dbCheck.OK)

	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"ok":                    allConfiguredOK,
		"source_mode":           primarySnap.SourceMode,
		"version":               primarySnap.Version,
		"channels":              primarySnap.Summary.Channels,
		"active_channels":       primarySnap.Summary.ActiveChannels,
		"customers":             primarySnap.Summary.Customers,
		"tokens":                primarySnap.Summary.Tokens,
		"can_write":             canWrite,
		"write_disabled_reason": reason,
		"api_check":             apiCheck,
		"db_check":              dbCheck,
		"capabilities": gin.H{
			"read_snapshot":   apiCheck.OK || dbCheck.OK,
			"auto_match_keys": dbCheck.OK,
			"write_channels":  canWrite,
			"group_ratios":    dbCheck.OK || apiCheck.OK,
		},
		"minimal_grant_sql": newAPIMinimalReadOnlyGrantSQL,
	}})
}

func toggleOwnedSiteNewAPIChannelStatus(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	channelID, err := strconv.ParseInt(strings.TrimSpace(c.Param("channelId")), 10, 64)
	if err != nil || channelID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid channelId"))
		return
	}
	var in struct {
		Status int64 `json:"status"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if in.Status != 1 && in.Status != 2 {
		fail(c, http.StatusBadRequest, errors.New("status must be 1 (enabled) or 2 (disabled)"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(15*time.Second))
	if err := client.setChannelStatus(ctx, channelID, in.Status); err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"ok":         true,
		"channel_id": channelID,
		"status":     in.Status,
	}})
}

func testOwnedSiteNewAPIChannel(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	channelID, err := strconv.ParseInt(strings.TrimSpace(c.Param("channelId")), 10, 64)
	if err != nil || channelID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid channelId"))
		return
	}
	model := strings.TrimSpace(c.Query("model"))
	if model == "" && c.Request.ContentLength > 0 {
		var in struct {
			Model string `json:"model"`
		}
		_ = c.ShouldBindJSON(&in)
		model = strings.TrimSpace(in.Model)
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(25*time.Second))
	elapsedSec, msg, err := client.testChannel(ctx, channelID, model)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"ok":           true,
		"channel_id":   channelID,
		"time_seconds": elapsedSec,
		"latency_ms":   int64(math.Round(elapsedSec * 1000)),
		"message":      msg,
	}})
}

func refreshOwnedSiteNewAPIChannelBalance(c *gin.Context, d *Deps) {
	site, cred, ok := requireWritableNewAPISite(c, d)
	if !ok {
		return
	}
	channelID, err := strconv.ParseInt(strings.TrimSpace(c.Param("channelId")), 10, 64)
	if err != nil || channelID <= 0 {
		fail(c, http.StatusBadRequest, errors.New("invalid channelId"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	client := newNewAPIAdminClient(site.ID, cred, sharedOutboundClient(20*time.Second))
	balance, msg, err := client.updateChannelBalance(ctx, channelID)
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"ok":         true,
		"channel_id": channelID,
		"balance":    balance,
		"message":    msg,
	}})
}

func requireWritableNewAPISite(c *gin.Context, d *Deps) (*storage.OwnedSite, newAPISiteCredential, bool) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return nil, newAPISiteCredential{}, false
	}
	site, err := d.OwnedSites.FindByID(id)
	if err != nil {
		fail(c, http.StatusNotFound, err)
		return nil, newAPISiteCredential{}, false
	}
	if !activeNewAPISite(site) {
		fail(c, http.StatusBadRequest, errors.New("selected site is not a NewAPI instance"))
		return nil, newAPISiteCredential{}, false
	}
	cred, err := resolveNewAPISiteCredential(d, site, "", "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, err)
		return nil, newAPISiteCredential{}, false
	}
	if target := c.GetHeader("X-OPS-Instance"); target != "" && target != ownedInstanceID(site.ID) {
		fail(c, http.StatusConflict, errors.New("已切换主站，请刷新后重试"))
		return nil, newAPISiteCredential{}, false
	}
	canWrite, reason := canWriteNewAPISite(cred)
	if !canWrite {
		fail(c, http.StatusForbidden, errors.New(reason))
		return nil, newAPISiteCredential{}, false
	}
	return site, cred, true
}

func openNewAPIInstanceDBForDSN(ctx context.Context, dsn string) (*sql.DB, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, errors.New("NewAPI instance data source is not configured")
	}
	driver, normalizedDSN, ok := parseNewAPIDatabaseDSN(dsn)
	if !ok {
		return nil, errors.New("不支持的 NewAPI 数据库连接串格式（仅支持 PostgreSQL postgres:// 或 MySQL mysql:// / user:pass@tcp(host:3306)/db）")
	}
	cacheKey := driver + "|" + normalizedDSN
	newAPIDBCache.Lock()
	if existing, ok := newAPIDBCache.pools[cacheKey]; ok && existing != nil {
		newAPIDBCache.Unlock()
		return existing, nil
	}
	newAPIDBCache.Unlock()

	db, err := sql.Open(driver, normalizedDSN)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	registerNewAPIDBDialect(db, driver)

	newAPIDBCache.Lock()
	defer newAPIDBCache.Unlock()
	if existing, ok := newAPIDBCache.pools[cacheKey]; ok && existing != nil {
		unregisterNewAPIDBDialect(db)
		_ = db.Close()
		return existing, nil
	}
	// Cap total cached pools to avoid unbounded leaks if DSNs are edited repeatedly.
	if len(newAPIDBCache.pools) >= 16 {
		for k, old := range newAPIDBCache.pools {
			unregisterNewAPIDBDialect(old)
			_ = old.Close()
			delete(newAPIDBCache.pools, k)
			break
		}
	}
	newAPIDBCache.pools[cacheKey] = db
	return db, nil
}

func loadOwnedSiteNewAPISnapshot(ctx context.Context, db *sql.DB, siteID uint, siteName string) (ownedSiteNewAPISnapshot, error) {
	out := ownedSiteNewAPISnapshot{
		GeneratedAt:  time.Now(),
		Source:       ohlaoSourceState{Connected: true},
		SourceMode:   "db",
		SiteID:       siteID,
		SiteName:     siteName,
		Channels:     []ownedSiteNewAPIChannel{},
		RecentUsage:  []ownedSiteNewAPIRecentUsage{},
		RecentErrors: []ownedSiteNewAPIRecentError{},
	}

	keyCol := newAPIQuoteIdent(db, "key")
	grpCol := newAPIQuoteIdent(db, "group")
	p1 := newAPIPlaceholder(db, 1)

	quotaPerUnit := newAPIQuotaPerUnit
	var rawUnit string
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`select coalesce(value, '') from options where %s = 'QuotaPerUnit' limit 1`, keyCol)).Scan(&rawUnit); err == nil {
		if parsed, parseErr := strconv.ParseFloat(strings.TrimSpace(rawUnit), 64); parseErr == nil && parsed > 0 {
			quotaPerUnit = parsed
		}
	}

	start := startOfShanghaiDay(time.Now()).Unix()
	if err := db.QueryRowContext(ctx, `
		select
			coalesce(sum(case when coalesce(role, 0) <> 100 and deleted_at is null then 1 else 0 end), 0),
			coalesce(sum(case when coalesce(role, 0) <> 100 and deleted_at is null and coalesce(status, 0) = 1 then 1 else 0 end), 0)
		from users
	`).Scan(&out.Summary.Customers, &out.Summary.ActiveCustomers); err != nil {
		return out, err
	}
	if err := db.QueryRowContext(ctx, `
		select count(*), coalesce(sum(case when coalesce(status, 0) = 1 then 1 else 0 end), 0) from channels
	`).Scan(&out.Summary.Channels, &out.Summary.ActiveChannels); err != nil {
		return out, err
	}
	if err := db.QueryRowContext(ctx, `
		select count(*) from tokens where deleted_at is null and coalesce(status, 0) = 1
	`).Scan(&out.Summary.Tokens); err != nil {
		return out, err
	}
	var todayQuota int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf(`
		select
			coalesce(sum(case when type = 2 then 1 else 0 end), 0),
			coalesce(sum(case when type = 2 then quota else 0 end), 0),
			coalesce(sum(case when type = 5 then 1 else 0 end), 0),
			count(distinct case when type = 2 then user_id else null end)
		from logs where created_at >= %s
	`, p1), start).Scan(&out.Summary.TodayRequests, &todayQuota, &out.Summary.TodayErrors, &out.Summary.TodayActiveCustomers); err != nil {
		return out, err
	}
	out.Summary.TodayRevenue = quotaToCurrencyWithUnit(todayQuota, quotaPerUnit)

	rows, err := db.QueryContext(ctx, fmt.Sprintf(`
		select id, coalesce(name, ''), coalesce(type, 0), coalesce(%s, ''), coalesce(status, 0),
		       coalesce(priority, 0), coalesce(weight, 0), coalesce(balance, 0), coalesce(used_quota, 0),
		       coalesce(response_time, 0), coalesce(test_time, 0), coalesce(models, ''), coalesce(base_url, '')
		from channels
		order by case when coalesce(status, 0) = 1 then 0 else 1 end asc, coalesce(priority, 0) desc, id asc
	`, grpCol))
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var item ownedSiteNewAPIChannel
		var balance float64
		var usedQuota int64
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Type, &item.Group, &item.Status,
			&item.Priority, &item.Weight, &balance, &usedQuota,
			&item.ResponseTime, &item.TestTime, &item.Models, &item.BaseURL,
		); err != nil {
			rows.Close()
			return out, err
		}
		item.Balance = balance
		item.UsedQuota = quotaToCurrencyWithUnit(usedQuota, quotaPerUnit)
		out.Channels = append(out.Channels, item)
	}
	if err := rows.Close(); err != nil {
		return out, err
	}

	usageRows, err := db.QueryContext(ctx, `
		select id, created_at, coalesce(username, ''), coalesce(model_name, ''),
		       coalesce(channel_name, ''), coalesce(quota, 0), coalesce(use_time, 0), coalesce(is_stream, false)
		from logs where type = 2 order by id desc limit 20
	`)
	if err != nil {
		return out, err
	}
	for usageRows.Next() {
		var item ownedSiteNewAPIRecentUsage
		var quota int64
		if err := usageRows.Scan(&item.ID, &item.CreatedAt, &item.Username, &item.Model, &item.ChannelName, &quota, &item.DurationMS, &item.Stream); err != nil {
			usageRows.Close()
			return out, err
		}
		item.Amount = quotaToCurrencyWithUnit(quota, quotaPerUnit)
		out.RecentUsage = append(out.RecentUsage, item)
	}
	if err := usageRows.Close(); err != nil {
		return out, err
	}

	errRows, err := db.QueryContext(ctx, `
		select id, created_at, coalesce(username, ''), coalesce(model_name, ''),
		       coalesce(channel_name, ''), coalesce(content, '')
		from logs where type = 5 order by id desc limit 20
	`)
	if err == nil {
		for errRows.Next() {
			var item ownedSiteNewAPIRecentError
			if scanErr := errRows.Scan(&item.ID, &item.CreatedAt, &item.Username, &item.Model, &item.ChannelName, &item.Content); scanErr != nil {
				break
			}
			out.RecentErrors = append(out.RecentErrors, item)
		}
		_ = errRows.Close()
	}

	sortOwnedSiteNewAPIChannels(out.Channels)
	return out, nil
}

func sortOwnedSiteNewAPIChannels(channels []ownedSiteNewAPIChannel) {
	sort.SliceStable(channels, func(i, j int) bool {
		iEnabled := channels[i].Status == 1
		jEnabled := channels[j].Status == 1
		if iEnabled != jEnabled {
			return iEnabled
		}
		if channels[i].Priority != channels[j].Priority {
			return channels[i].Priority > channels[j].Priority
		}
		if channels[i].Status != channels[j].Status {
			return channels[i].Status < channels[j].Status
		}
		return channels[i].ID < channels[j].ID
	})
}

func startOfShanghaiDay(now time.Time) time.Time {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*60*60)
	}
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

func quotaToCurrency(quota int64) float64 {
	return quotaToCurrencyWithUnit(quota, newAPIQuotaPerUnit)
}

func quotaToCurrencyWithUnit(quota int64, quotaPerUnit float64) float64 {
	if quotaPerUnit <= 0 {
		quotaPerUnit = newAPIQuotaPerUnit
	}
	return roundNewAPICurrency(float64(quota) / quotaPerUnit)
}

// ---------------- NewAPI Admin HTTP API Client ----------------

type newAPIAdminClient struct {
	siteID uint
	cred   newAPISiteCredential
	http   *http.Client
}

func newNewAPIAdminClient(siteID uint, cred newAPISiteCredential, httpClient *http.Client) *newAPIAdminClient {
	if httpClient == nil {
		httpClient = sharedOutboundClient(15 * time.Second)
	}
	return &newAPIAdminClient{
		siteID: siteID,
		cred:   cred,
		http:   httpClient,
	}
}

func (c *newAPIAdminClient) sessionCacheKey() string {
	return fmt.Sprintf("%d|%s|%s|%x", c.siteID, c.cred.BaseURL, c.cred.Username, sha256.Sum256([]byte(c.cred.Password)))
}

func (c *newAPIAdminClient) ensureSession(ctx context.Context, rejected *newAPICachedSession) (newAPICachedSession, error) {
	if c.cred.AccessToken != "" {
		return newAPICachedSession{
			AccessToken: c.cred.AccessToken,
			UserID:      c.cred.UserID,
		}, nil
	}
	if c.cred.Username == "" || c.cred.Password == "" {
		return newAPICachedSession{}, errors.New("NewAPI Admin API 缺少访问令牌或管理员账密")
	}

	if err := ctx.Err(); err != nil {
		return newAPICachedSession{}, err
	}
	key := c.sessionCacheKey()
	read := func() (newAPICachedSession, bool) {
		newAPISiteSessionCache.Lock()
		cached, found := newAPISiteSessionCache.items[key]
		newAPISiteSessionCache.Unlock()
		valid := found && cached.RetryAt.IsZero() && (rejected == nil || cached != *rejected) && (cached.ExpiresAt.IsZero() || cached.ExpiresAt.After(time.Now().Add(45*time.Second)))
		return cached, valid
	}
	if cached, valid := read(); valid {
		return cached, nil
	}
	// A delayed 401 only invalidates the session used for that request.
	// Recheck inside the flight so late readers reuse the completed refresh.
	result := newAPIAdminAuth.DoChan(key, func() (any, error) {
		cached, valid := read()
		if valid {
			return cached, nil
		}
		now := time.Now()
		if cached.RetryAt.After(now) {
			return nil, &connector.HTTPStatusErr{StatusCode: http.StatusTooManyRequests, RetryAfter: cached.RetryAt.Sub(now), Summary: "NewAPI 登录限流，请稍后重试"}
		}
		// Cancelling one page must not cancel authentication for other readers.
		authCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		var fresh newAPICachedSession
		var err error
		if cached.RefreshCookie != "" {
			fresh, err = c.refreshV1Session(authCtx, cached)
		}
		if cached.RefreshCookie == "" || connector.IsAuthRejectedError(err) {
			fresh, err = c.login(authCtx)
		}
		newAPISiteSessionCache.Lock()
		defer newAPISiteSessionCache.Unlock()
		if err != nil {
			var status *connector.HTTPStatusErr
			if errors.As(err, &status) && status.StatusCode == http.StatusTooManyRequests {
				delay := status.RetryAfter
				if delay <= 0 {
					delay = time.Minute
				}
				cached.RetryAt = time.Now().Add(delay)
				newAPISiteSessionCache.items[key] = cached
			}
			return nil, err
		}
		newAPISiteSessionCache.items[key] = fresh
		return fresh, nil
	})
	select {
	case <-ctx.Done():
		return newAPICachedSession{}, ctx.Err()
	case v := <-result:
		if v.Err != nil {
			return newAPICachedSession{}, v.Err
		}
		return v.Val.(newAPICachedSession), nil
	}
}

func (c *newAPIAdminClient) login(ctx context.Context) (newAPICachedSession, error) {
	payload, _ := json.Marshal(map[string]string{
		"username": c.cred.Username,
		"password": c.cred.Password,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cred.BaseURL+"/api/user/login", bytes.NewReader(payload))
	if err != nil {
		return newAPICachedSession{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "OPS/1.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return newAPICachedSession{}, fmt.Errorf("newapi admin login http: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return newAPICachedSession{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newAPICachedSession{}, fmt.Errorf("newapi admin login: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode, body, resp.Header))
	}
	var wrapped struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return newAPICachedSession{}, fmt.Errorf("newapi admin login decode: %w", err)
	}
	if !wrapped.Success {
		msg := strings.TrimSpace(wrapped.Message)
		if msg == "" {
			msg = "login failed"
		}
		return newAPICachedSession{}, fmt.Errorf("newapi admin login: %s", msg)
	}
	var data struct {
		ID              int64  `json:"id"`
		AccessToken     string `json:"access_token"`
		AccessExpiresAt int64  `json:"access_expires_at"`
		User            *struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	_ = json.Unmarshal(wrapped.Data, &data)
	userID := data.ID
	if userID == 0 && data.User != nil {
		userID = data.User.ID
	}
	uidStr := c.cred.UserID
	if userID > 0 {
		uidStr = strconv.FormatInt(userID, 10)
	}
	cookie := joinHTTPCookies(resp.Cookies())
	if strings.TrimSpace(data.AccessToken) != "" {
		exp := time.Now().Add(15 * time.Minute)
		if data.AccessExpiresAt > 0 {
			exp = time.Unix(data.AccessExpiresAt, 0)
		}
		return newAPICachedSession{
			AccessToken:   strings.TrimSpace(data.AccessToken),
			RefreshCookie: cookie,
			Cookie:        cookie,
			UserID:        uidStr,
			ExpiresAt:     exp,
		}, nil
	}
	if cookie == "" {
		return newAPICachedSession{}, errors.New("newapi admin login returned neither access_token nor session cookie")
	}
	return newAPICachedSession{
		Cookie:    cookie,
		UserID:    uidStr,
		ExpiresAt: time.Now().Add(6 * time.Hour),
	}, nil
}

func (c *newAPIAdminClient) refreshV1Session(ctx context.Context, prev newAPICachedSession) (newAPICachedSession, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cred.BaseURL+"/api/user/auth/refresh", strings.NewReader("{}"))
	if err != nil {
		return newAPICachedSession{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", prev.RefreshCookie)
	if prev.UserID != "" {
		req.Header.Set("New-Api-User", prev.UserID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return newAPICachedSession{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return newAPICachedSession{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newAPICachedSession{}, fmt.Errorf("newapi admin refresh: %w", connector.HTTPStatusErrorWithHeaders(resp.StatusCode, body, resp.Header))
	}
	var wrapped struct {
		Success bool `json:"success"`
		Data    struct {
			AccessToken     string `json:"access_token"`
			AccessExpiresAt int64  `json:"access_expires_at"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && !wrapped.Success {
		return newAPICachedSession{}, connector.HTTPStatusError(http.StatusUnauthorized, nil)
	} else if err != nil || strings.TrimSpace(wrapped.Data.AccessToken) == "" {
		return newAPICachedSession{}, errors.New("refresh returned invalid payload")
	}
	nextCookie := joinHTTPCookies(resp.Cookies())
	if nextCookie == "" {
		nextCookie = prev.RefreshCookie
	}
	exp := time.Now().Add(15 * time.Minute)
	if wrapped.Data.AccessExpiresAt > 0 {
		exp = time.Unix(wrapped.Data.AccessExpiresAt, 0)
	}
	return newAPICachedSession{
		AccessToken:   strings.TrimSpace(wrapped.Data.AccessToken),
		RefreshCookie: nextCookie,
		Cookie:        nextCookie,
		UserID:        prev.UserID,
		ExpiresAt:     exp,
	}, nil
}

func applyNewAPIAdminHeaders(req *http.Request, sess newAPICachedSession) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OPS/1.0")
	if tok := strings.TrimSpace(sess.AccessToken); tok != "" {
		if strings.HasPrefix(strings.ToLower(tok), "bearer ") {
			req.Header.Set("Authorization", tok)
		} else if sess.RefreshCookie != "" || strings.Count(tok, ".") == 2 || strings.HasPrefix(tok, "nap_") {
			req.Header.Set("Authorization", "Bearer "+tok)
		} else {
			req.Header.Set("Authorization", tok)
		}
	} else if sess.Cookie != "" {
		req.Header.Set("Cookie", sess.Cookie)
	}
	if strings.TrimSpace(sess.UserID) != "" {
		req.Header.Set("New-Api-User", strings.TrimSpace(sess.UserID))
	}
}

func joinHTTPCookies(cookies []*http.Cookie) string {
	if len(cookies) == 0 {
		return ""
	}
	parts := make([]string, 0, len(cookies))
	for _, ck := range cookies {
		parts = append(parts, ck.Name+"="+ck.Value)
	}
	return strings.Join(parts, "; ")
}

type newAPIAdminEnvelope struct {
	Code    json.RawMessage `json:"code,omitempty"`
	Balance *float64        `json:"balance,omitempty"`
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Time    float64         `json:"time,omitempty"`
}

func (c *newAPIAdminClient) doJSON(ctx context.Context, method, path string, payload any, auth bool) (int, newAPIAdminEnvelope, error) {
	return c.requestJSON(ctx, method, path, payload, auth, nil)
}

// Non-nil proof marks a single-use exchange. Never redirect or retry a code or proof.
func (c *newAPIAdminClient) requestJSON(ctx context.Context, method, path string, payload any, auth bool, proof *string) (int, newAPIAdminEnvelope, error) {
	var sess newAPICachedSession
	var err error
	if auth {
		sess, err = c.ensureSession(ctx, nil)
		if err != nil {
			return 0, newAPIAdminEnvelope{}, err
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		var bodyReader io.Reader
		if payload != nil {
			raw, mErr := json.Marshal(payload)
			if mErr != nil {
				return 0, newAPIAdminEnvelope{}, mErr
			}
			bodyReader = bytes.NewReader(raw)
		}
		req, rErr := http.NewRequestWithContext(ctx, method, c.cred.BaseURL+path, bodyReader)
		if rErr != nil {
			return 0, newAPIAdminEnvelope{}, rErr
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth {
			applyNewAPIAdminHeaders(req, sess)
		} else {
			req.Header.Set("Accept", "application/json")
			req.Header.Set("User-Agent", "OPS/1.0")
		}
		client := c.http
		if proof != nil {
			if *proof != "" {
				req.Header.Set("X-Security-Proof", *proof)
			}
			once := *client
			once.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			client = &once
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			return 0, newAPIAdminEnvelope{}, doErr
		}
		rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return resp.StatusCode, newAPIAdminEnvelope{}, readErr
		}
		if auth && proof == nil && attempt == 0 && resp.StatusCode == http.StatusUnauthorized && c.cred.AccessToken == "" {
			refreshed, refErr := c.ensureSession(ctx, &sess)
			if refErr != nil {
				return resp.StatusCode, newAPIAdminEnvelope{}, refErr
			}
			sess = refreshed
			continue
		}
		var env newAPIAdminEnvelope
		if uErr := json.Unmarshal(rawBody, &env); uErr != nil {
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return resp.StatusCode, env, fmt.Errorf("HTTP %d: %s", resp.StatusCode, trimBodyForError(rawBody))
			}
			return resp.StatusCode, env, fmt.Errorf("decode %s: %w", path, uErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := strings.TrimSpace(env.Message)
			if msg == "" {
				msg = trimBodyForError(rawBody)
			}
			return resp.StatusCode, env, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
		}
		if !env.Success {
			msg := strings.TrimSpace(env.Message)
			if msg == "" {
				msg = "request returned success=false"
			}
			return resp.StatusCode, env, errors.New(msg)
		}
		return resp.StatusCode, env, nil
	}
	return 0, newAPIAdminEnvelope{}, errors.New("newapi admin request failed")
}

func (c *newAPIAdminClient) fetchStatus(ctx context.Context) (float64, string) {
	unit, version, _ := c.statusUnit(ctx)
	return unit, version
}

func (c *newAPIAdminClient) statusUnit(ctx context.Context) (float64, string, bool) {
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/status", nil, false)
	var st struct {
		QuotaPerUnit float64 `json:"quota_per_unit"`
		Version      string  `json:"version"`
	}
	if err != nil || json.Unmarshal(env.Data, &st) != nil || st.QuotaPerUnit <= 0 {
		return newAPIQuotaPerUnit, strings.TrimSpace(st.Version), false
	}
	return st.QuotaPerUnit, strings.TrimSpace(st.Version), true
}

func (c *newAPIAdminClient) listChannels(ctx context.Context, quotaPerUnit float64) ([]ownedSiteNewAPIChannel, error) {
	type rawCh struct {
		ID           int64   `json:"id"`
		Name         string  `json:"name"`
		Type         int64   `json:"type"`
		Group        string  `json:"group"`
		Status       int64   `json:"status"`
		Priority     int64   `json:"priority"`
		Weight       int64   `json:"weight"`
		Balance      float64 `json:"balance"`
		UsedQuota    int64   `json:"used_quota"`
		ResponseTime int64   `json:"response_time"`
		TestTime     int64   `json:"test_time"`
		Models       string  `json:"models"`
		BaseURL      string  `json:"base_url"`
		Key          string  `json:"key"`
	}
	const pageSize = 100
	const maxPages = 20
	seen := make(map[int64]bool)
	out := make([]ownedSiteNewAPIChannel, 0, 32)
	for page := 1; page <= maxPages; page++ {
		_, env, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/channel/?p=%d&page_size=%d", page, pageSize), nil, true)
		if err != nil {
			return nil, fmt.Errorf("fetch newapi channels: %w", err)
		}
		var rows []rawCh
		var total int64
		trimmed := strings.TrimSpace(string(env.Data))
		if strings.HasPrefix(trimmed, "[") {
			if err := json.Unmarshal(env.Data, &rows); err != nil {
				return nil, fmt.Errorf("decode channels array: %w", err)
			}
		} else {
			var paged struct {
				Items []rawCh `json:"items"`
				Total int64   `json:"total"`
			}
			if err := json.Unmarshal(env.Data, &paged); err != nil {
				return nil, fmt.Errorf("decode channels page: %w", err)
			}
			rows = paged.Items
			total = paged.Total
		}
		if rows == nil || (len(rows) == 0 && int64(len(out)) < total) {
			return nil, errors.New("NewAPI 渠道列表不完整")
		}
		if len(rows) == 0 {
			break
		}
		newCount := 0
		for _, r := range rows {
			if r.ID > 0 {
				if seen[r.ID] {
					continue
				}
				seen[r.ID] = true
			}
			newCount++
			out = append(out, ownedSiteNewAPIChannel{
				ID:           r.ID,
				Name:         strings.TrimSpace(r.Name),
				Type:         r.Type,
				Group:        strings.TrimSpace(r.Group),
				Status:       r.Status,
				Priority:     r.Priority,
				Weight:       r.Weight,
				Balance:      r.Balance,
				UsedQuota:    quotaToCurrencyWithUnit(r.UsedQuota, quotaPerUnit),
				ResponseTime: r.ResponseTime,
				TestTime:     r.TestTime,
				Models:       strings.TrimSpace(r.Models),
				BaseURL:      strings.TrimSpace(r.BaseURL),
				Key:          strings.TrimSpace(r.Key),
			})
		}
		if newCount == 0 {
			return nil, errors.New("NewAPI 渠道分页重复")
		}
		if (total == 0 && len(rows) < pageSize) || (total > 0 && int64(len(out)) >= total) {
			break
		}
		if page == maxPages {
			return nil, errors.New("NewAPI 渠道列表不完整")
		}
	}
	sortOwnedSiteNewAPIChannels(out)
	return out, nil
}

func (c *newAPIAdminClient) fetchUsersSummary(ctx context.Context) (total int64, active int64) {
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/user/?p=1&page_size=100", nil, true)
	if err != nil {
		return 0, 0
	}
	type rawUser struct {
		ID     int64 `json:"id"`
		Role   int64 `json:"role"`
		Status int64 `json:"status"`
	}
	var items []rawUser
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		_ = json.Unmarshal(env.Data, &items)
		total = int64(len(items))
	} else {
		var paged struct {
			Items []rawUser `json:"items"`
			Total int64     `json:"total"`
		}
		_ = json.Unmarshal(env.Data, &paged)
		items = paged.Items
		total = paged.Total
	}
	if total == 0 && len(items) > 0 {
		total = int64(len(items))
	}
	nonRootTotal := int64(0)
	nonRootActive := int64(0)
	for _, u := range items {
		if u.Role == 100 {
			continue
		}
		nonRootTotal++
		if u.Status == 1 {
			nonRootActive++
		}
	}
	if int64(len(items)) >= total {
		return nonRootTotal, nonRootActive
	}
	// When total > 100, subtract root (if present on page 1) for customer count and keep active count bounded.
	rootSeen := int64(len(items)) - nonRootTotal
	customers := total - rootSeen
	if customers < 0 {
		customers = total
	}
	return customers, nonRootActive
}

func (c *newAPIAdminClient) fetchTokensCount(ctx context.Context) int64 {
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/token/?p=1&size=1&page_size=1", nil, true)
	if err != nil {
		return 0
	}
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		var items []json.RawMessage
		if json.Unmarshal(env.Data, &items) == nil {
			return int64(len(items))
		}
		return 0
	}
	var paged struct {
		Items []json.RawMessage `json:"items"`
		Total int64             `json:"total"`
	}
	if json.Unmarshal(env.Data, &paged) == nil {
		if paged.Total > 0 {
			return paged.Total
		}
		return int64(len(paged.Items))
	}
	return 0
}

type newAPIAdminLogRow struct {
	ID               int64  `json:"id"`
	UserID           int64  `json:"user_id"`
	CreatedAt        int64  `json:"created_at"`
	Type             int64  `json:"type"`
	Content          string `json:"content"`
	Username         string `json:"username"`
	ModelName        string `json:"model_name"`
	ChannelID        int64  `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	Group            string `json:"group"`
	Quota            int64  `json:"quota"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	UseTime          int64  `json:"use_time"`
	IsStream         bool   `json:"is_stream"`
}

// Both the recent and paginated log APIs may return channel instead of channel_id.
func (r *newAPIAdminLogRow) UnmarshalJSON(data []byte) error {
	type row newAPIAdminLogRow
	var v struct {
		row
		Channel int64 `json:"channel"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*r = newAPIAdminLogRow(v.row)
	if r.ChannelID == 0 {
		r.ChannelID = v.Channel
	}
	return nil
}

func (c *newAPIAdminClient) fetchLogStatQuota(ctx context.Context, startUnix, endUnix int64) int64 {
	path := fmt.Sprintf("/api/log/stat?type=2&start_timestamp=%d&end_timestamp=%d", startUnix, endUnix)
	_, env, err := c.doJSON(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		path = fmt.Sprintf("/api/log/stat?type=0&start_timestamp=%d&end_timestamp=%d", startUnix, endUnix)
		_, env, err = c.doJSON(ctx, http.MethodGet, path, nil, true)
		if err != nil {
			return 0
		}
	}
	var stat struct {
		Quota float64 `json:"quota"`
	}
	if json.Unmarshal(env.Data, &stat) == nil && stat.Quota > 0 {
		return int64(math.Round(stat.Quota))
	}
	return 0
}

func (c *newAPIAdminClient) fetchLogs(ctx context.Context, logType int, startUnix, endUnix int64, pageSize int) ([]newAPIAdminLogRow, int64, error) {
	params := url.Values{}
	params.Set("p", "1")
	params.Set("page_size", strconv.Itoa(pageSize))
	params.Set("size", strconv.Itoa(pageSize))
	params.Set("type", strconv.Itoa(logType))
	if startUnix > 0 {
		params.Set("start_timestamp", strconv.FormatInt(startUnix, 10))
	}
	if endUnix > 0 {
		params.Set("end_timestamp", strconv.FormatInt(endUnix, 10))
	}
	_, env, err := c.doJSON(ctx, http.MethodGet, "/api/log/?"+params.Encode(), nil, true)
	if err != nil {
		return nil, 0, err
	}
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		var rows []newAPIAdminLogRow
		if err := json.Unmarshal(env.Data, &rows); err != nil {
			return nil, 0, err
		}
		return rows, int64(len(rows)), nil
	}
	var paged struct {
		Items []newAPIAdminLogRow `json:"items"`
		Total int64               `json:"total"`
	}
	if err := json.Unmarshal(env.Data, &paged); err != nil {
		return nil, 0, err
	}
	total := paged.Total
	if total == 0 && len(paged.Items) > 0 {
		total = int64(len(paged.Items))
	}
	return paged.Items, total, nil
}

func (c *newAPIAdminClient) loadSnapshot(ctx context.Context, siteID uint, siteName string) (ownedSiteNewAPISnapshot, error) {
	quotaPerUnit, version := c.fetchStatus(ctx)
	channels, err := c.listChannels(ctx, quotaPerUnit)
	if err != nil {
		return ownedSiteNewAPISnapshot{}, err
	}

	out := ownedSiteNewAPISnapshot{
		GeneratedAt:  time.Now(),
		Source:       ohlaoSourceState{Connected: true},
		SourceMode:   "api",
		Version:      version,
		SiteID:       siteID,
		SiteName:     siteName,
		Channels:     channels,
		RecentUsage:  []ownedSiteNewAPIRecentUsage{},
		RecentErrors: []ownedSiteNewAPIRecentError{},
	}
	out.Summary.Channels = int64(len(channels))
	for _, ch := range channels {
		if ch.Status == 1 {
			out.Summary.ActiveChannels++
		}
	}

	out.Summary.Customers, out.Summary.ActiveCustomers = c.fetchUsersSummary(ctx)
	out.Summary.Tokens = c.fetchTokensCount(ctx)

	now := time.Now()
	startUnix := startOfShanghaiDay(now).Unix()
	endUnix := now.Unix()

	todayQuota := c.fetchLogStatQuota(ctx, startUnix, endUnix)
	out.Summary.TodayRevenue = quotaToCurrencyWithUnit(todayQuota, quotaPerUnit)

	todayUsageRows, todayReqs, usageErr := c.fetchLogs(ctx, 2, startUnix, endUnix, 20)
	if usageErr == nil {
		out.Summary.TodayRequests = todayReqs
		activeUsers := make(map[string]bool)
		for _, r := range todayUsageRows {
			if r.UserID > 0 {
				activeUsers[strconv.FormatInt(r.UserID, 10)] = true
			} else if strings.TrimSpace(r.Username) != "" {
				activeUsers[strings.TrimSpace(r.Username)] = true
			}
		}
		out.Summary.TodayActiveCustomers = int64(len(activeUsers))
		if todayQuota == 0 && len(todayUsageRows) > 0 {
			var sumQ int64
			for _, r := range todayUsageRows {
				sumQ += r.Quota
			}
			out.Summary.TodayRevenue = quotaToCurrencyWithUnit(sumQ, quotaPerUnit)
		}
	}

	recentUsageRows := todayUsageRows
	if len(recentUsageRows) == 0 {
		if fallbackRows, _, err2 := c.fetchLogs(ctx, 2, 0, 0, 20); err2 == nil {
			recentUsageRows = fallbackRows
		}
	}
	for _, r := range recentUsageRows {
		out.RecentUsage = append(out.RecentUsage, ownedSiteNewAPIRecentUsage{
			ID:          r.ID,
			CreatedAt:   r.CreatedAt,
			Username:    strings.TrimSpace(r.Username),
			Model:       strings.TrimSpace(r.ModelName),
			ChannelName: strings.TrimSpace(r.ChannelName),
			Amount:      quotaToCurrencyWithUnit(r.Quota, quotaPerUnit),
			DurationMS:  r.UseTime,
			Stream:      r.IsStream,
		})
	}

	todayErrRows, todayErrTotal, errLogErr := c.fetchLogs(ctx, 5, startUnix, endUnix, 20)
	if errLogErr == nil {
		out.Summary.TodayErrors = todayErrTotal
	}
	recentErrRows := todayErrRows
	if len(recentErrRows) == 0 {
		if fallbackErrs, _, err2 := c.fetchLogs(ctx, 5, 0, 0, 20); err2 == nil {
			recentErrRows = fallbackErrs
		}
	}
	for _, r := range recentErrRows {
		out.RecentErrors = append(out.RecentErrors, ownedSiteNewAPIRecentError{
			ID:          r.ID,
			CreatedAt:   r.CreatedAt,
			Username:    strings.TrimSpace(r.Username),
			Model:       strings.TrimSpace(r.ModelName),
			ChannelName: strings.TrimSpace(r.ChannelName),
			Content:     strings.TrimSpace(r.Content),
		})
	}
	return out, nil
}

func (c *newAPIAdminClient) setChannelStatus(ctx context.Context, channelID, status int64) error {
	// NewAPI v1.0+: POST /api/channel/{id}/status with {"status": 1|2}
	code, _, err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/api/channel/%d/status", channelID), map[string]any{
		"status": status,
	}, true)
	if err == nil {
		return nil
	}
	// Legacy NewAPI v0.x fallback: PUT /api/channel/ with {"id": id, "status": status}
	if code == http.StatusNotFound || code == http.StatusMethodNotAllowed || code == http.StatusBadRequest {
		_, _, fallbackErr := c.doJSON(ctx, http.MethodPut, "/api/channel/", map[string]any{
			"id":     channelID,
			"status": status,
		}, true)
		if fallbackErr == nil {
			return nil
		}
		return fmt.Errorf("toggle channel status failed (v1=%v; legacy=%v)", err, fallbackErr)
	}
	return err
}

func (c *newAPIAdminClient) testChannel(ctx context.Context, channelID int64, model string) (float64, string, error) {
	path := fmt.Sprintf("/api/channel/test/%d", channelID)
	if strings.TrimSpace(model) != "" {
		path += "?model=" + url.QueryEscape(strings.TrimSpace(model))
	}
	_, env, err := c.doJSON(ctx, http.MethodGet, path, nil, true)
	if err != nil {
		return 0, "", err
	}
	return env.Time, strings.TrimSpace(env.Message), nil
}

func (c *newAPIAdminClient) updateChannelBalance(ctx context.Context, channelID int64) (float64, string, error) {
	_, env, err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/api/channel/update_balance/%d", channelID), nil, true)
	if err != nil {
		return 0, "", err
	}
	// Current NewAPI returns a top-level balance. Older versions use data or data.balance.
	balance := env.Balance
	if balance == nil && len(env.Data) > 0 {
		var obj struct {
			Balance *float64 `json:"balance"`
		}
		if json.Unmarshal(env.Data, &obj) == nil {
			balance = obj.Balance
		} else if err := json.Unmarshal(env.Data, &balance); err != nil {
			return 0, "", errors.New("NewAPI 返回的余额格式无效")
		}
	}
	if balance == nil {
		return 0, "", errors.New("NewAPI 未返回渠道余额")
	}
	return *balance, strings.TrimSpace(env.Message), nil
}

func attachBootstrapNewAPICredentials(d *Deps, siteURL, username, password, accessToken string) {
	if d == nil || d.OwnedSites == nil || d.Cipher == nil {
		return
	}
	sites, err := d.OwnedSites.List()
	if err != nil {
		return
	}
	targetBase := normalizeNewAPISiteBaseURL(siteURL)
	for i := range sites {
		s := sites[i]
		if !activeNewAPISite(&s) || s.SiteKind != "newapi" || normalizeNewAPISiteBaseURL(s.URL) != targetBase {
			continue
		}
		if s.CollectorSecretCipher != "" {
			return
		}
		cred := newAPISiteCredential{
			Mode:    "api",
			BaseURL: normalizeNewAPISiteBaseURL(siteURL),
		}
		if strings.TrimSpace(accessToken) != "" {
			cred.UserID = strings.TrimSpace(username)
			cred.AccessToken = strings.TrimSpace(accessToken)
		} else if strings.TrimSpace(username) != "" && strings.TrimSpace(password) != "" {
			cred.Username = strings.TrimSpace(username)
			cred.Password = strings.TrimSpace(password)
		} else {
			return
		}
		raw, err := json.Marshal(cred)
		if err != nil {
			return
		}
		enc, err := d.Cipher.Encrypt(string(raw))
		if err != nil {
			return
		}
		s.CollectorURL = cred.BaseURL
		s.CollectorSecretCipher = enc
		s.CollectorEnabled = true
		_ = d.OwnedSites.Update(&s)
		return
	}
}
