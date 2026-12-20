package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func autopilotJSONBody(t *testing.T, v any) *bytes.Reader {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return bytes.NewReader(raw)
}

func openTestSQLiteGorm(t *testing.T) *Deps {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "autopilot_test.db")
	db, err := storage.Open(storage.DBConfig{
		Driver: storage.DBDriverSQLite,
		Path:   dbPath,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	return &Deps{
		DB:       db,
		Channels: storage.NewChannels(db),
		Rates:    storage.NewRates(db),
	}
}

func TestIsOHLaoRateItemInvertedUsesEffectiveNetMargin(t *testing.T) {
	// Low-multiplier group: sell=0.085, nominal upstream=0.080 (margin=+0.005).
	// Under legacy -0.01 threshold this was NOT caught, even though with 5% seller discount
	// netSell = 0.08075 and net margin is only 0.9%, breaching a 5% min net margin floor.
	up := 0.080
	effUp := 0.080
	margin := 0.005
	effMargin := 0.005
	item := ohlaoRateMonitorItem{
		ChannelID:              1,
		ChannelMonitorEnabled:  true,
		AccountID:              101,
		LocalGroupID:           103,
		LocalGroup:             "ChatGPT 稳定",
		LocalRatio:             0.085,
		Matched:                true,
		UpstreamRatio:          &up,
		EffectiveUpstreamRatio: &effUp,
		Margin:                 &margin,
		EffectiveMargin:        &effMargin,
	}

	// Legacy mode (minNetMarginPct=0, sellerDiscountPct=0) stays backward compatible.
	if isOHLaoRateItemInverted(item, 0, 0) {
		t.Fatal("legacy mode should not invert positive +0.005 margin")
	}
	// A positive margin below the warning floor is not a loss.
	if isOHLaoRateItemInverted(item, 5.0, 5.0) {
		t.Fatal("positive low margin must not trigger loss stop-loss")
	}
	loss := 0.082
	item.EffectiveUpstreamRatio = &loss
	if !isOHLaoRateItemInverted(item, 5.0, 5.0) {
		t.Fatal("cost above net sell must trigger loss stop-loss")
	}

	// Safe cheap account: 0.050 cost on 0.085 sell -> netSell=0.08075, margin=38% -> safe.
	cheap := 0.050
	cheapMargin := 0.035
	item.UpstreamRatio = &cheap
	item.EffectiveUpstreamRatio = &cheap
	item.Margin = &cheapMargin
	item.EffectiveMargin = &cheapMargin
	if isOHLaoRateItemInverted(item, 5.0, 5.0) {
		t.Fatal("safe 38% net margin account must not be flagged as inverted")
	}
}

func TestMergeSafeModelMappingPreservesCustomAliases(t *testing.T) {
	current := map[string]string{
		"gpt-5.6-sol":     "gpt-5.6-sol",
		"deprecated-old":  "deprecated-old",
		"promo-custom-v1": "deepseek-v4-pro", // custom alias: key != value MUST stay!
	}
	upstream := []string{"gpt-5.6-sol", "gpt-6.2-astra", "gpt-6.2-sol"}
	next, added, removed, changed := mergeSafeModelMapping(current, upstream)
	if !changed {
		t.Fatal("expected changed=true")
	}
	if len(added) != 2 {
		t.Fatalf("added=%v, want 2", added)
	}
	if removed != 1 {
		t.Fatalf("removed=%d, want 1", removed)
	}
	if next["promo-custom-v1"] != "deepseek-v4-pro" {
		t.Fatalf("custom alias was lost: %+v", next)
	}
	if _, exists := next["deprecated-old"]; exists {
		t.Fatalf("deprecated 1:1 model should have been removed: %+v", next)
	}
	if next["gpt-6.2-astra"] != "gpt-6.2-astra" {
		t.Fatalf("new upstream model missing: %+v", next)
	}
}

func TestCapabilityTagsInferenceAndMatching(t *testing.T) {
	ufTags := inferCapabilityTags("ChatGPT 免费UltraFast", "全模型不降智，免费 UltraFast")
	if !capabilityTagsCompatible([]string{"ultrafast_free", "no_degrade"}, ufTags) {
		t.Fatalf("expected ultrafast_free + no_degrade tags, got %v", ufTags)
	}
	plainOfficial := inferCapabilityTags("HJM-OAIG-01", "官方 API Key 专线")
	if capabilityTagsCompatible([]string{"ultrafast_free"}, plainOfficial) {
		t.Fatalf("plain official key must NOT match ultrafast_free contract: %v", plainOfficial)
	}
}

func TestAutopilotPolicyPersistenceAndDigestGeneration(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()

	def := loadOHLaoAutopilotPolicy(ctx, d.DB)
	if def.Mode != autopilotModeObserve || def.MinUniqueProviders != 2 || def.BlastRadiusMaxPer10m != 6 {
		t.Fatalf("unexpected default policy: %+v", def)
	}

	def.Mode = autopilotModeStopLoss
	def.MinNetMarginPct = 8.5
	def.SellerDiscountFactorPct = 6.0
	saved, err := saveOHLaoAutopilotPolicy(ctx, d.DB, def)
	if err != nil {
		t.Fatalf("save policy: %v", err)
	}
	if saved.Mode != autopilotModeStopLoss || saved.MinNetMarginPct != 8.5 {
		t.Fatalf("unexpected saved policy: %+v", saved)
	}

	// Insert sample auto_applied & pending actions and verify blast-radius & digest output.
	now := time.Now()
	_, err = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
		DedupKey:    "real_cost_surge:1:6186:168",
		Kind:        autopilotKindRealCostSurge,
		Severity:    notify.SeverityP0,
		Status:      autopilotStatusAutoApplied,
		Title:       "实测暗涨熔断：MD-FAST-01 已自动移出 168 组",
		CanRollback: true,
		AppliedAt:   &now,
	})
	if err != nil {
		t.Fatalf("upsert auto action: %v", err)
	}
	_, err = upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
		DedupKey: "single_provider:174",
		Kind:     autopilotKindSingleProviderRisk,
		Severity: notify.SeverityP1,
		Status:   autopilotStatusPending,
		Title:    "单点上游风险：ChatGPT 官Key 仅剩 1/2 家厂商",
	})
	if err != nil {
		t.Fatalf("upsert pending action: %v", err)
	}
	// Duplicate pending DedupKey must update in place rather than duplicate rows.
	created, err := upsertAutopilotAction(ctx, d.DB, &storage.OHLaoAutopilotAction{
		DedupKey: "single_provider:174",
		Kind:     autopilotKindSingleProviderRisk,
		Severity: notify.SeverityP1,
		Status:   autopilotStatusPending,
		Title:    "单点上游风险：ChatGPT 官Key 仅剩 1/2 家厂商（已刷新）",
	})
	if err != nil || created {
		t.Fatalf("duplicate pending action should update in place, created=%v err=%v", created, err)
	}

	used10m, tripped := checkAutopilotBlastRadius(ctx, d.DB, saved)
	if used10m != 1 || tripped {
		t.Fatalf("blast radius = (%d, %v), want (1, false)", used10m, tripped)
	}

	msg, err := RunOHLaoAutopilotDigest(ctx, d, "morning", false)
	if err != nil {
		t.Fatalf("digest error: %v", err)
	}
	if msg.Event != storage.EventDailyAutopilotDigest || msg.DeepLink != "/autopilot" {
		t.Fatalf("unexpected digest msg: %+v", msg)
	}
}

func TestRateImpactUsesIdentityNotZeroRatio(t *testing.T) {
	change := notify.RateChange{GroupID: 7, GroupName: "alpha", NewRatio: 0}
	if removedGroup(storage.EventRateStructureChanged, change) || removedGroup(storage.EventRateAdded, change) {
		t.Fatal("a free group is not a removal")
	}
	change.Removed = true
	if !removedGroup(storage.EventRateStructureChanged, change) {
		t.Fatal("explicit removal lost in mixed structure batch")
	}
	id := int64(7)
	keys := []connector.APIKey{{GroupID: &id, GroupName: "old"}}
	applyKeyGroupSnapshots(keys, []storage.RateSnapshot{{UpstreamGroupID: 8, ModelName: "old", Ratio: 99}, {UpstreamGroupID: 7, ModelName: "new", Ratio: 2}})
	if keys[0].GroupName != "new" || keys[0].GroupRatio != 2 {
		t.Fatal("wrong group after rename and name reuse")
	}
}

func TestAutopilotDigestCountsBeyondPreview(t *testing.T) {
	d := openTestSQLiteGorm(t)
	now := time.Now()
	var rows []storage.OHLaoAutopilotAction
	for i := 0; i < 128; i++ {
		row := storage.OHLaoAutopilotAction{Title: "test", Status: autopilotStatusPending}
		if i < 23 {
			row.Status = autopilotStatusAutoApplied
			row.AppliedAt = &now
		}
		rows = append(rows, row)
	}
	if err := d.DB.CreateInBatches(rows, 20).Error; err != nil {
		t.Fatal(err)
	}
	msg, err := RunOHLaoAutopilotDigest(context.Background(), d, "morning", false)
	if err != nil || !strings.Contains(msg.Subject, "自动处置 23 项 · 待办 105 项") || !strings.Contains(msg.Body, "其余 18 条") {
		t.Fatalf("truncated digest: %v %v", msg, err)
	}
}

func TestAdministratorSubscriptionAccountingPostgres(t *testing.T) {
	db, _, _ := newRateGuardPostgresFixture(t)
	configureInternalUserEmails([]string{"admin@example.com"}, true)
	t.Cleanup(func() { configureInternalUserEmails(nil, false) })
	rateGuardExec(t, db, `
		alter table accounts add column type text, add column platform text, add column credentials jsonb;
		create table users(id bigint primary key,email text);
		create table usage_logs(user_id bigint, account_id bigint, subscription_id bigint, actual_cost numeric,
			total_cost numeric, account_stats_cost numeric, account_rate_multiplier numeric, created_at timestamptz default now(),
			image_count bigint, output_tokens bigint, first_token_ms bigint, duration_ms bigint);
		insert into users values (1,'Admin@example.com'),(2,'external@example.com');
		insert into usage_logs(user_id,account_id,subscription_id,actual_cost,total_cost) values
			(1,1,null,2,2),(1,1,9,13,13),(2,1,null,4,4),(2,1,10,50,50),(2,2,null,3,3);
	`)
	window := ohlaoBillingRange{Start: time.Now().Add(-time.Hour), End: time.Now().Add(time.Hour)}
	b, err := loadOHLaoRateMonitorBilling(context.Background(), db, window, []int64{2})
	if err != nil || b.TotalInternalBilledCost != 15 || b.TodayInternalBilledCost != 15 || b.TodayUserBilledCost != 4 || b.TotalUserBilledCost != 4 {
		t.Fatalf("administrator subscription or customer revenue incorrect: %+v %v", b, err)
	}
	items, err := computeOHLaoBusinessAnalysis(context.Background(), db, map[int64]ohlaoBusinessAccountMeta{1: {ChannelID: 1}}, []int64{1}, window, nil)
	if err != nil {
		t.Fatal(err)
	}
	channels := buildOHLaoBusinessChannelAnalysis(items, nil, []storage.Channel{{ID: 1}}, nil)
	if len(channels) != 1 || channels[0].InternalBilledCost != 15 || channels[0].BilledCost != 4 {
		t.Fatalf("channel attribution incorrect: %+v", channels)
	}
}

func TestKeyHubOverviewAndStandbyHTTPFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d := openTestSQLiteGorm(t)
	now := time.Now()
	if err := d.DB.Create(&storage.Channel{ID: 7, Name: "SIX"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Create(&storage.OHLaoUpstreamKeySnapshot{
		ChannelID:            7,
		UpstreamKeyID:        701,
		ChannelName:          "SIX",
		ChannelType:          "newapi",
		KeyName:              "SIX-FAST-01",
		KeyMasked:            "sk-six***01",
		UpstreamGroup:        "ChatGPT-UltraFast",
		InferredPlatform:     "openai",
		UpstreamRatio:        0.12,
		EffectiveRatio:       0.12,
		UpstreamStatus:       1,
		CapabilityTagsJSON:   `["ultrafast_free"]`,
		LinkedAccountIDsJSON: `[]`,
		LinkedGroupIDsJSON:   `[]`,
		HealthFlag:           "arbitrage",
		FirstSeenAt:          now,
		LastSeenAt:           now,
		UpdatedAt:            now,
	}).Error; err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}

	r := gin.New()
	r.GET("/api/ohlao/key-hub/overview", func(c *gin.Context) { ohlaoGetKeyHubOverview(c, d) })
	r.POST("/api/ohlao/key-hub/keys/:channel_id/:key_id/standby", func(c *gin.Context) { ohlaoSetKeyHubStandby(c, d) })

	// Approve standby.
	w1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/api/ohlao/key-hub/keys/7/701/standby",
		autopilotJSONBody(t, map[string]any{"standby_approved": true, "capability_tags": []string{"ultrafast_free"}}))
	req1.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("standby status = %d body=%s", w1.Code, w1.Body.String())
	}

	// Query filtered standby view.
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/key-hub/overview?filter=standby", nil)
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("overview status = %d body=%s", w2.Code, w2.Body.String())
	}
	var resp struct {
		Data ohlaoKeyHubOverview `json:"data"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if resp.Data.Summary.StandbyApproved != 1 || resp.Data.Summary.ArbitrageKeys != 1 || len(resp.Data.Items) != 1 {
		t.Fatalf("unexpected key hub overview: %+v", resp.Data)
	}
}

func TestCapabilityTagsExclusiveModalIsolation(t *testing.T) {
	imageKey := inferCapabilityTags("image 1K(高质量超分", "")
	if capabilityTagsCompatible(nil, imageKey) {
		t.Fatalf("image key must not match untagged general chat group: %v", imageKey)
	}
	if !capabilityTagsCompatible([]string{"image"}, imageKey) {
		t.Fatalf("image key must match image group: %v", imageKey)
	}
	kiroKey := inferCapabilityTags("KIRO-01", "Kiro dedicated")
	if capabilityTagsCompatible(nil, kiroKey) {
		t.Fatalf("kiro key must not match untagged general group: %v", kiroKey)
	}
	cursorKey := inferCapabilityTags("Cursor Pool", "")
	if capabilityTagsCompatible([]string{"no_degrade"}, cursorKey) {
		t.Fatalf("cursor key must not match non-cursor group: %v", cursorKey)
	}
	// General non-exclusive tags may still reinforce an untagged chat group.
	budgetChat := inferCapabilityTags("ChatGPT 特价", "高缓")
	if !capabilityTagsCompatible(nil, budgetChat) {
		t.Fatalf("general chat key should match untagged group: %v", budgetChat)
	}
}

func TestGroupPriorityRebalancePlanTiersAndPatrolReconcile(t *testing.T) {
	// Tiny 0.005x spread must not count as significant inversion.
	if isGroupCostSignificantlyCheaper(0.030, 0.035) {
		t.Fatal("0.005x spread should not trigger priority inversion")
	}
	if !isGroupCostSignificantlyCheaper(0.040, 0.050) {
		t.Fatal("0.040 vs 0.050 (20% and 0.01x) should count as significant cost gap")
	}

	// Same-cost accounts share the same target tier priority (round-robin preserved).
	accs := []OHLaoGroupEconomicsAccount{
		{AccountID: 3, AccountName: "XT-CMT-01", EffectiveCost: 0.80, GroupPriority: 1},
		{AccountID: 2, AccountName: "SIX-CZD-04", EffectiveCost: 0.50, GroupPriority: 55},
		{AccountID: 1, AccountName: "SIX-CZD-01", EffectiveCost: 0.50, GroupPriority: 50},
		{AccountID: 4, AccountName: "HJM-CMT-01", EffectiveCost: 0.40, GroupPriority: 1},
	}
	plan := buildGroupPriorityRebalancePlan(accs)
	if plan.Cheapest.AccountID != 4 {
		t.Fatalf("cheapest=%+v want account 4", plan.Cheapest)
	}
	if plan.TargetByID["4"] != 10 || plan.TargetByID["1"] != 20 || plan.TargetByID["2"] != 20 || plan.TargetByID["3"] != 30 {
		t.Fatalf("unexpected tiered targets: %+v", plan.TargetByID)
	}
	if !strings.Contains(plan.Preview, "P10:HJM-CMT-01") || !strings.Contains(plan.Preview, "P20:SIX-CZD-01/SIX-CZD-04") {
		t.Fatalf("unexpected preview: %s", plan.Preview)
	}

	// Patrol reconcile immediately closes legacy per-account fragments and inactive-group arbitrage.
	d := openTestSQLiteGorm(t)
	ctx := context.Background()
	now := time.Now()
	seed := []storage.OHLaoAutopilotAction{
		{DedupKey: "priority_inverted:163:6317", Kind: autopilotKindPriorityInverted, Status: autopilotStatusPending, GroupID: 163, Title: "legacy per-account"},
		{DedupKey: "priority_inverted_group:163", Kind: autopilotKindPriorityInverted, Status: autopilotStatusPending, GroupID: 163, Title: "current grouped"},
		{DedupKey: "single_provider:152", Kind: autopilotKindSingleProviderRisk, Status: autopilotStatusPending, GroupID: 152, Title: "routine single provider"},
		{DedupKey: "arbitrage:8:uf:175", Kind: autopilotKindArbitrage, Status: autopilotStatusPending, GroupID: 175, Title: "empty group arbitrage", ActionPayloadJSON: `{"upstream_group":"UF专属组"}`},
	}
	for i := range seed {
		if err := d.DB.Create(&seed[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	cleared, err := reconcileStalePatrolPendingActions(ctx, d.DB, now, map[string]bool{"priority_inverted_group:163": true}, map[int64][]string{163: {"cc_max"}})
	if err != nil || cleared != 3 {
		t.Fatalf("cleared=%d err=%v, want 3", cleared, err)
	}
	var stillPending []storage.OHLaoAutopilotAction
	if err := d.DB.Where("status = ?", autopilotStatusPending).Find(&stillPending).Error; err != nil {
		t.Fatal(err)
	}
	if len(stillPending) != 1 || stillPending[0].DedupKey != "priority_inverted_group:163" {
		t.Fatalf("unexpected remaining pending: %+v", stillPending)
	}
}

func TestGroupSupplyContractPriorityOrderLockAndResolve(t *testing.T) {
	gin.SetMode(gin.TestMode)
	d := openTestSQLiteGorm(t)
	if err := d.DB.Create(&storage.OHLaoGroupSupplyContract{
		GroupID:            163,
		GroupName:          "CC MAX 特价",
		Platform:           "anthropic",
		MinAvailable:       3,
		MinUniqueProviders: 3,
		CapabilityTagsJSON: `["cc_max"]`,
		UpdatedAt:          time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	act := storage.OHLaoAutopilotAction{
		DedupKey: "priority_inverted_group:163",
		Kind:     autopilotKindPriorityInverted,
		Status:   autopilotStatusPending,
		GroupID:  163,
		Title:    "优先级倒挂：CC MAX 特价",
	}
	if err := d.DB.Create(&act).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.PUT("/api/ohlao/autopilot/contracts/:group_id", func(c *gin.Context) { ohlaoSaveGroupSupplyContract(c, d) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/ohlao/autopilot/contracts/163", autopilotJSONBody(t, map[string]any{
		"priority_order_locked": true,
	}))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var saved storage.OHLaoGroupSupplyContract
	if err := d.DB.First(&saved, 163).Error; err != nil {
		t.Fatal(err)
	}
	if !saved.PriorityOrderLocked || saved.MinAvailable != 3 || saved.MinUniqueProviders != 3 || saved.GroupName != "CC MAX 特价" {
		t.Fatalf("partial priority lock overwrote existing contract fields: %+v", saved)
	}
	var updatedAct storage.OHLaoAutopilotAction
	if err := d.DB.First(&updatedAct, act.ID).Error; err != nil || updatedAct.Status != autopilotStatusResolved {
		t.Fatalf("pending priority action not resolved on lock: %+v %v", updatedAct, err)
	}
}

func TestAutopilotFallbackExemptionAndGroupRebalanceApplyRollback(t *testing.T) {
	db, d, dsn := newAutopilotPostgresFixture(t)
	t.Setenv("SUB2API_DATABASE_DSN", dsn)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	t.Cleanup(CloseExternalDatabases)

	// Group 10: 3 providers; expensive account 3 (0.092x, margin=+3.2% >= 0%) is strictly isolated at P50 behind P1/P1 -> NOT inverted and NOT cost_drag!
	// Group 20: 3 providers; expensive account 6 (1.00x, margin=-5.3% < 0%) at P50 -> still cost_drag because net margin < 0%!
	// Group 30: empty shell group (0 accounts, 0 usage) -> skipped from matrix!
	rateGuardExec(t, db, `
		insert into accounts(id,name,priority,rate_multiplier,credentials) values
			(1,'a1',1,0.05,'{"base_url":"https://p1.example","api_key":"k1","model_mapping":{"m":"m"}}'),
			(2,'a2',1,0.05,'{"base_url":"https://p2.example","api_key":"k2","model_mapping":{"m":"m"}}'),
			(3,'a3-fallback',50,0.092,'{"base_url":"https://p3.example","api_key":"k3","model_mapping":{"m":"m"}}'),
			(4,'b1',1,0.10,'{"base_url":"https://p1.example","api_key":"k4","model_mapping":{"m":"m"}}'),
			(5,'b2',1,0.15,'{"base_url":"https://p2.example","api_key":"k5","model_mapping":{"m":"m"}}'),
			(6,'b3-loss',50,1.00,'{"base_url":"https://p3.example","api_key":"k6","model_mapping":{"m":"m"}}');
		insert into usage_logs(group_id,created_at,model) values(10,now(),'m'),(20,now(),'m');
		insert into groups(id,name,rate_multiplier) values
			(10,'safe-fallback',0.10),
			(20,'loss-outlier',1.00),
			(30,'empty-shell',1.00);
		insert into account_groups values
			(1,10,1),(2,10,1),(3,10,50),
			(4,20,10),(5,20,1),(6,20,50);
	`)
	ctx := context.Background()
	m, err := buildOHLaoGroupEconomicsMatrix(ctx, d.DB, db, defaultOHLaoAutopilotPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 {
		t.Fatalf("empty shell group should be excluded, got %d groups: %+v", len(m), m)
	}
	byID := map[int64]OHLaoGroupEconomicsRow{}
	for _, row := range m {
		byID[row.GroupID] = row
	}
	if byID[10].PriorityInverted || byID[10].CostDragAccountID != 0 {
		t.Fatalf("non-loss lowest-priority fallback should be clean, got %+v", byID[10])
	}
	if !byID[20].PriorityInverted || byID[20].CostDragAccountID != 6 {
		t.Fatalf("group 20 should detect inversion + negative-margin cost drag, got %+v", byID[20])
	}

	// Verify advisory-only op rejection on apply.
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/actions/:id/apply", func(c *gin.Context) { ohlaoApplyAutopilotAction(c, d) })
	r.POST("/actions/:id/rollback", func(c *gin.Context) { ohlaoRollbackAutopilotAction(c, d) })
	adv := storage.OHLaoAutopilotAction{
		Kind:              autopilotKindArbitrage,
		Status:            autopilotStatusPending,
		Title:             "套利提示",
		ActionPayloadJSON: `{"op":"arbitrage_review","group_id":10}`,
	}
	if err := d.DB.Create(&adv).Error; err != nil {
		t.Fatal(err)
	}
	wAdv := httptest.NewRecorder()
	r.ServeHTTP(wAdv, httptest.NewRequest(http.MethodPost, "/actions/1/apply", nil))
	if wAdv.Code != http.StatusConflict {
		t.Fatalf("advisory arbitrage apply status=%d body=%s", wAdv.Code, wAdv.Body.String())
	}
}

func TestRateGuardEnabledDecoupledAndAuditDoesNotTripBlastRadius(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()

	// Legacy nil inherits autopilotNetPolicyActive
	def := defaultOHLaoAutopilotPolicy()
	if rateGuardWriteEnabled(def) {
		t.Fatalf("expected nil RateGuardEnabled with observe default to be false")
	}
	legacyActive := def
	legacyActive.Enabled = true
	legacyActive.Mode = autopilotModeStopLoss
	if !rateGuardWriteEnabled(legacyActive) {
		t.Fatalf("expected nil RateGuardEnabled with enabled stop_loss to be true")
	}

	// Explicit true works even when Autopilot is disabled / observe
	yes := true
	no := false
	onlyRG := def
	onlyRG.Enabled = false
	onlyRG.Mode = autopilotModeObserve
	onlyRG.RateGuardEnabled = &yes
	saved, err := saveOHLaoAutopilotPolicy(ctx, d.DB, onlyRG)
	if err != nil {
		t.Fatalf("save policy failed: %v", err)
	}
	if !rateGuardWriteEnabled(saved) || autopilotNetPolicyActive(saved) {
		t.Fatalf("expected independent RateGuardEnabled=true without activating full autopilot: %+v", saved)
	}
	reloaded := loadOHLaoAutopilotPolicy(ctx, d.DB)
	if reloaded.RateGuardEnabled == nil || !*reloaded.RateGuardEnabled {
		t.Fatalf("expected persisted RateGuardEnabled=true, got %+v", reloaded.RateGuardEnabled)
	}

	// Explicit false disables Rate Guard even when Autopilot is enabled stop_loss
	noRG := legacyActive
	noRG.RateGuardEnabled = &no
	if rateGuardWriteEnabled(noRG) {
		t.Fatalf("expected explicit RateGuardEnabled=false to disable rate guard")
	}

	// Rate guard audit entries record cleanly and do not consume autopilot blast-radius budget
	margin := -0.10
	effUp := 0.50
	transitions := make([]ohlaoRateGuardTransition, 8)
	for i := range transitions {
		transitions[i] = ohlaoRateGuardTransition{
			Action:      ohlaoRateGuardActionPause,
			AccountID:   int64(100 + i),
			AccountName: "SIX-TEST",
			Item: ohlaoRateMonitorItem{
				AccountID:              int64(100 + i),
				AccountName:            "SIX-TEST",
				LocalGroupID:           11,
				LocalGroup:             "Gemini",
				LocalRatio:             0.40,
				EffectiveUpstreamRatio: &effUp,
				EffectiveMargin:        &margin,
				ChannelID:              17,
				ChannelName:            "SIX",
			},
		}
	}
	recordOHLaoRateGuardTransitionAudit(ctx, d.DB, transitions)

	var auditCount int64
	if err := d.DB.Model(&storage.OHLaoAutopilotAction{}).Where("kind = ?", autopilotKindRateGuardPaused).Count(&auditCount).Error; err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	if auditCount != 8 {
		t.Fatalf("expected 8 rate_guard_paused audit rows, got %d", auditCount)
	}
	used, tripped := checkAutopilotBlastRadius(ctx, d.DB, defaultOHLaoAutopilotPolicy())
	if used != 0 || tripped {
		t.Fatalf("rate guard transitions must not trip autopilot blast radius: used=%d tripped=%v", used, tripped)
	}
}
