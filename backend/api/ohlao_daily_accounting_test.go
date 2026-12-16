package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/connector"
	_ "github.com/bejix/upstream-ops/backend/connector/newapi"
	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type dailyUsageStatsChannelServiceStub struct {
	*channel.Service
}

func (s *dailyUsageStatsChannelServiceStub) Resolve(_ context.Context, c *storage.Channel) (*connector.Channel, error) {
	return &connector.Channel{
		ID: c.ID, Name: c.Name, Type: connector.ChannelType(c.Type), SiteURL: c.SiteURL,
		RechargeMultiplier: c.RechargeMultiplier, RechargeMultiplierMode: c.RechargeMultiplierMode,
	}, nil
}

func (s *dailyUsageStatsChannelServiceStub) ApplyHTTPConfig(any) {}

func (s *dailyUsageStatsChannelServiceStub) ApplyProxy(connector.Connector, *connector.Channel) {}

func (s *dailyUsageStatsChannelServiceStub) EnsureSession(context.Context, *storage.Channel, *connector.Channel, connector.Connector) (*connector.AuthSession, error) {
	return &connector.AuthSession{AccessToken: "test-token", UserID: "7"}, nil
}

func TestDailyAccountingClosurePersistsAndAggregatesConfirmedDay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})

	payload := map[string]any{
		"business_date":      "2026-07-16",
		"customer_revenue":   146.567144025,
		"channel_cost":       139.9345,
		"external_cost":      1.25,
		"administrator_cost": 1.2122037,
		"channel_details": []map[string]any{{
			"channel_id": 7, "channel_name": "APISHOP", "customer_revenue": 146.567144025,
			"administrator_cost": 1.2122037, "channel_cost": 139.9345,
			"requests": 42, "cost_coverage_complete": true,
		}},
		"note": "7月16日确认",
	}
	body, _ := json.Marshal(payload)
	request := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting-closures", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures?range=custom&start=2026-07-01&end=2026-07-31", nil)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data ohlaoDailyAccountingSnapshot `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Data.Summary.ConfirmedDays != 1 || len(response.Data.Items) != 1 {
		t.Fatalf("snapshot = %+v", response.Data)
	}
	item := response.Data.Items[0]
	if item.BusinessDate != "2026-07-16" || math.Abs(item.OperatingProfit-5.382644025) > 0.000000001 || math.Abs(item.ChannelMargin-6.632644025) > 0.000000001 {
		t.Fatalf("closure = %+v", item)
	}
	if len(item.ChannelDetails) != 1 || math.Abs(item.ChannelDetails[0].ChannelMargin-6.632644025) > 0.000000001 {
		t.Fatalf("channel details = %+v", item.ChannelDetails)
	}
	if len(response.Data.PendingDates) != 30 {
		t.Fatalf("pending dates = %d, want 30", len(response.Data.PendingDates))
	}
}

func TestDailyAccountingClosureViewRecomputesLegacyChannelMargin(t *testing.T) {
	legacy := storage.OHLaoDailyAccountingClosure{
		CustomerRevenue:    0.1423472,
		AdministratorCost:  2.15456664,
		ChannelCost:        1.6693,
		ChannelMargin:      0.62761384,
		ChannelDetailsJSON: `[{"channel_id":7,"channel_name":"APISHOP","customer_revenue":0.1423472,"administrator_cost":2.15456664,"channel_cost":1.6693,"channel_margin":0.62761384}]`,
	}
	view, err := dailyAccountingClosureView(legacy)
	if err != nil {
		t.Fatalf("view legacy closure: %v", err)
	}
	want := 0.1423472 - 1.6693
	if math.Abs(view.ChannelMargin-want) > 0.000000001 || len(view.ChannelDetails) != 1 || math.Abs(view.ChannelDetails[0].ChannelMargin-want) > 0.000000001 {
		t.Fatalf("legacy margin = %v / %v, want %v", view.ChannelMargin, view.ChannelDetails[0].ChannelMargin, want)
	}
}

func TestDailyAccountingSelectedMonthAndXLSXExport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})
	row, err := dailyAccountingRowFromInput(ohlaoDailyAccountingClosureInput{
		BusinessDate: "2026-07-16", CustomerRevenue: 20.123456789012,
		ChannelCost: 10.5, ExternalCost: 1.25, AdministratorCost: 2,
	})
	if err != nil {
		t.Fatalf("build closure: %v", err)
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create closure: %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures?range=month&month=2026-07", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data ohlaoDailyAccountingSnapshot `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Data.RangeLabel != "2026年07月" || response.Data.RangeStart != "2026-07-01" || response.Data.RangeEnd != "2026-07-31" || len(response.Data.Items) != 1 {
		t.Fatalf("selected month snapshot = %+v", response.Data)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures.xlsx?range=month&month=2026-07", nil)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("export status = %d content-type = %q body = %s", recorder.Code, recorder.Header().Get("Content-Type"), recorder.Body.String())
	}
	archive, err := zip.NewReader(bytes.NewReader(recorder.Body.Bytes()), int64(recorder.Body.Len()))
	if err != nil {
		t.Fatalf("open xlsx: %v", err)
	}
	foundDate := false
	for _, file := range archive.File {
		if file.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("open worksheet: %v", err)
		}
		content, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			t.Fatalf("read worksheet: %v", err)
		}
		foundDate = strings.Contains(string(content), "2026-07-16") && strings.Contains(string(content), "20.123456789012")
	}
	if !foundDate {
		t.Fatal("xlsx worksheet does not contain the selected month closure")
	}
}

func TestDailyAccountingClosureUpdateUsesVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})

	createBody := []byte(`{"business_date":"2026-07-17","customer_revenue":20,"channel_cost":10,"external_cost":1,"administrator_cost":2,"channel_details":[]}`)
	request := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting-closures", bytes.NewReader(createBody))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var created struct {
		Data ohlaoDailyAccountingClosureView `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}

	updateBody := []byte(`{"business_date":"2026-07-17","customer_revenue":22,"channel_cost":10,"external_cost":1,"administrator_cost":2,"channel_details":[],"version":1}`)
	request = httptest.NewRequest(http.MethodPut, "/api/ohlao/daily-accounting-closures/"+itoa(created.Data.ID), bytes.NewReader(updateBody))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("update status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var updated struct {
		Data ohlaoDailyAccountingClosureView `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode update: %v", err)
	}
	if updated.Data.Version != 2 || updated.Data.OperatingProfit != 11 {
		t.Fatalf("updated closure = %+v", updated.Data)
	}

	request = httptest.NewRequest(http.MethodPut, "/api/ohlao/daily-accounting-closures/"+itoa(created.Data.ID), bytes.NewReader(updateBody))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("stale update status = %d body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestDailyAccountingRawSnapshotIsolatedUntilExplicitAdoption(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})

	closure, err := dailyAccountingRowFromInput(ohlaoDailyAccountingClosureInput{
		BusinessDate: "2026-07-18", CustomerRevenue: 100,
		ChannelCost: 60, ExternalCost: 5, AdministratorCost: 8,
	})
	if err != nil {
		t.Fatalf("build closure: %v", err)
	}
	if err := db.Create(&closure).Error; err != nil {
		t.Fatalf("create closure: %v", err)
	}

	rawBody := []byte(`{"business_date":"2026-07-18","customer_revenue":110,"channel_cost":65,"external_cost":6,"administrator_cost":9,"channel_details":[{"channel_id":7,"channel_name":"raw","customer_revenue":110,"administrator_cost":9,"channel_cost":65,"requests":10,"cost_coverage_complete":true}],"verified_channels":1,"warning_channels":0}`)
	request := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting-closures/"+itoa(closure.ID)+"/raw-snapshot", bytes.NewReader(rawBody))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save raw status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures?range=custom&start=2026-07-18&end=2026-07-18", nil)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var listed struct {
		Data ohlaoDailyAccountingSnapshot `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed.Data.Items) != 1 || listed.Data.Items[0].RawSnapshot == nil {
		t.Fatalf("listed closure = %+v", listed.Data.Items)
	}
	if listed.Data.Items[0].CustomerRevenue != 100 || listed.Data.Items[0].RawSnapshot.CustomerRevenue != 110 {
		t.Fatalf("raw snapshot mutated confirmed account: %+v", listed.Data.Items[0])
	}

	latestBody := []byte(`{"business_date":"2026-07-18","customer_revenue":120,"channel_cost":70,"external_cost":7,"administrator_cost":10,"channel_details":[{"channel_id":7,"channel_name":"latest","customer_revenue":120,"administrator_cost":10,"channel_cost":70,"requests":11,"cost_coverage_complete":true}],"verified_channels":0,"warning_channels":1,"collection_status":"partial","collection_error":"upstream timeout"}`)
	request = httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting-closures/"+itoa(closure.ID)+"/raw-snapshot", bytes.NewReader(latestBody))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save latest raw status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures?range=custom&start=2026-07-18&end=2026-07-18", nil)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if err := json.Unmarshal(recorder.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode latest list: %v", err)
	}
	item := listed.Data.Items[0]
	if item.RawSnapshot == nil || item.LatestRawSnapshot == nil || item.RawSnapshot.CustomerRevenue != 110 || item.LatestRawSnapshot.CustomerRevenue != 120 || item.LatestRawSnapshot.CollectionStatus != "partial" {
		t.Fatalf("frozen/latest raw snapshots = %+v", item)
	}

	adopt := func(source string, at time.Time) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(ohlaoDailyAccountingAdoptRawInput{Version: closure.Version, Source: source, CollectedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting-closures/"+itoa(closure.ID)+"/adopt-raw", bytes.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := adopt("latest", item.LatestRawSnapshot.CollectedAt); w.Code != http.StatusConflict {
		t.Fatalf("partial retry accepted: %d %s", w.Code, w.Body.String())
	}
	if w := adopt("", time.Time{}); w.Code != http.StatusBadRequest {
		t.Fatalf("ambiguous adoption: %d", w.Code)
	}
	adoptBody := []byte(`{"version":1,"source":"frozen"}`)
	request = httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting-closures/"+itoa(closure.ID)+"/adopt-raw", bytes.NewReader(adoptBody))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("adopt raw status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var adopted struct {
		Data ohlaoDailyAccountingClosureView `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &adopted); err != nil {
		t.Fatalf("decode adopted closure: %v", err)
	}
	if adopted.Data.Version != 2 || adopted.Data.CustomerRevenue != 110 || adopted.Data.ChannelCost != 65 || adopted.Data.OperatingProfit != 39 {
		t.Fatalf("adopted closure = %+v", adopted.Data)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting-closures/"+itoa(closure.ID)+"/adopt-raw", bytes.NewReader(adoptBody))
	request.Header.Set("Content-Type", "application/json")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("stale adopt status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	closure.Version = adopted.Data.Version
	var complete ohlaoDailyAccountingRawSnapshotInput
	if err := json.Unmarshal(rawBody, &complete); err != nil {
		t.Fatal(err)
	}
	complete.CustomerRevenue = 130
	if err := persistOHLaoDailyAccountingRawSnapshot(context.Background(), &Deps{DB: db}, closure, complete); err != nil {
		t.Fatal(err)
	}
	var updated storage.OHLaoDailyAccountingRawSnapshot
	if err := db.First(&updated).Error; err != nil {
		t.Fatal(err)
	}
	latest := dailyAccountingLatestRawSnapshotView(updated)
	if latest == nil || updated.CustomerRevenue != 110 {
		t.Fatal("retry did not preserve first capture")
	}
	if w := adopt("latest", item.LatestRawSnapshot.CollectedAt); w.Code != http.StatusConflict {
		t.Fatalf("stale retry accepted: %d", w.Code)
	}
	if w := adopt("latest", latest.CollectedAt); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"customer_revenue":130`) {
		t.Fatalf("complete retry not adopted: %d %s", w.Code, w.Body.String())
	}
}

func TestDailyAccountingFailedAttemptIsRetainedWithoutConfirmedLedger(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	wantDate := "2026-07-19"
	wantErr := errors.New("upstream unavailable")
	if err := persistOHLaoDailyAccountingFailedAttempt(ctx, &Deps{DB: db}, wantDate, wantErr); err != nil {
		t.Fatalf("persist failed attempt: %v", err)
	}
	var raw storage.OHLaoDailyAccountingRawSnapshot
	if err := db.Where("business_date = ?", wantDate).First(&raw).Error; err != nil {
		t.Fatalf("load failed attempt: %v", err)
	}
	if raw.CollectionStatus != "failed" || raw.CollectionError != wantErr.Error() {
		t.Fatalf("failed attempt = %+v", raw)
	}
	var closures int64
	if err := db.Model(&storage.OHLaoDailyAccountingClosure{}).Where("business_date = ?", wantDate).Count(&closures).Error; err != nil {
		t.Fatalf("count closures: %v", err)
	}
	if closures != 0 {
		t.Fatalf("failed attempt created a confirmed ledger: %d", closures)
	}
}

func TestDailyAccountingCollectsUpstreamUsagePageStats(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/usage/stats":
			q := r.URL.Query()
			if q.Get("start_date") != "2026-08-03" || q.Get("end_date") != "2026-08-03" || q.Get("timezone") != "Asia/Shanghai" {
				t.Fatalf("usage stats query = %q", r.URL.RawQuery)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
				t.Fatalf("authorization = %q", got)
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"total_actual_cost":314.713,"total_requests":57885}}`))
		case "/api/v1/payment/checkout-info":
			_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"balance_recharge_multiplier":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	db := openTestDB(t)
	channels := storage.NewChannels(db)
	channelRow := &storage.Channel{
		Name: "Upstream-B Sub2API", Type: storage.ChannelTypeSub2API, SiteURL: upstream.URL,
		Username: "test", PasswordCipher: "cipher", MonitorEnabled: true,
	}
	if err := channels.Create(channelRow); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{
		DB: db, Channels: channels, ChannelSvc: &dailyUsageStatsChannelServiceStub{},
	})
	payload, _ := json.Marshal(map[string]any{
		"business_date": "2026-08-03",
		"channel_ids":   []uint{channelRow.ID},
	})
	request := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting/upstream-stats", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("collect status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data ohlaoDailyAccountingUpstreamStatsView `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Data.Succeeded != 1 || response.Data.Failed != 0 || len(response.Data.Items) != 1 {
		t.Fatalf("collection summary = %+v", response.Data)
	}
	item := response.Data.Items[0]
	if !item.Success || item.Cost != 314.713 || item.Requests != 57885 || item.UsageURL != upstream.URL+"/usage" {
		t.Fatalf("collection item = %+v", item)
	}
}

func TestDailyAccountingCollectsNewAPINaturalDayCost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	loc := ohlaoBillingLocation()
	wantStart := time.Date(2026, 8, 3, 0, 0, 0, 0, loc)
	wantEnd := wantStart.AddDate(0, 0, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000}}`))
		case "/api/log/self/stat":
			query := r.URL.Query()
			if query.Get("type") != "0" || query.Get("token_name") != "" || query.Get("model_name") != "" || query.Get("group") != "" {
				t.Fatalf("newapi stat filters = %q", r.URL.RawQuery)
			}
			if query.Get("start_timestamp") != strconv.FormatInt(wantStart.Unix(), 10) || query.Get("end_timestamp") != strconv.FormatInt(wantEnd.Unix(), 10) {
				t.Fatalf("newapi stat range = %q", r.URL.RawQuery)
			}
			if r.Header.Get("Authorization") != "test-token" || r.Header.Get("New-Api-User") != "7" {
				t.Fatalf("newapi auth headers = authorization:%q user:%q", r.Header.Get("Authorization"), r.Header.Get("New-Api-User"))
			}
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1250000}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	db := openTestDB(t)
	channels := storage.NewChannels(db)
	channelRow := &storage.Channel{
		Name: "ZY", Type: storage.ChannelTypeNewAPI, SiteURL: upstream.URL,
		Username: "test", PasswordCipher: "cipher", MonitorEnabled: true,
	}
	if err := channels.Create(channelRow); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{
		DB: db, Channels: channels, ChannelSvc: &dailyUsageStatsChannelServiceStub{},
	})
	payload, _ := json.Marshal(map[string]any{
		"business_date": "2026-08-03",
		"channel_ids":   []uint{channelRow.ID},
	})
	request := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting/upstream-stats", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("collect status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data ohlaoDailyAccountingUpstreamStatsView `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Data.Succeeded != 1 || response.Data.Failed != 0 || len(response.Data.Items) != 1 {
		t.Fatalf("collection summary = %+v", response.Data)
	}
	item := response.Data.Items[0]
	if !item.Success || item.Cost != 2.5 || item.Requests != 0 || item.UsageURL != upstream.URL+"/console/log" {
		t.Fatalf("collection item = %+v", item)
	}
}

func TestDailyAccountingUpstreamCollectionRequiresExplicitChannelSelection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{
		DB: db, Channels: storage.NewChannels(db), ChannelSvc: &dailyUsageStatsChannelServiceStub{},
	})
	businessDate := ohlaoBillingDayStart(time.Now().In(ohlaoBillingLocation())).AddDate(0, 0, -1).Format("2006-01-02")
	payload, _ := json.Marshal(map[string]any{"business_date": businessDate, "channel_ids": []uint{}})
	request := httptest.NewRequest(http.MethodPost, "/api/ohlao/daily-accounting/upstream-stats", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("empty channel selection status = %d body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestDailyAccountingTotalListsPendingDatesFromEarliestEvidence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	loc := ohlaoBillingLocation()
	today := ohlaoBillingDayStart(time.Now().In(loc))
	earliest := today.AddDate(0, 0, -3)
	if err := db.Create(&storage.ChannelCostDaily{
		ChannelID: 1,
		CostDate:  earliest.Format("2006-01-02"),
		Cost:      1,
		Source:    storage.ChannelCostSourceUsageRecords,
		SyncedAt:  time.Now(),
	}).Error; err != nil {
		t.Fatalf("create daily cost: %v", err)
	}

	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})
	request := httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures?range=total", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Data ohlaoDailyAccountingSnapshot `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Data.PendingDates) != 3 {
		t.Fatalf("pending dates = %#v, want three days", response.Data.PendingDates)
	}
	if got := response.Data.PendingDates[len(response.Data.PendingDates)-1]; got != earliest.Format("2006-01-02") {
		t.Fatalf("earliest pending date = %q, want %q", got, earliest.Format("2006-01-02"))
	}
}

func TestOHLaoDailyAccountingClosureIncludeDetailsFalseAndGetByID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := openTestDB(t)
	closure := storage.OHLaoDailyAccountingClosure{
		BusinessDate:       "2026-11-28",
		CustomerRevenue:    120,
		ChannelCost:        80,
		OperatingProfit:    40,
		ChannelDetailsJSON: `[{"channel_id":1,"channel_name":"Alpha","channel_type":"sub2api","customer_revenue":120,"channel_cost":80,"channel_margin":40,"requests":100,"cost_coverage_complete":true}]`,
	}
	if err := db.Create(&closure).Error; err != nil {
		t.Fatalf("create closure: %v", err)
	}
	router := gin.New()
	registerOHLao(router.Group("/api"), &Deps{DB: db})

	listReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures?range=total&include_details=false", nil)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", listRec.Code, listRec.Body.String())
	}
	var listRes struct {
		Data ohlaoDailyAccountingSnapshot `json:"data"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listRes); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listRes.Data.Items) != 1 || len(listRes.Data.Items[0].ChannelDetails) != 0 {
		t.Fatalf("expected stripped channel_details in compact list, got %+v", listRes.Data.Items)
	}
	if len(listRes.Data.ChannelSummary) != 1 || listRes.Data.ChannelSummary[0].ChannelName != "Alpha" || listRes.Data.ChannelSummary[0].ChannelMargin != 40 {
		t.Fatalf("expected channel_summary aggregated before stripping, got %+v", listRes.Data.ChannelSummary)
	}

	detailReq := httptest.NewRequest(http.MethodGet, "/api/ohlao/daily-accounting-closures/"+itoa(closure.ID), nil)
	detailRec := httptest.NewRecorder()
	router.ServeHTTP(detailRec, detailReq)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("detail status = %d body = %s", detailRec.Code, detailRec.Body.String())
	}
	var detailRes struct {
		Data ohlaoDailyAccountingClosureView `json:"data"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detailRes); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if len(detailRes.Data.ChannelDetails) != 1 || detailRes.Data.ChannelDetails[0].ChannelName != "Alpha" {
		t.Fatalf("expected full channel_details from detail endpoint, got %+v", detailRes.Data.ChannelDetails)
	}
}

func itoa(value uint) string {
	return fmt.Sprintf("%d", value)
}
