package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/newapiadmin"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

const newAPIQuotaPerUnit = 500000.0

var newAPIDBPool = newapiadmin.NewDBPoolCache()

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
	} else if newapiadmin.IsLikelyDatabaseDSN(trimmed) {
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
		if envDSN := config.NewAPIDatabaseDSNEnv(); envDSN != "" {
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
	return newapiadmin.IsLikelyPostgresDSN(raw)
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
	if secret == "" && config.NewAPIDatabaseDSNEnv() != "" {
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
	if newapiadmin.IsMySQL(db) {
		grantSQL = newapiadmin.MinimalMySQLReadOnlyGrantSQL
	}
	res := newAPIDBPreflightResult{
		MinimalGrantSQL: grantSQL,
	}
	grpCol := newapiadmin.QuoteIdent(db, "group")
	keyCol := newapiadmin.QuoteIdent(db, "key")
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
	return newAPIDBPool.Open(ctx, dsn)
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

	keyCol := newapiadmin.QuoteIdent(db, "key")
	grpCol := newapiadmin.QuoteIdent(db, "group")
	p1 := newapiadmin.Placeholder(db, 1)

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

func quotaToCurrencyWithUnit(quota int64, quotaPerUnit float64) float64 {
	if quotaPerUnit <= 0 {
		quotaPerUnit = newAPIQuotaPerUnit
	}
	return roundNewAPICurrency(float64(quota) / quotaPerUnit)
}
