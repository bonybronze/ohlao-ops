package api

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/backend/sub2api"
	"github.com/gin-gonic/gin"
)

func TestEvaluateOHLaoAutoPricingGroupsNthCheapestAndCap(t *testing.T) {
	now := time.Now()
	groups := []autoPricingSub2Group{
		{ID: 10, Name: "claude-main", Platform: "anthropic", RateMultiplier: 0.50},
		{ID: 20, Name: "capped-group", Platform: "openai", RateMultiplier: 1.00},
	}
	members := []autoPricingGroupMember{
		// claude-main 当前全部暂停或倒挂，健康可用 0；capped-group 同样 0。
	}
	eligible := map[int64]bool{101: true, 102: true, 103: true, 201: true}

	r055 := 0.55
	r060 := 0.60
	r150 := 1.50
	r480 := 4.80
	mInv := -0.10

	items := []ohlaoRateMonitorItem{
		{ChannelID: 1, ChannelName: "cheap-a", ChannelMonitorEnabled: true, AccountID: 101, AccountName: "acc-101", LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.50, GuardPaused: true, Matched: true, UpstreamRatio: &r055, EffectiveUpstreamRatio: &r055, Margin: &mInv},
		{ChannelID: 2, ChannelName: "cheap-b", ChannelMonitorEnabled: true, AccountID: 102, AccountName: "acc-102", LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.50, GuardPaused: true, Matched: true, UpstreamRatio: &r060, EffectiveUpstreamRatio: &r060, Margin: &mInv},
		{ChannelID: 3, ChannelName: "expensive-c", ChannelMonitorEnabled: true, AccountID: 103, AccountName: "acc-103", LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.50, GuardPaused: true, Matched: true, UpstreamRatio: &r150, EffectiveUpstreamRatio: &r150, Margin: &mInv},
		{ChannelID: 4, ChannelName: "too-expensive", ChannelMonitorEnabled: true, AccountID: 201, AccountName: "acc-201", LocalGroupID: 20, LocalGroup: "capped-group", LocalRatio: 1.00, GuardPaused: true, Matched: true, UpstreamRatio: &r480, EffectiveUpstreamRatio: &r480, Margin: &mInv},
	}

	policy := AutoPricingPolicy{
		Enabled:              true,
		Mode:                 autoPricingModeApply,
		MinAvailableAccounts: 2,
		MarkupPercent:        10,   // 0.60 * 1.10 = 0.66
		MinMargin:            0.05, // 0.60 + 0.05 = 0.65
		MaxRateMultiplier:    5.0,
		RoundStep:            0.01,
		CooldownSeconds:      300,
		AutoRestoreBaseline:  true,
	}

	evals := evaluateOHLaoAutoPricingGroups(groups, members, eligible, items, 0.01, policy, map[int64]storage.OHLaoAutoPricingGroupState{}, now)
	var evalMain, evalCapped *OHLaoAutoPricingGroupEvaluation
	for i := range evals {
		if evals[i].GroupID == 10 {
			evalMain = &evals[i]
		} else if evals[i].GroupID == 20 {
			evalCapped = &evals[i]
		}
	}
	if evalMain == nil || evalCapped == nil {
		t.Fatalf("missing group evaluations: %+v", evals)
	}
	// shortfall=2，按升序应挑选第 2 个最便宜账号 (0.60)，max(0.66, 0.65, 0.6502) 按 0.01 向上取整 => 0.66，可救活 101 和 102 两个账号，不会被 1.50 拉高。
	if evalMain.Status != "recommend_raise" || evalMain.RecommendedRate == nil || math.Abs(*evalMain.RecommendedRate-0.66) > 1e-6 {
		t.Fatalf("evalMain = %+v, want recommend_raise -> 0.66", evalMain)
	}
	if evalMain.AnchorCandidate == nil || evalMain.AnchorCandidate.AccountID != 102 {
		t.Fatalf("anchor = %+v, want account 102 (0.60)", evalMain.AnchorCandidate)
	}
	if evalMain.RecoverableCount != 2 || evalMain.ProjectedAvailable != 2 {
		t.Fatalf("recoverable/projected = %d/%d, want 2/2", evalMain.RecoverableCount, evalMain.ProjectedAvailable)
	}

	// 4.80 * 1.10 = 5.28 > max 5.0 => capped_blocked
	if evalCapped.Status != "capped_blocked" || evalCapped.RecommendedAction != autoPricingActionNone {
		t.Fatalf("evalCapped = %+v, want capped_blocked", evalCapped)
	}
}

func TestEvaluateOHLaoAutoPricingRestoreBaselineAndHolding(t *testing.T) {
	now := time.Now()
	groups := []autoPricingSub2Group{
		{ID: 10, Name: "claude-main", Platform: "anthropic", RateMultiplier: 0.70},
	}
	members := []autoPricingGroupMember{
		{AccountID: 101, GroupID: 10, HasAPIKey: true},
		{AccountID: 102, GroupID: 10, HasAPIKey: true},
	}
	eligible := map[int64]bool{101: true, 102: true}
	r045 := 0.45
	r060 := 0.60
	mPos1 := 0.25
	mPos2 := 0.10

	policy := defaultAutoPricingPolicy()
	policy.Enabled = true
	policy.Mode = autoPricingModeApply
	policy.MinAvailableAccounts = 2
	policy.AutoRestoreBaseline = true
	policy.CooldownSeconds = 60

	lastAdj := now.Add(-120 * time.Second)
	states := map[int64]storage.OHLaoAutoPricingGroupState{
		10: {
			GroupID:          10,
			GroupName:        "claude-main",
			BaselineRate:     0.50,
			LastAdjustedRate: 0.70,
			Elevated:         true,
			LastAdjustedAt:   &lastAdj,
		},
	}

	// 若 102 仍需 0.60，回落到 0.50 将只剩 101 满足 >= recoveryMargin(0.01)，不足 2 个 => 保持 elevated_holding
	itemsHolding := []ohlaoRateMonitorItem{
		{ChannelID: 1, ChannelMonitorEnabled: true, AccountID: 101, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.70, Matched: true, UpstreamRatio: &r045, Margin: &mPos1},
		{ChannelID: 2, ChannelMonitorEnabled: true, AccountID: 102, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.70, Matched: true, UpstreamRatio: &r060, Margin: &mPos2},
	}
	evalHold := evaluateOHLaoAutoPricingGroups(groups, members, eligible, itemsHolding, 0.01, policy, states, now)
	if len(evalHold) != 1 || evalHold[0].Status != "elevated_holding" {
		t.Fatalf("expected elevated_holding, got %+v", evalHold)
	}

	// 当两个账号都回落到 <= 0.45 时，回落 0.50 后 2 个均满足 >= 0.01 => recommend_restore -> 0.50
	itemsRestore := []ohlaoRateMonitorItem{
		{ChannelID: 1, ChannelMonitorEnabled: true, AccountID: 101, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.70, Matched: true, UpstreamRatio: &r045, Margin: &mPos1},
		{ChannelID: 2, ChannelMonitorEnabled: true, AccountID: 102, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.70, Matched: true, UpstreamRatio: &r045, Margin: &mPos1},
	}
	evalRestore := evaluateOHLaoAutoPricingGroups(groups, members, eligible, itemsRestore, 0.01, policy, states, now)
	if len(evalRestore) != 1 || evalRestore[0].Status != "recommend_restore" || evalRestore[0].RecommendedRate == nil || math.Abs(*evalRestore[0].RecommendedRate-0.50) > 1e-6 {
		t.Fatalf("expected recommend_restore -> 0.50, got %+v", evalRestore)
	}
}

func TestAutoPricingPolicyEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	d := &Deps{
		DB:       db,
		Channels: storage.NewChannels(db),
	}
	router := gin.New()
	registerOHLao(router.Group("/api"), d)

	// 默认 GET 应安全返回 enabled=false, mode=observe
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/auto-pricing/overview", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET overview status = %d (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Data OHLaoAutoPricingOverview `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if resp.Data.Policy.Enabled || resp.Data.Policy.Mode != "observe" {
		t.Fatalf("unexpected default policy: %+v", resp.Data.Policy)
	}

	// PUT 保存策略与分组覆盖规则
	payload := AutoPricingPolicy{
		Enabled:              true,
		Mode:                 "apply",
		MinAvailableAccounts: 3,
		MarkupPercent:        12.5,
		MinMargin:            0.08,
		MaxRateMultiplier:    4.5,
		RoundStep:            0.01,
		CooldownSeconds:      180,
		AutoRestoreBaseline:  true,
		NotifyOnAdjust:       false,
		GroupRules: []AutoPricingGroupRule{
			{GroupID: 9, GroupName: "vip-claude"},
		},
	}
	bodyBytes, _ := json.Marshal(payload)
	pw := httptest.NewRecorder()
	preq := httptest.NewRequest(http.MethodPut, "/api/ohlao/auto-pricing/policy", bytes.NewReader(bodyBytes))
	preq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(pw, preq)
	if pw.Code != http.StatusOK {
		t.Fatalf("PUT policy status = %d (%s)", pw.Code, pw.Body.String())
	}
	var savedResp struct {
		Data OHLaoAutoPricingOverview `json:"data"`
	}
	if err := json.Unmarshal(pw.Body.Bytes(), &savedResp); err != nil {
		t.Fatalf("decode saved policy: %v", err)
	}
	got := savedResp.Data.Policy
	if !got.Enabled || got.Mode != "apply" || got.MinAvailableAccounts != 3 || math.Abs(got.MarkupPercent-12.5) > 1e-6 || len(got.GroupRules) != 1 {
		t.Fatalf("saved policy mismatch: %+v", got)
	}
}

func TestEvaluateOHLaoAutoPricingUnmatchedKeysAndDiscountSymmetry(t *testing.T) {
	now := time.Now()
	groups := []autoPricingSub2Group{
		{ID: 10, Name: "claude-main", Platform: "anthropic", RateMultiplier: 0.50},
	}
	// 101 未匹配任何监控项，102 已匹配（名义上游倍率 0.80，但 5 折后 EffectiveUpstreamRatio = 0.40）。
	members := []autoPricingGroupMember{
		{AccountID: 101, GroupID: 10, HasAPIKey: true},
		{AccountID: 102, GroupID: 10, HasAPIKey: true},
	}
	eligible := map[int64]bool{101: true, 102: true, 103: true}

	r080 := 0.80
	eff040 := 0.40
	r060 := 0.60
	eff045 := 0.45
	mPos := 0.10
	mInv := -0.05
	mNominalLoss := -0.30

	items := []ohlaoRateMonitorItem{
		// 101 故意不提供任何 item 或提供 Matched: false 的 item
		{ChannelID: 1, ChannelMonitorEnabled: true, AccountID: 101, LocalGroupID: 10, LocalGroup: "claude-main", Matched: false},
		// 102 名义 0.80 折算 0.40 -> 在当前 0.50 组价下健康可用
		{ChannelID: 2, ChannelName: "discounted-ok", ChannelMonitorEnabled: true, AccountID: 102, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.50, Matched: true, UpstreamRatio: &r080, EffectiveUpstreamRatio: &eff040, Margin: &mNominalLoss, EffectiveMargin: &mPos},
		// 103 暂停待救，上游名义 0.60，折算 0.45 -> 需加价至 max(0.45*1.1=0.495, 0.45+0.05=0.50, 0.45+0.05+0.0002=0.5002) -> 0.51，绝不能按名义 0.60 抬到 0.66
		{ChannelID: 3, ChannelName: "discounted-rescue", ChannelMonitorEnabled: true, AccountID: 103, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.50, GuardPaused: true, Matched: true, UpstreamRatio: &r060, EffectiveUpstreamRatio: &eff045, Margin: &mInv},
	}

	policy := defaultAutoPricingPolicy()
	policy.Enabled = true
	policy.Mode = autoPricingModeApply
	policy.MinAvailableAccounts = 2
	policy.MarkupPercent = 10
	policy.MinMargin = 0.05
	policy.RoundStep = 0.01

	evals := evaluateOHLaoAutoPricingGroups(groups, members, eligible, items, 0.01, policy, map[int64]storage.OHLaoAutoPricingGroupState{}, now)
	if len(evals) != 1 {
		t.Fatalf("expected 1 eval, got %d", len(evals))
	}
	ev := evals[0]
	// 未匹配 Key 101 不应计入健康可用，因此 HealthyAvailableCount 应为 1（只有 102），而不是 2。
	if ev.HealthyAvailableCount != 1 || ev.KeyHealthyCount != 1 {
		t.Fatalf("unmatched key counted as healthy: healthy=%d keyHealthy=%d", ev.HealthyAvailableCount, ev.KeyHealthyCount)
	}
	if ev.Status != "recommend_raise" || ev.RecommendedRate == nil || math.Abs(*ev.RecommendedRate-0.51) > 1e-6 {
		t.Fatalf("expected discounted raise to 0.51, got status=%s rate=%v", ev.Status, ev.RecommendedRate)
	}

	// 验证回落判据也使用折算后的 EffectiveUpstreamRatio：
	// 当前价 0.70，基准价 0.50；名义 UpstreamRatio=0.80 但折算 EffectiveUpstreamRatio=0.40，
	// 如果两个 Key 折算后都在 0.40（0.50 - 0.40 = 0.10 >= 0.01），应判定可回落至基准价 0.50。
	groups[0].RateMultiplier = 0.70
	lastAdj := now.Add(-10 * time.Minute)
	states := map[int64]storage.OHLaoAutoPricingGroupState{
		10: {GroupID: 10, GroupName: "claude-main", BaselineRate: 0.50, LastAdjustedRate: 0.70, Elevated: true, LastAdjustedAt: &lastAdj},
	}
	itemsRestore := []ohlaoRateMonitorItem{
		{ChannelID: 1, ChannelMonitorEnabled: true, AccountID: 101, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.70, Matched: true, UpstreamRatio: &r080, EffectiveUpstreamRatio: &eff040, Margin: &mPos},
		{ChannelID: 2, ChannelMonitorEnabled: true, AccountID: 102, LocalGroupID: 10, LocalGroup: "claude-main", LocalRatio: 0.70, Matched: true, UpstreamRatio: &r080, EffectiveUpstreamRatio: &eff040, Margin: &mPos},
	}
	restoreEvals := evaluateOHLaoAutoPricingGroups(groups, members, eligible, itemsRestore, 0.01, policy, states, now)
	if len(restoreEvals) != 1 || restoreEvals[0].Status != "recommend_restore" {
		t.Fatalf("expected recommend_restore using EffectiveUpstreamRatio, got %+v", restoreEvals)
	}
}

type blockingAutoPricingWriter struct {
	fakeAIAdvisorWriter
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (w *blockingAutoPricingWriter) SetGroupRate(ctx context.Context, groupName string, rateMultiplier float64) (*sub2api.GroupRateResult, error) {
	if w.calls.Add(1) == 1 && w.entered != nil {
		close(w.entered)
		<-w.release
	}
	return &sub2api.GroupRateResult{GroupName: groupName, RateMultiplier: rateMultiplier}, nil
}

func TestAutoPricingGroupLockSerializesConcurrentUpdates(t *testing.T) {
	db := openTestDB(t)
	d := &Deps{DB: db}
	w := &blockingAutoPricingWriter{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}

	now := time.Now()
	targetRate := 0.66
	evals := []OHLaoAutoPricingGroupEvaluation{
		{
			GroupID:           99,
			GroupName:         "lock-test-group",
			CurrentRate:       0.50,
			BaselineRate:      0.50,
			RecommendedAction: autoPricingActionRaise,
			RecommendedRate:   &targetRate,
			Reason:            "test raise",
		},
	}
	policy := defaultAutoPricingPolicy()
	policy.Enabled = true
	policy.Mode = autoPricingModeApply
	policy.CooldownSeconds = 300
	policy.NotifyOnAdjust = false

	var wg sync.WaitGroup
	var firstApplied, secondApplied int
	wg.Add(1)
	go func() {
		defer wg.Done()
		firstApplied, _ = applyAutoPricingEvaluations(context.Background(), d, nil, w, policy, map[int64]storage.OHLaoAutoPricingGroupState{}, evals, "scheduled", 0, false, now)
	}()

	<-w.entered
	wg.Add(1)
	go func() {
		defer wg.Done()
		secondApplied, _ = applyAutoPricingEvaluations(context.Background(), d, nil, w, policy, map[int64]storage.OHLaoAutoPricingGroupState{}, evals, "manual", 0, false, now.Add(time.Second))
	}()

	time.Sleep(30 * time.Millisecond)
	close(w.release)
	wg.Wait()

	if firstApplied != 1 || secondApplied != 0 || w.calls.Load() != 1 {
		t.Fatalf("expected second concurrent call to observe lock/cooldown and skip duplicate write: first=%d second=%d calls=%d",
			firstApplied, secondApplied, w.calls.Load())
	}
}
