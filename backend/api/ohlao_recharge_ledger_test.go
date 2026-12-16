package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestOHLaoRechargeLedgerReturnsPersistentBaselineAndRangeDelta(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	rates := storage.NewRates(db)
	balance := 6.6578
	channel := &storage.Channel{
		Name:           "Upstream-D Sub2API",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://example.com",
		Username:       "ops@example.com",
		PasswordCipher: "x",
		MonitorEnabled: true,
		LastBalance:    &balance,
	}
	if err := channels.Create(channel); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	base := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	if err := rates.UpsertChannelRechargeTotal(channel.ID, 0, 710, base.Add(24*time.Hour)); err != nil {
		t.Fatalf("save recharge total: %v", err)
	}
	if _, err := rates.RecordChannelRechargeSnapshot(&storage.ChannelRechargeSnapshot{
		ChannelID:   channel.ID,
		ChannelName: channel.Name,
		TotalAmount: 660,
		Balance:     &balance,
		Source:      "user_profile_total",
		Complete:    true,
		SampledAt:   base,
	}); err != nil {
		t.Fatalf("save baseline: %v", err)
	}
	if _, err := rates.RecordChannelRechargeSnapshot(&storage.ChannelRechargeSnapshot{
		ChannelID:   channel.ID,
		ChannelName: channel.Name,
		TotalAmount: 710,
		Balance:     &balance,
		Source:      "user_profile_total",
		Complete:    true,
		SampledAt:   base.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("save recharge: %v", err)
	}
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: channel.ID, CostDate: "2026-07-02", Cost: 12,
		Source: storage.ChannelCostSourceUsageRecords, SyncedAt: base.Add(24 * time.Hour),
	}).Error; err != nil {
		t.Fatalf("save daily cost: %v", err)
	}
	if err := db.Create(&storage.ChannelReconciliationSnapshot{
		ChannelID: channel.ID, BoundaryDate: "2026-07-02", Balance: 100,
		TotalCompletedRecharge: 660, SampledAt: base.Add(12 * time.Hour),
	}).Error; err != nil {
		t.Fatalf("save opening balance: %v", err)
	}
	if err := db.Create(&storage.ChannelReconciliationSnapshot{
		ChannelID: channel.ID, BoundaryDate: "2026-07-03", Balance: 138,
		TotalCompletedRecharge: 710, SampledAt: base.Add(36 * time.Hour),
	}).Error; err != nil {
		t.Fatalf("save closing balance: %v", err)
	}

	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db, Channels: channels, Rates: rates})
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/recharge-ledger?start=2026-07-02&end=2026-07-02", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Data ohlaoRechargeLedgerSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Data.Summary.TotalRecharge != 710 || response.Data.Summary.RangeRecharge != 50 || response.Data.Summary.RangeConsumption != 12 || response.Data.Summary.EndingBalance != 138 {
		t.Fatalf("summary = %+v", response.Data.Summary)
	}
	if len(response.Data.Items) != 1 || response.Data.Items[0].Kind != "recharge" {
		t.Fatalf("items = %+v", response.Data.Items)
	}
	if len(response.Data.Channels) != 1 || response.Data.Channels[0].ConsumedTotal == nil || response.Data.Channels[0].RangeRecharge != 50 || response.Data.Channels[0].RangeConsumption == nil || *response.Data.Channels[0].RangeConsumption != 12 || response.Data.Channels[0].OpeningBalance == nil || *response.Data.Channels[0].OpeningBalance != 100 || response.Data.Channels[0].EndingBalance == nil || *response.Data.Channels[0].EndingBalance != 138 {
		t.Fatalf("channels = %+v", response.Data.Channels)
	}
}

func TestOHLaoRechargeLedgerIncludesUnsyncedSub2APIChannels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	channel := &storage.Channel{
		Name:     "新增 Sub2API",
		Type:     storage.ChannelTypeSub2API,
		SiteURL:  "https://example.com",
		Username: "ops@example.com",
	}
	if err := channels.Create(channel); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db, Channels: channels})
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/recharge-ledger", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Data ohlaoRechargeLedgerSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Data.Channels) != 1 {
		t.Fatalf("channels = %+v", response.Data.Channels)
	}
	item := response.Data.Channels[0]
	if item.ChannelID != channel.ID || item.ChannelName != channel.Name || item.TotalAmount != 0 || item.Complete || item.SampledAt != nil {
		t.Fatalf("channel = %+v", item)
	}
	if response.Data.Summary.Channels != 1 || response.Data.Summary.BalanceComplete {
		t.Fatalf("summary = %+v", response.Data.Summary)
	}
}

func TestOHLaoRechargeLedgerHidesArchivedByDefaultAndAllowsPartialDaysConsumption(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	channels := storage.NewChannels(db)
	rates := storage.NewRates(db)
	bal := 12.0
	activeCh := &storage.Channel{Name: "Active Sub2API", Type: storage.ChannelTypeSub2API, SiteURL: "https://a.example.com", Username: "u1", MonitorEnabled: true, LastBalance: &bal}
	archivedCh := &storage.Channel{Name: "Archived Sub2API", Type: storage.ChannelTypeSub2API, SiteURL: "https://b.example.com", Username: "u2", MonitorEnabled: false, LastBalance: &bal}
	if err := channels.Create(activeCh); err != nil {
		t.Fatalf("create active: %v", err)
	}
	if err := channels.Create(archivedCh); err != nil {
		t.Fatalf("create archived: %v", err)
	}
	now := time.Now()
	if err := db.Model(archivedCh).Update("archived_at", &now).Error; err != nil {
		t.Fatalf("archive channel: %v", err)
	}
	_ = rates.UpsertChannelRechargeTotal(activeCh.ID, 1, 100, now)
	_ = rates.UpsertChannelRechargeTotal(archivedCh.ID, 1, 200, now)
	_ = db.Create(&storage.ChannelCostDaily{
		ChannelID: activeCh.ID, CostDate: "2026-07-02", Cost: 8,
		Source: storage.ChannelCostSourceUsageRecords, SyncedAt: now,
	}).Error

	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db, Channels: channels, Rates: rates})

	// Default 30d range should hide archivedCh and mark activeCh consumption_complete=true despite only 1 day having traffic.
	req := httptest.NewRequest(http.MethodGet, "/api/ohlao/recharge-ledger?start=2026-07-01&end=2026-07-30", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Data ohlaoRechargeLedgerSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(res.Data.Channels) != 1 || res.Data.Channels[0].ChannelID != activeCh.ID {
		t.Fatalf("expected only active channel, got %+v", res.Data.Channels)
	}
	if !res.Data.Channels[0].ConsumptionComplete {
		t.Fatalf("expected partial-day traffic channel to be consumption_complete=true")
	}

	// include_archived=true exposes archivedCh marked Archived=true.
	req2 := httptest.NewRequest(http.MethodGet, "/api/ohlao/recharge-ledger?start=2026-07-01&end=2026-07-30&include_archived=true", nil)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	var res2 struct {
		Data ohlaoRechargeLedgerSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &res2); err != nil {
		t.Fatalf("decode archived: %v", err)
	}
	if len(res2.Data.Channels) != 2 {
		t.Fatalf("expected 2 channels with include_archived=true, got %+v", res2.Data.Channels)
	}
}
