package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestClassifySampleMargin(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		revenue, cost, floor float64
		want                 string
	}{
		{"slight loss boundary", 100, 101, 5, autopilotKindMarginObservation},
		{"loss without price increase", 100, 101.01, 5, autopilotKindSampleLoss},
		{"floating point noise", 1, 1.00000000001, 5, autopilotKindMarginObservation},
		{"tiny real loss", 0.001, 0.001005, 5, autopilotKindMarginObservation},
		{"low positive margin", 100, 99, 5, autopilotKindSampleLowMargin},
		{"break even", 100, 100, 5, autopilotKindSampleLowMargin},
		{"warning boundary", 100, 95, 5, ""},
		{"healthy", 100, 80, 5, ""},
		{"zero customer deduction", 0, 1, 5, autopilotKindSampleLoss},
		{"no spend", 0, 0, 5, ""},
		{"invalid cost", 1, math.NaN(), 5, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifySampleMargin(tc.revenue, tc.cost, tc.floor); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestCustomerCostSamplesSeparateInternalSubscriptionAccountGroupAndKey(t *testing.T) {
	now := time.Now()
	pair := matchedUsagePair{upstreamKeyID: 10, up: connector.UsageRecord{Cost: 2}, sub: sub2RecentUsageRow{AccountID: 1, GroupID: 2, TotalCost: 4, ActualCost: 3, CreatedAt: now}}
	samples := appendCustomerCostSample(nil, pair)
	for _, scope := range []string{"internal", "subscription"} {
		p := pair
		p.sub.InternalUser = scope == "internal"
		p.sub.Subscription = scope == "subscription"
		samples = appendCustomerCostSample(samples, p)
	}
	if len(samples) != 1 || samples[0].Requests != 1 || samples[0].CustomerBilled != 3 || samples[0].UpstreamCost != 2 {
		t.Fatalf("internal or subscription included: %+v", samples)
	}
	for _, scope := range []string{"account", "group", "key"} {
		p := pair
		switch scope {
		case "account":
			p.sub.AccountID = 3
		case "group":
			p.sub.GroupID = 4
		case "key":
			p.upstreamKeyID = 11
		}
		samples = appendCustomerCostSample(samples, p)
	}
	if len(samples) != 4 {
		t.Fatalf("mixed scopes: %+v", samples)
	}
	pair.sub.CreatedAt = now.Add(time.Minute)
	samples = appendCustomerCostSample(samples, pair)
	if samples[0].Requests != 2 || !samples[0].LatestAt.Equal(pair.sub.CreatedAt) || !samples[0].EarliestAt.Equal(now) {
		t.Fatalf("bad sample window: %+v", samples[0])
	}
}

func TestSampleCostHintUsesCustomerDeductionsAndRemainsAdvisory(t *testing.T) {
	s := ohlaoCustomerCostSample{AccountID: 6208, GroupID: 170, UpstreamKeyID: 15094, Requests: 50, CustomerBilled: 2.849145585, UpstreamCost: 3.527881337, EarliestAt: time.Now().Add(-time.Hour), LatestAt: time.Now(), ReviewRequested: true, ReviewComplete: true, SampleLimit: 200}
	p := defaultOHLaoAutopilotPolicy()
	hint := sampleCostHint(s, storage.Channel{ID: 17, Name: "SIX"}, "Gemini", "Ultra", "Gemini", 1, 1, p)
	if hint == nil || hint.Kind != autopilotKindSampleLoss || hint.Severity != "p0" || hint.CanRollback {
		t.Fatalf("unexpected hint: %+v", hint)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(hint.ActionPayloadJSON), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["op"] != "cost_hint" || math.Abs(payload["profit_cny"].(float64)+0.678735752) > 1e-8 {
		t.Fatalf("bad accounting: %+v", payload)
	}
	// Small but complete samples are still evaluated, including the measured GROK case.
	s.Requests = 10
	s.OfficialCostUSD = 0.05
	s.CustomerBilled = 0.00863496
	s.UpstreamCost = 0.007124554455
	if hint := sampleCostHint(s, storage.Channel{ID: 17}, "Grok", "Heavy", "Grok", 1, 1, p); hint != nil {
		t.Fatalf("healthy sample mislabeled: %+v", hint)
	}
	s.Requests = 4
	if hint := sampleCostHint(s, storage.Channel{ID: 17}, "Grok", "Heavy", "Grok", 1, 1, p); hint != nil {
		t.Fatal("insufficient sample produced hint")
	}
}

func TestReconcileSampleCostHintsOnlyClosesEvaluatedScope(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	var actions []storage.OHLaoAutopilotAction
	for i, kind := range []string{autopilotKindRealCostSurge, autopilotKindSampleLoss, autopilotKindSampleLowMargin, autopilotKindPriceIncrease, autopilotKindSampleLoss, autopilotKindSampleLoss} {
		a := storage.OHLaoAutopilotAction{DedupKey: fmt.Sprintf("case-%d", i), Kind: kind, Status: autopilotStatusPending, ChannelID: 17, AccountID: 6147, GroupID: 95, UpstreamKeyID: 15099, Title: "hint"}
		if i == 4 {
			a.GroupID = 167
		}
		if i == 5 {
			a.UpstreamKeyID = 16000
		}
		if _, err := upsertAutopilotAction(ctx, d.DB, &a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	if err := reconcileSampleCostHints(ctx, d.DB, 17, 6147, 95, 15099, "", now); err != nil {
		t.Fatal(err)
	}
	for i, a := range actions {
		var got storage.OHLaoAutopilotAction
		if err := d.DB.First(&got, a.ID).Error; err != nil {
			t.Fatal(err)
		}
		want := autopilotStatusPending
		if i < 3 {
			want = autopilotStatusResolved
		}
		if got.Status != want {
			t.Fatalf("action %d status %s want %s", i, got.Status, want)
		}
	}
}

func TestReconcileSampleCostHintsPreservesNewerEvidence(t *testing.T) {
	d := openTestSQLiteGorm(t)
	now := time.Now().UTC()
	payload, _ := json.Marshal(map[string]any{"sample_latest_at": now})
	a := storage.OHLaoAutopilotAction{DedupKey: "new", Kind: autopilotKindSampleLoss, Status: autopilotStatusPending, ChannelID: 17, AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Title: "hint", ActionPayloadJSON: string(payload)}
	if _, err := upsertAutopilotAction(context.Background(), d.DB, &a); err != nil {
		t.Fatal(err)
	}
	if err := reconcileSampleCostHints(context.Background(), d.DB, 17, 1, 2, 3, "", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := d.DB.First(&a, a.ID).Error; err != nil {
		t.Fatal(err)
	}
	if a.Status != autopilotStatusPending {
		t.Fatal("older sample closed newer evidence")
	}
}

func TestPersistSampleCostHintRollsBackFailedReplacement(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()
	s := ohlaoCustomerCostSample{AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Requests: 10, CustomerBilled: 100, UpstreamCost: 102, LatestAt: time.Now()}
	old := storage.OHLaoAutopilotAction{DedupKey: "legacy", Kind: autopilotKindRealCostSurge, Status: autopilotStatusPending, ChannelID: 17, AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Title: "legacy"}
	if _, err := upsertAutopilotAction(ctx, d.DB, &old); err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Callback().Create().Before("gorm:create").Register("test_fail_hint", func(tx *gorm.DB) {
		if a, ok := tx.Statement.Dest.(*storage.OHLaoAutopilotAction); ok && a.Kind == autopilotKindSampleLoss {
			tx.AddError(errors.New("injected hint write failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	hint := sampleCostHint(s, storage.Channel{ID: 17}, "account", "group", "upstream", 1, 1, defaultOHLaoAutopilotPolicy())
	if created, err := persistSampleCostHint(ctx, d.DB, 17, s, hint.Kind, hint); err == nil || created {
		t.Fatal("failed replacement should roll back")
	}
	if err := d.DB.First(&old, old.ID).Error; err != nil || old.Status != autopilotStatusPending {
		t.Fatalf("legacy hint lost after failed replacement: %+v %v", old, err)
	}
}

func TestPersistSampleCostHintPreservesNewerSameKind(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()
	s := ohlaoCustomerCostSample{AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Requests: 10, CustomerBilled: 100, UpstreamCost: 101, LatestAt: time.Now().UTC()}
	hint := sampleCostHint(s, storage.Channel{ID: 17}, "account", "group", "upstream", 1, 1, defaultOHLaoAutopilotPolicy())
	if _, err := persistSampleCostHint(ctx, d.DB, 17, s, hint.Kind, hint); err != nil {
		t.Fatal(err)
	}
	s.LatestAt = s.LatestAt.Add(-time.Hour)
	s.UpstreamCost = 200
	older := sampleCostHint(s, storage.Channel{ID: 17}, "account", "group", "upstream", 1, 1, defaultOHLaoAutopilotPolicy())
	if _, err := persistSampleCostHint(ctx, d.DB, 17, s, older.Kind, older); err != nil {
		t.Fatal(err)
	}
	var got storage.OHLaoAutopilotAction
	if err := d.DB.First(&got, hint.ID).Error; err != nil || got.ActionPayloadJSON != hint.ActionPayloadJSON {
		t.Fatalf("older sample overwrote newer hint: %+v %v", got, err)
	}
}

func TestApplyAutopilotCostHintsNeverMutates(t *testing.T) {
	d := openTestSQLiteGorm(t)
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_SCHEDULER_WRITE_DISABLED", "false")
	r := gin.New()
	r.POST("/actions/:id/apply", func(c *gin.Context) { ohlaoApplyAutopilotAction(c, d) })
	for _, kind := range []string{autopilotKindSampleLoss, autopilotKindSampleLowMargin, autopilotKindMarginObservation, autopilotKindPriceIncrease, autopilotKindRealCostSurge} {
		op := "cost_hint"
		if kind == autopilotKindPriceIncrease {
			op = "price_hint"
		} else if kind == autopilotKindRealCostSurge {
			op = "remove_from_group"
		}
		a := storage.OHLaoAutopilotAction{Kind: kind, Status: autopilotStatusPending, Title: kind, ActionPayloadJSON: fmt.Sprintf(`{"op":%q}`, op)}
		if err := d.DB.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, fmt.Sprintf("/actions/%d/apply", a.ID), nil))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "仅作提示") {
			t.Fatalf("%s status=%d body=%s", kind, rec.Code, rec.Body.String())
		}
		if err := d.DB.First(&a, a.ID).Error; err != nil || a.Status != autopilotStatusPending {
			t.Fatalf("hint mutated: %+v %v", a, err)
		}
	}
}

func TestCustomerReviewCountsActualCustomersAndCapsEachScope(t *testing.T) {
	now := time.Now()
	var pairs []matchedUsagePair
	for i := 0; i < 250; i++ {
		pairs = append(pairs, matchedUsagePair{upstreamKeyID: 3, up: connector.UsageRecord{Cost: 1}, sub: sub2RecentUsageRow{AccountID: 1, GroupID: 2, ActualCost: 2, CreatedAt: now.Add(-time.Duration(i) * time.Second), InternalUser: i < 40, Subscription: i >= 40 && i < 50}})
	}
	if samples := customerCostSamples(pairs[:50]); len(samples) != 0 {
		t.Fatalf("noncustomers counted: %+v", samples)
	}
	quick := customerCostSamples(pairs[:60])
	if len(quick) != 1 || quick[0].Requests != 10 || !needsCustomerCostReview(quick, 1, 1, defaultOHLaoAutopilotPolicy()) {
		t.Fatalf("bad quick sample %+v", quick)
	}
	samples := customerCostSamples(append(pairs, pairs[50:]...))
	if len(samples) != 1 || samples[0].Requests != 200 || samples[0].CustomerBilled != 400 {
		t.Fatalf("bad review sample %+v", samples)
	}
	if needsCustomerCostReview(samples, 1, 1, defaultOHLaoAutopilotPolicy()) {
		t.Fatal("healthy complete sample needs expansion")
	}
}

func TestSampleHintSeverityAndRawDeficit(t *testing.T) {
	sample := ohlaoCustomerCostSample{AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Requests: 50, CustomerBilled: 100, UpstreamCost: 100.5, LatestAt: time.Now(), ReviewRequested: true, ReviewComplete: true, SampleLimit: 200}
	policy := defaultOHLaoAutopilotPolicy()
	hint := sampleCostHint(sample, storage.Channel{ID: 1}, "a", "g", "u", 1, 1, policy)
	if hint.Kind != autopilotKindMarginObservation || hint.Severity != "p2" || hint.EstimatedImpact != 0.5 || !strings.Contains(hint.ActionPayloadJSON, `"profit_cny":-0.5`) {
		t.Fatalf("lost actual deficit %+v", hint)
	}
	sample.UpstreamCost = 120
	for _, complete := range []bool{false, true} {
		for _, count := range []int64{10, 50} {
			sample.ReviewComplete = complete
			sample.Requests = count
			hint = sampleCostHint(sample, storage.Channel{ID: 1}, "a", "g", "u", 1, 1, policy)
			want := "p2"
			if complete && count >= 50 {
				want = "p0"
			}
			if hint.Kind != autopilotKindSampleLoss || hint.Severity != want {
				t.Fatalf("complete=%v count=%d hint=%+v", complete, count, hint)
			}
		}
	}
}

func TestFailedOrInsufficientReviewNeverResolvesExistingLoss(t *testing.T) {
	for _, scenario := range []string{"failed", "insufficient"} {
		t.Run(scenario, func(t *testing.T) {
			d := openTestSQLiteGorm(t)
			ctx := context.Background()
			old := storage.OHLaoAutopilotAction{DedupKey: "loss", Kind: autopilotKindSampleLoss, Status: autopilotStatusPending, ChannelID: 1, AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Title: "loss"}
			if err := d.DB.Create(&old).Error; err != nil {
				t.Fatal(err)
			}
			sample := ohlaoCustomerCostSample{AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Requests: 50, CustomerBilled: 100, UpstreamCost: 80, LatestAt: time.Now(), ReviewRequested: true, ReviewComplete: scenario != "failed"}
			if scenario == "insufficient" {
				sample.Requests = 10
			}
			if _, err := persistSampleCostHint(ctx, d.DB, 1, sample, "", nil); err != nil {
				t.Fatal(err)
			}
			if err := d.DB.First(&old, old.ID).Error; err != nil || old.Status != autopilotStatusPending {
				t.Fatalf("existing loss closed %+v %v", old, err)
			}
		})
	}
}

func TestDismissedSampleEvidenceDoesNotReopenUntilChanged(t *testing.T) {
	d := openTestSQLiteGorm(t)
	ctx := context.Background()
	sample := ohlaoCustomerCostSample{AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Requests: 50, CustomerBilled: 100, UpstreamCost: 120, LatestAt: time.Now(), ReviewRequested: true, ReviewComplete: true, SampleLimit: 200}
	hint := sampleCostHint(sample, storage.Channel{ID: 1}, "a", "g", "u", 1, 1, defaultOHLaoAutopilotPolicy())
	if _, err := persistSampleCostHint(ctx, d.DB, 1, sample, hint.Kind, hint); err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Model(hint).Update("status", autopilotStatusDismissed).Error; err != nil {
		t.Fatal(err)
	}
	again := sampleCostHint(sample, storage.Channel{ID: 1}, "a", "g", "u", 1, 1, defaultOHLaoAutopilotPolicy())
	if created, err := persistSampleCostHint(ctx, d.DB, 1, sample, again.Kind, again); created || err != nil {
		t.Fatalf("same evidence reopened %v %v", created, err)
	}
	sample.LatestAt = sample.LatestAt.Add(time.Minute)
	next := sampleCostHint(sample, storage.Channel{ID: 1}, "a", "g", "u", 1, 1, defaultOHLaoAutopilotPolicy())
	if created, err := persistSampleCostHint(ctx, d.DB, 1, sample, next.Kind, next); !created || err != nil {
		t.Fatalf("new evidence suppressed %v %v", created, err)
	}
}

func TestCompletedCustomerReviewResolvesOrReclassifiesLoss(t *testing.T) {
	for _, cost := range []float64{80, 99, 100.5} {
		t.Run(fmt.Sprint(cost), func(t *testing.T) {
			d := openTestSQLiteGorm(t)
			ctx := context.Background()
			old := storage.OHLaoAutopilotAction{DedupKey: "loss", Kind: autopilotKindSampleLoss, Status: autopilotStatusPending, ChannelID: 1, AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Title: "loss"}
			if err := d.DB.Create(&old).Error; err != nil {
				t.Fatal(err)
			}
			sample := ohlaoCustomerCostSample{AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Requests: 100, CustomerBilled: 100, UpstreamCost: cost, LatestAt: time.Now(), ReviewRequested: true, ReviewComplete: true, SampleLimit: 200}
			policy := defaultOHLaoAutopilotPolicy()
			kind := classifySampleMargin(100, cost, policy.MinNetMarginPct)
			hint := sampleCostHint(sample, storage.Channel{ID: 1}, "a", "g", "u", 1, 1, policy)
			created, err := persistSampleCostHint(ctx, d.DB, 1, sample, kind, hint)
			if err != nil || created != (hint != nil) {
				t.Fatalf("created=%v err=%v", created, err)
			}
			if err := d.DB.First(&old, old.ID).Error; err != nil || old.Status != autopilotStatusResolved {
				t.Fatalf("old loss not resolved %+v %v", old, err)
			}
		})
	}
}

func TestIncompleteCustomerReviewCreatesObservationOnly(t *testing.T) {
	d := openTestSQLiteGorm(t)
	sample := ohlaoCustomerCostSample{AccountID: 1, GroupID: 2, UpstreamKeyID: 3, Requests: 50, CustomerBilled: 100, UpstreamCost: 120, LatestAt: time.Now(), ReviewRequested: true, SampleLimit: 200}
	hint := sampleCostHint(sample, storage.Channel{ID: 1}, "a", "g", "u", 1, 1, defaultOHLaoAutopilotPolicy())
	if hint == nil || hint.Severity != "p2" {
		t.Fatalf("unverified loss escalated %+v", hint)
	}
	if created, err := persistSampleCostHint(context.Background(), d.DB, 1, sample, hint.Kind, hint); !created || err != nil {
		t.Fatalf("observation lost created=%v err=%v", created, err)
	}
}

func TestCustomerReviewRespectsHigherPolicyMinimum(t *testing.T) {
	policy := defaultOHLaoAutopilotPolicy()
	policy.RealCostMinSamples = 150
	sample := ohlaoCustomerCostSample{Requests: 100, CustomerBilled: 100, UpstreamCost: 120, LatestAt: time.Now(), ReviewComplete: true, SampleLimit: 200}
	if hint := sampleCostHint(sample, storage.Channel{}, "a", "g", "u", 1, 1, policy); hint != nil {
		t.Fatal("sample below configured minimum produced a hint")
	}
}

func TestMicroSampleLossFilteredAndResolved(t *testing.T) {
	policy := defaultOHLaoAutopilotPolicy()
	now := time.Now()
	// Micro loss (¥0.014 and ¥0.007) must be filtered out as rounding noise.
	micro := ohlaoCustomerCostSample{
		AccountID: 6129, GroupID: 103, UpstreamKeyID: 15082,
		Requests: 22, CustomerBilled: 0.027422, UpstreamCost: 0.041411,
		EarliestAt: now.Add(-time.Hour), LatestAt: now, ReviewComplete: true, SampleLimit: 200,
	}
	if hint := sampleCostHint(micro, storage.Channel{ID: 17, Name: "SIX"}, "SIX-BZ-01", "ChatGPT 稳定", "GPT 005", 1, 1, policy); hint != nil {
		t.Fatalf("micro loss ¥0.014 should be filtered, got %+v", hint)
	}
	// Meaningful low-margin sample (¥1.58 revenue, 4.3% margin < 5%) must remain.
	meaningful := ohlaoCustomerCostSample{
		AccountID: 6334, GroupID: 174, UpstreamKeyID: 15278,
		Requests: 50, CustomerBilled: 1.580458, UpstreamCost: 1.512706,
		EarliestAt: now.Add(-time.Hour), LatestAt: now, ReviewComplete: true, SampleLimit: 200,
	}
	if hint := sampleCostHint(meaningful, storage.Channel{ID: 17, Name: "SIX"}, "SIX-UFST-01", "UltraFast", "UF", 1, 1, policy); hint == nil || hint.Kind != autopilotKindSampleLowMargin {
		t.Fatalf("meaningful low-margin sample should produce hint, got %+v", hint)
	}

	// Existing pending micro-loss records are resolved automatically.
	d := openTestSQLiteGorm(t)
	noiseAct := storage.OHLaoAutopilotAction{
		DedupKey:          "margin_family:17:6129:103:15082",
		Kind:              autopilotKindSampleLoss,
		Status:            autopilotStatusPending,
		Title:             "micro",
		ActionPayloadJSON: `{"op":"cost_hint","customer_billed_cny":0.027422,"upstream_cost_cny":0.041411,"profit_cny":-0.013989}`,
	}
	realAct := storage.OHLaoAutopilotAction{
		DedupKey:          "margin_family:17:6334:174:15278",
		Kind:              autopilotKindSampleLowMargin,
		Status:            autopilotStatusPending,
		Title:             "real",
		ActionPayloadJSON: `{"op":"cost_hint","customer_billed_cny":1.580458,"upstream_cost_cny":1.512706,"profit_cny":0.067752}`,
	}
	if err := d.DB.Create(&noiseAct).Error; err != nil {
		t.Fatal(err)
	}
	if err := d.DB.Create(&realAct).Error; err != nil {
		t.Fatal(err)
	}
	resolved, err := resolveNoiseSampleCostHints(context.Background(), d.DB, now)
	if err != nil || resolved != 1 {
		t.Fatalf("resolved=%d err=%v want 1", resolved, err)
	}
	var gotNoise, gotReal storage.OHLaoAutopilotAction
	_ = d.DB.First(&gotNoise, noiseAct.ID)
	_ = d.DB.First(&gotReal, realAct.ID)
	if gotNoise.Status != autopilotStatusResolved || gotReal.Status != autopilotStatusPending {
		t.Fatalf("unexpected statuses: noise=%s real=%s", gotNoise.Status, gotReal.Status)
	}
}
