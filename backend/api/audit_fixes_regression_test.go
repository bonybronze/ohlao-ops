package api

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/outbound"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

func newAuditTestDeps(t *testing.T) *Deps {
	t.Helper()
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   filepath.Join(t.TempDir(), "audit-fixes.db"),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	cipher, err := crypto.NewCipher("12345678901234567890123456789012")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.Save(cfgPath, &config.Config{App: config.AppConfig{Title: "OPS"}}); err != nil {
		t.Fatalf("save config: %v", err)
	}
	rt := runtimeconfig.New(cfgPath, "12345678901234567890123456789012", nil, nil, nil, nil, nil, nil, config.ProxyConfig{}, config.UpstreamConfig{}, nil)

	return &Deps{
		DB:         db,
		Cipher:     cipher,
		Channels:   storage.NewChannels(db),
		Rates:      storage.NewRates(db),
		Notifies:   storage.NewNotifications(db),
		Captchas:   storage.NewCaptchas(db),
		OwnedSites: storage.NewOwnedSites(db),
		Runtime:    rt,
	}
}

func TestVersionFetchSSRFAndTokenHostGuard(t *testing.T) {
	t.Setenv(githubTokenEnv, "ghp_super_secret_token")

	// 1. SSRF URL blocked before dialing when private targets are disallowed.
	func() {
		defer outbound.SetAllowPrivateTargetsForTest(false)()
		if _, _, err := fetchLatestGitHubRelease(context.Background(), githubReleaseClient, "http://127.0.0.1:8080/releases/latest", defaultGitHubRepoURL); err == nil {
			t.Fatal("expected SSRF error for loopback latestReleaseURL")
		}
	}()

	// 2. Non-api.github.com host MUST NOT receive Authorization header with OPS_GITHUB_TOKEN.
	defer SetAllowPrivateOutboundForTest(true)()
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.3","html_url":"https://example.com/v1.2.3"}`))
	}))
	defer srv.Close()

	tag, _, err := fetchLatestGitHubRelease(context.Background(), srv.Client(), srv.URL, defaultGitHubRepoURL)
	if err != nil || tag != "v1.2.3" {
		t.Fatalf("fetchLatestGitHubRelease = (%q, %v), want v1.2.3", tag, err)
	}
	if gotAuth != "" {
		t.Fatalf("OPS_GITHUB_TOKEN leaked to non-api.github.com host: Authorization=%q", gotAuth)
	}
}

func TestSettingsLatestReleaseURLAndCaptchaEndpointRejectSSRF(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer outbound.SetAllowPrivateTargetsForTest(false)()

	d := newAuditTestDeps(t)
	r := gin.New()
	apiGroup := r.Group("/api")
	registerSettings(apiGroup, d)
	registerCaptchas(apiGroup, d)

	// Settings rejects SSRF latestReleaseURL.
	badSettings := `{"app":{"title":"OPS","latestReleaseURL":"http://169.254.169.254/latest/meta-data"}}`
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/settings/config", bytes.NewBufferString(badSettings)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT /api/settings/config with SSRF latestReleaseURL = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// Captcha create rejects SSRF endpoint.
	badCaptcha := `{"name":"c1","type":"2captcha","api_key":"k","endpoint":"http://127.0.0.1:9999","enabled":true}`
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/captcha-configs", bytes.NewBufferString(badCaptcha)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/captcha-configs with SSRF endpoint = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// Captcha create accepts valid public endpoint, then update rejects SSRF endpoint.
	goodCaptcha := `{"name":"c1","type":"2captcha","api_key":"k","endpoint":"https://api.2captcha.com","enabled":true}`
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/captcha-configs", bytes.NewBufferString(goodCaptcha)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST valid captcha = %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/captcha-configs/1", bytes.NewBufferString(badCaptcha)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT /api/captcha-configs/1 with SSRF endpoint = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestResolveEffectiveRatioAppliesRechargeCostFactor(t *testing.T) {
	d := newAuditTestDeps(t)
	mul := 2.0 // recharge multiplier 2.0 in "divide" mode -> cost factor 0.5
	ch := storage.Channel{
		Name:                   "up-div",
		Type:                   storage.ChannelTypeSub2API,
		SiteURL:                "https://up.example.com",
		DiscountRate:           0.8,
		RechargeMultiplier:     &mul,
		RechargeMultiplierMode: "divide",
	}
	if err := d.Channels.Create(&ch); err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Create(&storage.RateSnapshot{
		ChannelID:  ch.ID,
		ModelName:  "vip",
		Ratio:      1.0,
		LastSeenAt: time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}

	// With defaultQuotaCNY == localQuotaCNY (both 1.0 unless configured), factor = qRate/localQuotaCNY * RechargeCostFactor.
	defaultQuotaCNY, localQuotaCNY, _ := ohlaoQuotaExchangeRates()
	qRate := effectiveChannelQuotaCNYRate(ch, defaultQuotaCNY)
	wantBase := effectiveChannelDiscountRate(ch.DiscountRate)
	if localQuotaCNY > 0 {
		wantBase = qRate / localQuotaCNY
	}
	want := math.Round(1.0*wantBase*0.5*10000) / 10000

	got := resolveEffectiveRatioForUpstreamGroup(d, ch, "vip")
	if got == nil || math.Abs(*got-want) > 1e-6 {
		t.Fatalf("resolveEffectiveRatioForUpstreamGroup = %v, want %v", got, want)
	}
}

func TestNewAPIAnalyticsProportionalRecordedCostAllocation(t *testing.T) {
	d := newAuditTestDeps(t)
	site := &storage.OwnedSite{
		Name:     "site-a",
		SiteKind: "newapi",
		URL:      "https://newapi.example.com",
		Enabled:  true,
	}
	if err := d.OwnedSites.Create(site); err != nil {
		t.Fatal(err)
	}
	opsCh := storage.Channel{
		InstanceID:   ownedInstanceID(site.ID),
		Name:         "shared-upstream",
		Type:         storage.ChannelTypeNewAPI,
		SiteURL:      "https://upstream-shared.example.com",
		DiscountRate: 0.5,
	}
	if err := d.Channels.Create(&opsCh); err != nil {
		t.Fatal(err)
	}
	date := "2026-12-01"
	if err := d.DB.Create(&storage.ChannelCostDaily{
		ChannelID: opsCh.ID,
		CostDate:  date,
		Cost:      20.0, // 20.0 * DiscountRate(0.5) = 10.0 recorded daily cost
	}).Error; err != nil {
		t.Fatal(err)
	}

	raw := rawNewAPIAnalysisData{
		SourceMode:   "db",
		QuotaPerUnit: 500000,
		Channels: []ownedSiteNewAPIChannel{
			{ID: 101, Name: "NewAPI-A", BaseURL: "https://upstream-shared.example.com", Status: 1},
			{ID: 102, Name: "NewAPI-B", BaseURL: "https://upstream-shared.example.com", Status: 1},
		},
		// Intentional reverse order to verify deterministic sorting & allocation.
		Rows: []rawNewAPIUsageDayChan{
			{Date: date, ChannelID: 102, ChannelName: "NewAPI-B", CustomerQuota: 1500000, Requests: 30}, // $3 nominal (75%)
			{Date: date, ChannelID: 101, ChannelName: "NewAPI-A", CustomerQuota: 500000, Requests: 10},  // $1 nominal (25%)
		},
	}
	dr := newAPIAnalyticsDateRange{
		Key:        "custom",
		Label:      date,
		StartDate:  date,
		EndDate:    date,
		DateLabels: []string{date},
	}
	resp := buildOwnedSiteNewAPIAnalysis(context.Background(), d, site, dr, raw)
	if len(resp.Daily) != 1 {
		t.Fatalf("expected 1 daily row, got %d", len(resp.Daily))
	}
	if math.Abs(resp.Daily[0].UpstreamCost-10.0) > 1e-6 {
		t.Fatalf("daily upstream cost = %v, want 10.0 (no double counting)", resp.Daily[0].UpstreamCost)
	}
	byChan := map[int64]float64{}
	for _, cp := range resp.Channels {
		byChan[cp.ChannelID] = cp.UpstreamCost
	}
	if math.Abs(byChan[101]-2.5) > 1e-6 || math.Abs(byChan[102]-7.5) > 1e-6 {
		t.Fatalf("expected proportional split (2.5 / 7.5), got ch101=%v ch102=%v", byChan[101], byChan[102])
	}
}

func TestNotificationsValidateAndMergeSecretsOnUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer outbound.SetAllowPrivateTargetsForTest(false)()

	d := newAuditTestDeps(t)
	r := gin.New()
	registerNotifications(r.Group("/api"), d)

	// 1. Create rejects invalid config via notify.Build (e.g. SSRF webhook URL or missing fields).
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/channels", bytes.NewBufferString(
		`{"name":"bad-hook","type":"webhook","config":"{\"url\":\"http://127.0.0.1:8080/hook\"}","enabled":true}`,
	)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid webhook = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// 2. Create valid Telegram channel, then update chat_id with blank bot_token -> stored bot_token preserved!
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/notifications/channels", bytes.NewBufferString(
		`{"name":"tg","type":"telegram","config":"{\"bot_token\":\"123456:SECRET_TOKEN\",\"chat_id\":\"1001\"}","enabled":true}`,
	)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST valid telegram = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/notifications/channels/1", bytes.NewBufferString(
		`{"name":"tg-renamed","type":"telegram","config":"{\"bot_token\":\"\",\"chat_id\":\"2002\"}","enabled":true}`,
	)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT partial telegram = %d: %s", rec.Code, rec.Body.String())
	}

	stored, err := d.Notifies.FindChannel(1)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := d.Cipher.Decrypt(stored.ConfigCipher)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["bot_token"] != "123456:SECRET_TOKEN" || cfg["chat_id"] != "2002" {
		t.Fatalf("partial edit wiped secret or failed merge: %+v", cfg)
	}
}

func TestAutopilotOverviewExposesApplyingAndRollbackValidatesBeforeMutating(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d := newAuditTestDeps(t)

	// Seed an "applying" action + a "pending" action and confirm overview exposes both in PendingActions.
	applying := storage.OHLaoAutopilotAction{
		Kind:     "rebalance_group_priority",
		Status:   "applying",
		Severity: "p0",
		Title:    "半写入待核对",
	}
	pending := storage.OHLaoAutopilotAction{
		Kind:     autopilotKindPriorityInverted,
		Status:   autopilotStatusPending,
		Severity: "p1",
		Title:    "普通待办",
	}
	if err := d.DB.Create(&applying).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/overview", func(c *gin.Context) { ohlaoGetAutopilotOverview(c, d) })
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/overview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data ohlaoAutopilotOverview `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data.PendingActions) != 2 || resp.Data.PendingActions[0].Status != "applying" {
		t.Fatalf("expected applying action exposed first in PendingActions, got %+v", resp.Data.PendingActions)
	}

	// Verify rollback pre-mutation validation (missing ExtendedWriter for sync_account_cost) does NOT strand status="applying".
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	fakeDB := sql.OpenDB(&staticSingleFloatConnector{val: 0.25})
	defer fakeDB.Close()

	oldOpen := autopilotOpenSub2DB
	oldWriter := autopilotNewSub2Writer
	autopilotOpenSub2DB = func(context.Context) (*sql.DB, error) { return fakeDB, nil }
	autopilotNewSub2Writer = func() sub2api.Writer { return nonExtendedWriterStub{} }
	t.Cleanup(func() {
		autopilotOpenSub2DB = oldOpen
		autopilotNewSub2Writer = oldWriter
	})

	act := storage.OHLaoAutopilotAction{
		Kind:              autopilotKindCostSynced,
		Status:            autopilotStatusAutoApplied,
		CanRollback:       true,
		AccountID:         99,
		ActionPayloadJSON: `{"op":"sync_account_cost","account_id":99}`,
		BeforeJSON:        `{"rate_multiplier":0.10}`,
		AfterJSON:         `{"rate_multiplier":0.25}`,
	}
	if err := d.DB.Create(&act).Error; err != nil {
		t.Fatal(err)
	}
	r.POST("/actions/:id/rollback", func(c *gin.Context) { ohlaoRollbackAutopilotAction(c, d) })
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/actions/3/rollback", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when writer is not ExtendedWriter, got %d: %s", rec.Code, rec.Body.String())
	}
	var reloaded storage.OHLaoAutopilotAction
	if err := d.DB.First(&reloaded, act.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != autopilotStatusAutoApplied {
		t.Fatalf("pre-mutation rollback validation failure stranded status=%q (want %q)", reloaded.Status, autopilotStatusAutoApplied)
	}
}

type nonExtendedWriterStub struct{}

func (nonExtendedWriterStub) Mode() string { return "stub" }
func (nonExtendedWriterStub) SetAccountSchedulable(context.Context, int64, bool, string) (*sub2api.AccountSchedulableResult, error) {
	return nil, nil
}
func (nonExtendedWriterStub) SetAccountActive(context.Context, int64, bool, string) (*sub2api.AccountActiveResult, error) {
	return nil, nil
}
func (nonExtendedWriterStub) SetAccountPriority(context.Context, int64, int64, string) (*sub2api.AccountPriorityResult, error) {
	return nil, nil
}
func (nonExtendedWriterStub) SetAccountTempPause(context.Context, int64, time.Time, string) error {
	return nil
}
func (nonExtendedWriterStub) ClearAccountAutoPause(context.Context, int64, string) (bool, error) {
	return false, nil
}
func (nonExtendedWriterStub) SetGroupRate(context.Context, string, float64) (*sub2api.GroupRateResult, error) {
	return &sub2api.GroupRateResult{ID: 1, GroupName: "g", RateMultiplier: 0.2}, nil
}
func (nonExtendedWriterStub) RemoveAccountFromGroup(context.Context, int64, int64, string, map[string]any) (bool, int, error) {
	return false, 0, nil
}
func (nonExtendedWriterStub) RestoreAccountToGroup(context.Context, int64, int64, int, string, map[string]any) (bool, error) {
	return false, nil
}
func (nonExtendedWriterStub) ClearLegacyRateGuardPause(context.Context, int64, []string, []int64, map[string]any) (bool, error) {
	return false, nil
}
func (nonExtendedWriterStub) UpsertSchedulerSettings(context.Context, map[string]string, map[string]any) error {
	return nil
}

type staticSingleFloatConnector struct {
	val float64
}

func (c *staticSingleFloatConnector) Connect(context.Context) (driver.Conn, error) {
	return &staticSingleFloatConn{val: c.val}, nil
}
func (c *staticSingleFloatConnector) Driver() driver.Driver { return staticDriver{} }

type staticDriver struct{}

func (staticDriver) Open(string) (driver.Conn, error) { return nil, errors.New("unused") }

type staticSingleFloatConn struct{ val float64 }

func (*staticSingleFloatConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (*staticSingleFloatConn) Close() error                        { return nil }
func (*staticSingleFloatConn) Begin() (driver.Tx, error)           { return staticTx{}, nil }
func (c *staticSingleFloatConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	return &singleFloatRows{val: c.val}, nil
}

type staticTx struct{}

func (staticTx) Commit() error   { return nil }
func (staticTx) Rollback() error { return nil }

type singleFloatRows struct {
	val  float64
	done bool
}

func (*singleFloatRows) Columns() []string { return []string{"rate_multiplier"} }
func (*singleFloatRows) Close() error      { return nil }
func (r *singleFloatRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.val
	return nil
}

type emptyQueryConnector struct{}

func (*emptyQueryConnector) Connect(context.Context) (driver.Conn, error) {
	return &emptyQueryConn{}, nil
}
func (*emptyQueryConnector) Driver() driver.Driver { return staticDriver{} }

type emptyQueryConn struct{}

func (*emptyQueryConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (*emptyQueryConn) Close() error                        { return nil }
func (*emptyQueryConn) Begin() (driver.Tx, error)           { return staticTx{}, nil }
func (*emptyQueryConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	return &zeroRows{}, nil
}

type zeroRows struct{}

func (*zeroRows) Columns() []string         { return []string{"column_name"} }
func (*zeroRows) Close() error              { return nil }
func (*zeroRows) Next([]driver.Value) error { return io.EOF }

func TestDetectUsageLogsTelemetryColumnsZeroRowsSetsAllFalse(t *testing.T) {
	usageColsMu.Lock()
	usageColsCache = usageLogTelemetryColumns{}
	usageColsMu.Unlock()
	t.Cleanup(func() {
		usageColsMu.Lock()
		usageColsCache = usageLogTelemetryColumns{}
		usageColsMu.Unlock()
	})

	db := sql.OpenDB(&emptyQueryConnector{})
	defer db.Close()

	got := detectUsageLogsTelemetryColumns(context.Background(), db)
	if got.hasMismatch || got.hasServiceTier || got.hasCacheRead {
		t.Fatalf("expected all telemetry column flags false on 0 rows, got %+v", got)
	}
}

type recordingPriorityWriter struct {
	nonExtendedWriterStub
	applied map[int64]int64
}

func (w *recordingPriorityWriter) SetAccountPriority(_ context.Context, accountID, priority int64, _ string) (*sub2api.AccountPriorityResult, error) {
	if w.applied == nil {
		w.applied = map[int64]int64{}
	}
	w.applied[accountID] = priority
	return &sub2api.AccountPriorityResult{ID: accountID, Priority: priority}, nil
}

func TestAIAdvisorGuardedAutoAdjustPriorityGuardrails(t *testing.T) {
	d := newAuditTestDeps(t)
	now := time.Now()
	p100 := int64(100)
	p400 := int64(400)
	p50 := int64(50)
	p150 := int64(150)

	accounts := map[int64]ohlaoSchedulerAccount{
		1: {ID: 1, Name: "demoted-soften", Status: "active", Schedulable: true, Priority: 20},
		2: {ID: 2, Name: "demoted-stricter", Status: "active", Schedulable: true, Priority: 200},
		3: {ID: 3, Name: "healthy-promote", Status: "active", Schedulable: true, Priority: 100},
		4: {ID: 4, Name: "healthy-demote", Status: "active", Schedulable: true, Priority: 100},
	}
	ruleStates := map[int64]storage.AdaptiveDispatchState{
		1: {AccountID: 1, PlannedAvailable: true, RecommendedState: "healthy", PlannedPriority: 300}, // rule demotes 20->300
		2: {AccountID: 2, PlannedAvailable: true, RecommendedState: "healthy", PlannedPriority: 350}, // rule demotes 200->350
		3: {AccountID: 3, PlannedAvailable: true, RecommendedState: "healthy", PlannedPriority: 100}, // Planned == current
		4: {AccountID: 4, PlannedAvailable: true, RecommendedState: "healthy", PlannedPriority: 100}, // Planned == current
	}
	result := &aiAdvisorEvaluationResult{
		Recommendations: []aiAdvisorRecommendation{
			{AccountID: 1, Action: "adjust_priority", TargetPriority: &p100, Eligible: true}, // softens demotion 300->100 -> MUST REJECT
			{AccountID: 2, Action: "adjust_priority", TargetPriority: &p400, Eligible: true}, // stricter demotion 400>=350 -> ALLOW
			{AccountID: 3, Action: "adjust_priority", TargetPriority: &p50, Eligible: true},  // promotes healthy account -> MUST REJECT
			{AccountID: 4, Action: "adjust_priority", TargetPriority: &p150, Eligible: true}, // conservative demotion -> ALLOW
		},
	}

	w := &recordingPriorityWriter{}
	applied := applyGuardedAutoAIRecommendations(context.Background(), d.DB, w, result, ruleStates, accounts, now)
	if applied != 2 {
		t.Fatalf("applied = %d, want 2 (applied=%v)", applied, w.applied)
	}
	if _, softened := w.applied[1]; softened {
		t.Fatal("adjust_priority must never soften a rule demotion")
	}
	if _, promoted := w.applied[3]; promoted {
		t.Fatal("adjust_priority must never promote a healthy account when PlannedPriority == account.Priority")
	}
	if w.applied[2] != 400 || w.applied[4] != 150 {
		t.Fatalf("unexpected applied map: %+v", w.applied)
	}
}

func TestSub2PreflightSpecsAndCacheInvalidationHooks(t *testing.T) {
	// 1. Verify usage_logs and ops_error_logs include actively queried columns.
	specs := map[string]sub2PreflightTableSpec{}
	for _, s := range sub2ReadPreflightSpecs {
		specs[s.Table] = s
	}
	ulCols := append(slices.Clone(specs["usage_logs"].RequiredColumns), specs["usage_logs"].OptionalColumns...)
	for _, col := range []string{"duration_ms", "channel_id", "account_stats_cost", "account_rate_multiplier"} {
		if !slices.Contains(ulCols, col) {
			t.Fatalf("usage_logs preflight spec missing actively queried column %q", col)
		}
	}
	errCols := append(slices.Clone(specs["ops_error_logs"].RequiredColumns), specs["ops_error_logs"].OptionalColumns...)
	for _, col := range []string{"error_type", "error_owner", "error_source", "upstream_status_code", "group_id", "error_message"} {
		if !slices.Contains(errCols, col) {
			t.Fatalf("ops_error_logs preflight spec missing actively queried column %q", col)
		}
	}

	// 2. Verify ohlaoSetGroupRate & business attribution mutations invoke channel cache invalidators.
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	d := newAuditTestDeps(t)

	var invalidations atomic.Int32
	channelCacheInvalidatorsMu.Lock()
	origInvalidators := slices.Clone(channelCacheInvalidators)
	channelCacheInvalidators = append(channelCacheInvalidators, func(context.Context, *Deps, uint) {
		invalidations.Add(1)
	})
	channelCacheInvalidatorsMu.Unlock()
	t.Cleanup(func() {
		channelCacheInvalidatorsMu.Lock()
		channelCacheInvalidators = origInvalidators
		channelCacheInvalidatorsMu.Unlock()
	})

	adminSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/admin/groups/all":
			_, _ = w.Write([]byte(`{"code":0,"data":[{"id":1,"name":"g"}]}`))
		case "/api/v1/admin/groups/1":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":1,"name":"g","rate_multiplier":0.2}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer adminSrv.Close()
	t.Setenv("SUB2API_WRITE_MODE", "api")
	t.Setenv("SUB2API_ADMIN_URL", adminSrv.URL)
	t.Setenv("SUB2API_ADMIN_API_KEY", "test-key")
	t.Setenv("SUB2API_DATABASE_DSN", "")

	r := gin.New()
	r.PATCH("/groups/rate", func(c *gin.Context) { ohlaoSetGroupRate(c, d) })
	r.POST("/external-costs", func(c *gin.Context) { ohlaoCreateBusinessExternalCost(c, d) })

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/groups/rate", bytes.NewBufferString(`{"group_name":"g","rate_multiplier":0.2}`)))
	if rec.Code != http.StatusOK || invalidations.Load() < 1 {
		t.Fatalf("ohlaoSetGroupRate code=%d invalidations=%d body=%s", rec.Code, invalidations.Load(), rec.Body.String())
	}

	beforeExt := invalidations.Load()
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/external-costs", bytes.NewBufferString(`{"cost_date":"2026-12-01","amount":12.5,"attribution_kind":"oauth_pool"}`)))
	if rec.Code != http.StatusOK || invalidations.Load() <= beforeExt {
		t.Fatalf("ohlaoCreateBusinessExternalCost code=%d invalidations=%d body=%s", rec.Code, invalidations.Load(), rec.Body.String())
	}
}

type preflightCascadeTestConnector struct {
	queries *[]string
}

func (c *preflightCascadeTestConnector) Connect(context.Context) (driver.Conn, error) {
	return &preflightCascadeTestConn{queries: c.queries}, nil
}
func (*preflightCascadeTestConnector) Driver() driver.Driver { return staticDriver{} }

type preflightCascadeTestConn struct {
	queries *[]string
}

func (*preflightCascadeTestConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (*preflightCascadeTestConn) Close() error                        { return nil }
func (*preflightCascadeTestConn) Begin() (driver.Tx, error) {
	return nil, errors.New("inspectSub2DBPermissions should not hold a shared transaction across probes")
}
func (c *preflightCascadeTestConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	*c.queries = append(*c.queries, query)
	if strings.Contains(query, "COALESCE(current_schema(), '')") {
		return &roleSchemaRows{role: "ops_ro", schema: ""}, nil
	}
	if len(args) > 0 && args[0].Value == "usage_logs" {
		return nil, errors.New("permission denied for table usage_logs")
	}
	return &zeroRows{}, nil
}

type roleSchemaRows struct {
	role, schema string
	done         bool
}

func (*roleSchemaRows) Columns() []string { return []string{"current_user", "coalesce"} }
func (*roleSchemaRows) Close() error      { return nil }
func (r *roleSchemaRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.role
	dest[1] = r.schema
	return nil
}

func TestInspectSub2DBPermissionsCoalesceSchemaAndNoTxCascade(t *testing.T) {
	var queries []string
	db := sql.OpenDB(&preflightCascadeTestConnector{queries: &queries})
	defer db.Close()

	report := inspectSub2DBPermissions(context.Background(), db)
	if !report.Connected || report.Role != "ops_ro" || report.Schema != "public" {
		t.Fatalf("unexpected role/schema fallback on empty current_schema(): %+v", report)
	}
	if report.CheckedTables != len(sub2ReadPreflightSpecs) {
		t.Fatalf("checked tables = %d, want %d (must not abort on first probe error)", report.CheckedTables, len(sub2ReadPreflightSpecs))
	}
}
