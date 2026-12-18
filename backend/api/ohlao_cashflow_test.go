package api

import (
	"context"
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

func TestCashflowPaidAmountPostgres(t *testing.T) {
	db, _, _ := newRateGuardPostgresFixture(t)
	rateGuardExec(t, db, `
		create table payment_orders (
			order_type text, status text, amount numeric, pay_amount numeric,
			bonus_amount numeric, refund_amount numeric, completed_at timestamptz default now()
		);
		insert into payment_orders (order_type, status, amount, pay_amount, bonus_amount, refund_amount) values
			('balance', 'COMPLETED', 102, 100, 2, 0),
			('balance', 'REFUNDED', 51, 50, 1, 51),
			('balance', 'PENDING', 51, 50, 1, 0);
	`)
	read := func() ohlaoCashflowCashIn {
		t.Helper()
		in, err := querySub2CashIn(context.Background(), db, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	in := read()
	if in.BalanceRechargeRevenue != 100 || in.OnlineRevenue != 100 || in.TotalRevenue != 100 || in.TotalOrders != 1 ||
		in.OrderBonusAmount != 2 || in.BonusCreditTotal != 2 || in.BonusCreditRecords != 1 {
		t.Fatalf("expected paid cash and bonus separately: %+v", in)
	}

	rateGuardExec(t, db, `
		insert into payment_orders (order_type, status, amount, pay_amount, bonus_amount, refund_amount) values
			('balance', 'PARTIALLY_REFUNDED', 105, 100, 0, 35),
			('subscription', 'COMPLETED', 15, 15, null, null);
	`)
	in = read()
	if in.BalanceRechargeRevenue != 166.67 || in.SubscriptionRevenue != 15 || in.OnlineRevenue != 181.67 || in.OnlineOrders != 3 {
		t.Fatalf("expected a proportional refund against the paid amount: %+v", in)
	}

	rateGuardExec(t, db, `alter table payment_orders drop column bonus_amount`)
	legacy := read()
	if legacy.OnlineRevenue != in.OnlineRevenue || legacy.TotalOrders != in.TotalOrders || legacy.BonusCreditTotal != 0 || legacy.BonusCreditRecords != 0 {
		t.Fatalf("legacy schema must also use the paid amount: %+v", legacy)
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

func TestOHLaoCashflowSummaryUsesBoundarySnapshotsAndExcludesPriorDayMidnightCapture(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("SUB2API_DATABASE_DSN", "")

	db := openTestDB(t)
	channelsRepo := storage.NewChannels(db)
	md := &storage.Channel{
		Name:           "MD",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://md.test",
		Username:       "u1",
		PasswordCipher: "c1",
		DiscountRate:   1.0,
	}
	six := &storage.Channel{
		Name:           "SIX",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://six.test",
		Username:       "u2",
		PasswordCipher: "c2",
		DiscountRate:   1.0,
	}
	hjm := &storage.Channel{
		Name:           "HJM",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://hjm.test",
		Username:       "u3",
		PasswordCipher: "c3",
		DiscountRate:   1.0,
	}
	for _, ch := range []*storage.Channel{md, six, hjm} {
		if err := channelsRepo.Create(ch); err != nil {
			t.Fatalf("create %s: %v", ch.Name, err)
		}
	}

	loc := ohlaoBillingLocation()
	now := time.Now().In(loc)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	yesterdayStart := todayStart.AddDate(0, 0, -1)
	todayStr := todayStart.Format("2006-01-02")
	yesterdayStr := yesterdayStart.Format("2006-01-02")
	midnightToday := todayStart.Add(time.Minute)
	midnightYesterday := yesterdayStart.Add(time.Minute)
	laterToday := todayStart.Add(19 * time.Hour)

	// Reconciliation boundaries captured at 00:01 each day.
	for _, rs := range []storage.ChannelReconciliationSnapshot{
		{ChannelID: md.ID, BoundaryDate: yesterdayStr, Balance: 10, TotalCompletedRecharge: 18886.2801, SampledAt: midnightYesterday},
		{ChannelID: six.ID, BoundaryDate: yesterdayStr, Balance: 10, TotalCompletedRecharge: 17517.2277, SampledAt: midnightYesterday},
		{ChannelID: hjm.ID, BoundaryDate: yesterdayStr, Balance: 10, TotalCompletedRecharge: 19370.0, SampledAt: midnightYesterday},
		{ChannelID: md.ID, BoundaryDate: todayStr, Balance: 30, TotalCompletedRecharge: 18986.2801, SampledAt: midnightToday},
		{ChannelID: six.ID, BoundaryDate: todayStr, Balance: 36, TotalCompletedRecharge: 17704.7327, SampledAt: midnightToday},
		{ChannelID: hjm.ID, BoundaryDate: todayStr, Balance: 30, TotalCompletedRecharge: 19400.0, SampledAt: midnightToday},
	} {
		if err := db.Create(&rs).Error; err != nil {
			t.Fatalf("create reconciliation snapshot: %v", err)
		}
	}

	// Latest totals after today's real recharges (+70 MD, +200 SIX, +0 HJM).
	for _, rt := range []storage.ChannelRechargeTotal{
		{ChannelID: md.ID, TotalAmount: 19056.2801, SampledAt: laterToday},
		{ChannelID: six.ID, TotalAmount: 17904.7327, SampledAt: laterToday},
		{ChannelID: hjm.ID, TotalAmount: 19400.0, SampledAt: laterToday},
	} {
		if err := db.Create(&rt).Error; err != nil {
			t.Fatalf("create recharge total: %v", err)
		}
	}

	// Snapshot rows include 00:01 cron captures (belonging to yesterday!) plus today's 19:00 captures.
	for _, snap := range []storage.ChannelRechargeSnapshot{
		{ChannelID: md.ID, ChannelName: md.Name, Kind: "recharge", DeltaAmount: 100, TotalAmount: 18986.2801, Source: "user_profile_total", Complete: true, SampledAt: midnightToday},
		{ChannelID: six.ID, ChannelName: six.Name, Kind: "recharge", DeltaAmount: 187.505, TotalAmount: 17704.7327, Source: "user_profile_total", Complete: true, SampledAt: midnightToday},
		{ChannelID: hjm.ID, ChannelName: hjm.Name, Kind: "recharge", DeltaAmount: 30, TotalAmount: 19400, Source: "user_profile_total", Complete: true, SampledAt: midnightToday},
		{ChannelID: md.ID, ChannelName: md.Name, Kind: "recharge", DeltaAmount: 70, TotalAmount: 19056.2801, Source: "user_profile_total", Complete: true, SampledAt: laterToday},
		{ChannelID: six.ID, ChannelName: six.Name, Kind: "recharge", DeltaAmount: 200, TotalAmount: 17904.7327, Source: "user_profile_total", Complete: true, SampledAt: laterToday},
	} {
		if err := db.Create(&snap).Error; err != nil {
			t.Fatalf("create snapshot: %v", err)
		}
	}

	// Manual external purchase today = 25.
	if err := db.Create(&storage.OHLaoBusinessExternalCost{
		CostDate:        todayStr,
		Amount:          25,
		Currency:        "USD",
		CostCategory:    "external_purchase",
		AttributionKind: "oauth_pool",
		AccountKind:     "oauth",
		EntityKind:      "manual_cost",
	}).Error; err != nil {
		t.Fatalf("create external cost: %v", err)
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
			t.Fatalf("decode: %v", err)
		}
		return resp.Data
	}

	// Today must be 70 + 200 = 270 (excluding yesterday's 317.505 captured at 00:01) + 25 manual = 295.
	today := doGet("/api/ohlao/cashflow-summary?range=today&force=1")
	if math.Abs(today.CashOut.DiscountedChannelRecharge-270) > 1e-4 {
		t.Fatalf("today discounted_channel_recharge = %v, want 270", today.CashOut.DiscountedChannelRecharge)
	}
	if math.Abs(today.CashOut.TotalPaid-295) > 1e-4 {
		t.Fatalf("today total_paid = %v, want 295", today.CashOut.TotalPaid)
	}
	if today.CashOut.RechargeRecords != 2 {
		t.Fatalf("today recharge_records = %d, want 2", today.CashOut.RechargeRecords)
	}

	// Yesterday must be 100 + 187.505 + 30 = 317.505.
	yesterday := doGet("/api/ohlao/cashflow-summary?range=custom&start=" + yesterdayStr + "&end=" + yesterdayStr + "&force=1")
	if math.Abs(yesterday.CashOut.DiscountedChannelRecharge-317.505) > 1e-4 {
		t.Fatalf("yesterday discounted_channel_recharge = %v, want 317.505", yesterday.CashOut.DiscountedChannelRecharge)
	}
}

func TestOHLaoCashflowCloneAndEmptyChannelsReturnsJSONArray(t *testing.T) {
	empty := ohlaoCashflowSummarySnapshot{Channels: []ohlaoCashflowChannelItem{}}
	cloned := cloneOHLaoCashflowSnapshot(empty)
	if cloned.Channels == nil {
		t.Fatalf("expected cloned empty Channels to remain non-nil slice, got nil")
	}
	raw, err := json.Marshal(cloned)
	if err != nil {
		t.Fatalf("marshal cloned snapshot: %v", err)
	}
	if string(raw) == "" || !containsSubstring(string(raw), `"channels":[]`) {
		t.Fatalf("expected JSON to encode empty channels as [], got: %s", string(raw))
	}

	nilCloned := cloneOHLaoCashflowSnapshot(ohlaoCashflowSummarySnapshot{})
	if nilCloned.Channels == nil {
		t.Fatalf("expected cloned nil Channels to normalize to empty non-nil slice, got nil")
	}
}

func containsSubstring(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
