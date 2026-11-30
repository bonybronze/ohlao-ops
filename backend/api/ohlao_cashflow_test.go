package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestOHLaoCashflowSummaryExcludesBaselineAndAppliesChannelDiscount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_DATABASE_DSN", "")

	db := openTestDB(t)
	channelsRepo := storage.NewChannels(db)
	ch1 := &storage.Channel{
		Name:           "discount-70",
		Type:           storage.ChannelTypeNewAPI,
		SiteURL:        "https://ch1.test",
		Username:       "u1",
		PasswordCipher: "c1",
		DiscountRate:   0.7,
	}
	ch2 := &storage.Channel{
		Name:           "full-price",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://ch2.test",
		Username:       "u2",
		PasswordCipher: "c2",
		DiscountRate:   1.0,
	}
	if err := channelsRepo.Create(ch1); err != nil {
		t.Fatalf("create ch1: %v", err)
	}
	if err := channelsRepo.Create(ch2); err != nil {
		t.Fatalf("create ch2: %v", err)
	}

	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	todayStr := now.Format("2006-01-02")

	snapshots := []storage.ChannelRechargeSnapshot{
		// Baseline row with 0 delta must not count as recharge paid.
		{
			ChannelID:   ch1.ID,
			ChannelName: ch1.Name,
			Kind:        "baseline",
			DeltaAmount: 0,
			TotalAmount: 500,
			Source:      "manual",
			Complete:    true,
			SampledAt:   now,
		},
		// Correction row must be excluded from cashflow recharge.
		{
			ChannelID:   ch1.ID,
			ChannelName: ch1.Name,
			Kind:        "correction",
			DeltaAmount: 25,
			TotalAmount: 525,
			Source:      "manual",
			Complete:    true,
			SampledAt:   now,
		},
		// Actual recharge rows counted with discount_rate.
		{
			ChannelID:   ch1.ID,
			ChannelName: ch1.Name,
			Kind:        "recharge",
			DeltaAmount: 100,
			TotalAmount: 625,
			Source:      "manual",
			Complete:    true,
			SampledAt:   now,
		},
		{
			ChannelID:   ch2.ID,
			ChannelName: ch2.Name,
			Kind:        "recharge",
			DeltaAmount: 40,
			TotalAmount: 40,
			Source:      "manual",
			Complete:    true,
			SampledAt:   now,
		},
	}
	for i := range snapshots {
		if err := db.Create(&snapshots[i]).Error; err != nil {
			t.Fatalf("create snapshot %d: %v", i, err)
		}
	}

	if err := db.Create(&storage.OHLaoBusinessExternalCost{
		CostDate:        todayStr,
		Amount:          15,
		Currency:        "USD",
		CostCategory:    "external_purchase",
		AttributionKind: "oauth_pool",
		AccountKind:     "oauth",
		EntityKind:      "manual_cost",
	}).Error; err != nil {
		t.Fatalf("create external cost: %v", err)
	}
	// Monthly adjustment should be excluded for unclosed "today" range.
	if err := db.Create(&storage.OHLaoBusinessExternalCost{
		CostDate:        todayStr,
		Amount:          999,
		Currency:        "USD",
		CostCategory:    "monthly_adjustment",
		AttributionKind: "oauth_pool",
		AccountKind:     "oauth",
		EntityKind:      "monthly_close",
	}).Error; err != nil {
		t.Fatalf("create monthly adjustment: %v", err)
	}

	d := &Deps{DB: db, Channels: channelsRepo}
	router := gin.New()
	registerOHLao(router.Group("/api"), d)

	doGet := func(url string) ohlaoCashflowSummarySnapshot {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, url, nil)
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d: %s", url, w.Code, w.Body.String())
		}
		var resp struct {
			Data ohlaoCashflowSummarySnapshot `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return resp.Data
	}

	got := doGet("/api/ohlao/cashflow-summary?range=today")
	if got.Sub2APIConnected {
		t.Fatal("expected sub2api_connected=false when DSN is empty")
	}
	if math.Abs(got.CashOut.RawChannelRecharge-140) > 1e-6 {
		t.Fatalf("raw_channel_recharge = %v, want 140", got.CashOut.RawChannelRecharge)
	}
	// 100 * 0.7 + 40 * 1.0 = 110
	if math.Abs(got.CashOut.DiscountedChannelRecharge-110) > 1e-6 {
		t.Fatalf("discounted_channel_recharge = %v, want 110", got.CashOut.DiscountedChannelRecharge)
	}
	if math.Abs(got.CashOut.ExternalPurchaseCost-15) > 1e-6 {
		t.Fatalf("external_purchase_cost = %v, want 15", got.CashOut.ExternalPurchaseCost)
	}
	if math.Abs(got.CashOut.TotalPaid-125) > 1e-6 {
		t.Fatalf("total_paid = %v, want 125", got.CashOut.TotalPaid)
	}
	if len(got.Channels) != 2 || got.Channels[0].ChannelID != ch1.ID {
		t.Fatalf("unexpected channels breakdown: %+v", got.Channels)
	}

	// Add another recharge row: cached request should stay 125, ?force=1 must pick up +50*0.7=+35.
	if err := db.Create(&storage.ChannelRechargeSnapshot{
		ChannelID:   ch1.ID,
		ChannelName: ch1.Name,
		Kind:        "recharge",
		DeltaAmount: 50,
		TotalAmount: 675,
		Source:      "manual",
		Complete:    true,
		SampledAt:   now,
	}).Error; err != nil {
		t.Fatalf("create additional snapshot: %v", err)
	}

	cached := doGet("/api/ohlao/cashflow-summary?range=today")
	if math.Abs(cached.CashOut.TotalPaid-125) > 1e-6 {
		t.Fatalf("expected cached total_paid=125, got %v", cached.CashOut.TotalPaid)
	}

	forced := doGet("/api/ohlao/cashflow-summary?range=today&force=1")
	if math.Abs(forced.CashOut.DiscountedChannelRecharge-145) > 1e-6 {
		t.Fatalf("expected forced discounted_channel_recharge=145, got %v", forced.CashOut.DiscountedChannelRecharge)
	}
	if math.Abs(forced.CashOut.TotalPaid-160) > 1e-6 {
		t.Fatalf("expected forced total_paid=160, got %v", forced.CashOut.TotalPaid)
	}
}

func TestFinalizeCashflowCashInSeparatesBonusCreditsFromDefaultRevenue(t *testing.T) {
	in := ohlaoCashflowCashIn{
		BalanceRechargeRevenue:  5092.0,
		BalanceOrders:           191,
		SubscriptionRevenue:     0,
		SubscriptionOrders:      0,
		CDKRedeemRevenue:        290.0,
		CDKRedeemOrders:         8,
		AdminManualRevenue:      650.0,
		AdminManualOrders:       3,
		OrderBonusAmount:        12.5,
		PromoBonusAmount:        7.0,
		PromoBonusRecords:       2,
		AffiliateTransferAmount: 710.225,
		AffiliateTransferOrders: 24,
		AffiliateAccruedAmount:  151.05,
	}

	finalizeCashflowCashIn(&in, 1)

	if math.Abs(in.OnlineRevenue-5092.0) > 1e-6 || in.OnlineOrders != 191 {
		t.Fatalf("unexpected online revenue/orders: %+v", in)
	}
	if math.Abs(in.TotalRevenue-6032.0) > 1e-6 || in.TotalOrders != 202 {
		t.Fatalf("expected total_revenue=6032 and total_orders=202 (online+cdk+admin_manual), got %+v", in)
	}
	// Bonus credits = 12.5 + 7.0 + 710.225 = 729.725 (affiliate accrued does not double-count into bonus total).
	if math.Abs(in.BonusCreditTotal-729.725) > 1e-6 || in.BonusCreditRecords != 27 {
		t.Fatalf("unexpected bonus credit total/records: %+v", in)
	}
}
