package sub2api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestSetHTTPConfigAppliesUserAgentAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "custom-agent" {
			t.Fatalf("user agent = %q", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{}}`))
	}))
	defer srv.Close()

	c := New()
	c.SetHTTPConfig(connector.HTTPConfig{
		Timeout:   45 * time.Second,
		UserAgent: "custom-agent",
	})
	if c.http.GetClient().Timeout != 45*time.Second {
		t.Fatalf("timeout = %s", c.http.GetClient().Timeout)
	}
	if _, err := c.getJSON(context.Background(), srv.URL, nil); err != nil {
		t.Fatalf("getJSON: %v", err)
	}
}

func TestLoginAddsExtraParams(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["email"] != "u" || body["password"] != "p" || body["device_id"] != "d1" {
			t.Fatalf("body = %#v", body)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"access_token":"token","refresh_token":"refresh","expires_in":3600}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	session, err := c.Login(context.Background(), &connector.Channel{
		SiteURL:          srv.URL,
		Username:         "u",
		Password:         "p",
		LoginExtraParams: map[string]any{"device_id": "d1"},
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if session.AccessToken != "token" {
		t.Fatalf("session = %#v", session)
	}
	if session.RefreshToken != "refresh" {
		t.Fatalf("refresh token = %q, want refresh", session.RefreshToken)
	}
}

func TestRefreshSession(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["refresh_token"] != "old-refresh" {
			t.Fatalf("refresh_token = %q", body["refresh_token"])
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"access_token":"new-token","refresh_token":"new-refresh","expires_in":3600}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	session, err := c.RefreshSession(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{RefreshToken: "old-refresh"})
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	if session.AccessToken != "new-token" {
		t.Fatalf("access token = %q, want new-token", session.AccessToken)
	}
	if session.RefreshToken != "new-refresh" {
		t.Fatalf("refresh token = %q, want new-refresh", session.RefreshToken)
	}
	if time.Until(session.ExpiresAt) <= 0 {
		t.Fatalf("expires at = %s, want future", session.ExpiresAt)
	}
}

func TestGetCosts(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/usage/dashboard/stats", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"today_actual_cost":1.23,"total_actual_cost":45.67}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	res, err := c.GetCosts(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{
		AccessToken: "token",
	})
	if err != nil {
		t.Fatalf("GetCosts: %v", err)
	}
	if res.TodayCost != 1.23 {
		t.Fatalf("today cost = %v, want 1.23", res.TodayCost)
	}
	if res.TotalCost != 45.67 {
		t.Fatalf("total cost = %v, want 45.67", res.TotalCost)
	}
}

func TestGetCostsAppliesUpstreamRechargeMultiplier(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/usage/dashboard/stats", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"today_actual_cost":14.4,"total_actual_cost":72}}`))
	})
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"balance_recharge_multiplier":7.2}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	res, err := c.GetCosts(context.Background(), &connector.Channel{
		SiteURL:                srv.URL,
		RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
	}, &connector.AuthSession{
		AccessToken: "token",
	})
	if err != nil {
		t.Fatalf("GetCosts: %v", err)
	}
	if res.TodayCost != 2 {
		t.Fatalf("today cost = %v, want 2", res.TodayCost)
	}
	if res.TotalCost != 10 {
		t.Fatalf("total cost = %v, want 10", res.TotalCost)
	}
}

func TestGetCostForRangeUsesUsageRecordsForEachKey(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/keys", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page_size") != "1000" {
			t.Fatalf("key page size = %q", r.URL.Query().Get("page_size"))
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"items":[{"id":2}],"total":1,"page":1,"page_size":1000,"pages":1}}`))
	})
	mux.HandleFunc("/api/v1/usage", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("start_date") != "2026-07-15" || q.Get("end_date") != "2026-07-16" || q.Get("timezone") != "Asia/Shanghai" {
			t.Fatalf("usage query = %q", r.URL.RawQuery)
		}
		switch q.Get("api_key_id") {
		case "":
			_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"items":[{"id":101,"api_key_id":2,"actual_cost":0.250049,"created_at":"2026-07-15T10:00:00+08:00"},{"id":102,"api_key_id":2,"actual_cost":0.250049,"created_at":"2026-07-15T11:00:00+08:00"},{"id":201,"api_key_id":9,"actual_cost":0.750049,"created_at":"2026-07-16T09:00:00+08:00"},{"id":202,"api_key_id":9,"actual_cost":0,"created_at":"2026-07-16T12:00:00+08:00"}],"total":4,"page":1,"page_size":1000,"pages":1}}`))
		case "2":
			_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"items":[{"id":101,"api_key_id":2,"actual_cost":0.250049,"created_at":"2026-07-15T10:00:00+08:00"},{"id":102,"api_key_id":2,"actual_cost":0.250049,"created_at":"2026-07-15T11:00:00+08:00"}],"total":2,"page":1,"page_size":1000,"pages":1}}`))
		default:
			t.Fatalf("unexpected api_key_id = %q", q.Get("api_key_id"))
		}
	})
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"balance_recharge_multiplier":1}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 7, 15, 0, 0, 0, 0, loc)
	res, err := New().GetCostForRange(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "token"}, start, start.AddDate(0, 0, 2))
	if err != nil {
		t.Fatalf("GetCostForRange: %v", err)
	}
	if diff := res.Cost - 1.250147; diff < -0.0000000001 || diff > 0.0000000001 || len(res.Daily) != 2 {
		t.Fatalf("range result = %#v", res)
	}
	if diff := res.Daily[0].Cost - 0.500098; res.Daily[0].Date != "2026-07-15" || diff < -0.0000000001 || diff > 0.0000000001 || !res.Daily[0].Observed {
		t.Fatalf("first daily point = %#v", res.Daily[0])
	}
	if diff := res.Daily[1].Cost - 0.750049; res.Daily[1].Date != "2026-07-16" || diff < -0.0000000001 || diff > 0.0000000001 || !res.Daily[1].Observed {
		t.Fatalf("second daily point = %#v", res.Daily[1])
	}
}

func TestGetUsagePageStatsForRangeUsesUpstreamUsageAggregate(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/usage/stats", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("start_date") != "2026-08-03" || q.Get("end_date") != "2026-08-03" || q.Get("timezone") != "Asia/Shanghai" {
			t.Fatalf("usage stats query = %q", r.URL.RawQuery)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer token" {
			t.Fatalf("authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"total_actual_cost":314.713,"total_requests":57885}}`))
	})
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"balance_recharge_multiplier":1}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	start := time.Date(2026, 8, 3, 0, 0, 0, 0, loc)
	res, err := New().GetUsagePageStatsForRange(
		context.Background(),
		&connector.Channel{SiteURL: srv.URL},
		&connector.AuthSession{AccessToken: "token"},
		start,
		start.AddDate(0, 0, 1),
	)
	if err != nil {
		t.Fatalf("GetUsagePageStatsForRange: %v", err)
	}
	if res.Cost != 314.713 || res.Requests != 57885 || res.SourceURL != srv.URL+"/usage" {
		t.Fatalf("usage page stats = %#v", res)
	}
}

func TestGetCostsFallsBackToUsageStatsAndPreservesTotal(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/usage/dashboard/stats", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/api/v1/usage/stats", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("timezone") != "Asia/Shanghai" {
			t.Fatalf("timezone = %q", r.URL.Query().Get("timezone"))
		}
		if r.URL.Query().Get("start_date") == "" || r.URL.Query().Get("end_date") == "" {
			t.Fatalf("missing date range: %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"total_actual_cost":12.3456,"total_requests":42}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := New().GetCosts(
		context.Background(),
		&connector.Channel{SiteURL: srv.URL},
		&connector.AuthSession{AccessToken: "token"},
	)
	if err != nil {
		t.Fatalf("GetCosts: %v", err)
	}
	if res.TodayCost != 12.3456 || res.TotalCost != 0 || !res.PreserveTotalCost {
		t.Fatalf("cost result = %#v", res)
	}
}

func TestGetBalanceAppliesManualRechargeMultiplier(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"balance":12.5}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	multiplier := 3.0
	res, err := c.GetBalance(context.Background(), &connector.Channel{
		SiteURL:                srv.URL,
		RechargeMultiplier:     &multiplier,
		RechargeMultiplierMode: connector.RechargeMultiplierModeMultiply,
	}, &connector.AuthSession{
		AccessToken: "token",
	})
	if err != nil {
		t.Fatalf("GetBalance: %v", err)
	}
	if res.Balance != 37.5 {
		t.Fatalf("balance = %v, want 37.5", res.Balance)
	}
}

func TestGetRechargeInfo(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"methods":{"alipay_direct":{"payment_type":"alipay","currency":"CNY","fee_rate":0,"single_min":5,"single_max":100},"wxpay":{"payment_type":"wxpay","currency":"CNY","fee_rate":0,"single_min":8,"single_max":80},"stripe":{"payment_type":"stripe","single_min":10,"single_max":90}},"global_min":5,"global_max":100,"help_text":"请联系客服","help_image_url":"https://img.example/help.png","alipay_force_qrcode":true}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetRechargeInfo(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetRechargeInfo: %v", err)
	}
	if len(info.Methods) != 2 {
		t.Fatalf("methods len = %d, want 2", len(info.Methods))
	}
	if info.Methods[0].Type != "alipay" || info.Methods[1].Type != "wxpay" {
		t.Fatalf("methods = %#v", info.Methods)
	}
	if !info.AlipayForceQRCode {
		t.Fatal("want force qrcode")
	}
}

func TestGetRechargeInfoFiltersUnavailable(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"methods":{"alipay":{"single_min":5,"single_max":100,"available":false},"wxpay":{"single_min":8,"single_max":80,"available":true}},"global_min":5,"global_max":100}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetRechargeInfo(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetRechargeInfo: %v", err)
	}
	if len(info.Methods) != 1 || info.Methods[0].Type != "wxpay" {
		t.Fatalf("methods = %#v", info.Methods)
	}
}

func TestGetRechargeInfoFallsBackToAvailableAlias(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"methods":{"alipay":{"single_min":50,"single_max":60,"available":false},"alipay_direct":{"single_min":5,"single_max":100,"available":true}},"global_min":5,"global_max":100}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetRechargeInfo(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetRechargeInfo: %v", err)
	}
	if len(info.Methods) != 1 || info.Methods[0].Type != "alipay" || info.Methods[0].MinAmount != 5 {
		t.Fatalf("methods = %#v", info.Methods)
	}
}

func TestGetRechargeLedgerPrefersRedeemHistory(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/redeem/history", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":[{"id":1,"type":"balance","value":20,"status":"used"},{"id":2,"type":"admin_balance","value":15,"status":"used"},{"id":3,"type":"balance","value":-3,"status":"used"},{"id":4,"type":"concurrency","value":8,"status":"used"}]}`))
	})
	mux.HandleFunc("/api/v1/payment/orders/my", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("payment order fallback must not run when redeem history is available")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res, err := New().GetRechargeLedger(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetRechargeLedger: %v", err)
	}
	if res.CompletedOrders != 2 || res.TotalCompletedAmount != 35 {
		t.Fatalf("ledger = %#v, want 2 credits totaling 35", res)
	}
	if res.Source != "redeem_history" || !res.Complete || res.ObservedItems != 4 {
		t.Fatalf("redeem history metadata = %#v", res)
	}
}

func TestGetRechargeLedgerPrefersProfileRechargeTotal(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"total_recharged":100}}`))
	})
	mux.HandleFunc("/api/v1/redeem/history", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("redeem history fallback must not run when profile total is available")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	multiplier := 2.0
	res, err := New().GetRechargeLedger(context.Background(), &connector.Channel{
		SiteURL:                srv.URL,
		RechargeMultiplier:     &multiplier,
		RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetRechargeLedger: %v", err)
	}
	if res.TotalCompletedAmount != 50 || res.Source != "user_profile_total" || !res.Complete {
		t.Fatalf("profile recharge total = %#v, want normalized total 50", res)
	}
}

func TestGetRechargeLedgerFallsBackToCompletedBalanceOrders(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/redeem/history", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"balance_recharge_multiplier":2}}`))
	})
	mux.HandleFunc("/api/v1/payment/orders/my", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"items":[],"total":4}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"total":4,"items":[{"status":"COMPLETED","order_type":"balance","amount":20,"pay_amount":22},{"status":"CANCELLED","order_type":"balance","amount":99},{"status":"COMPLETED","order_type":"subscription","amount":88},{"status":"COMPLETED","order_type":"balance","pay_amount":10}]}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	res, err := c.GetRechargeLedger(context.Background(), &connector.Channel{
		SiteURL:                srv.URL,
		RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetRechargeLedger: %v", err)
	}
	if res.CompletedOrders != 2 {
		t.Fatalf("completed orders = %d, want 2", res.CompletedOrders)
	}
	if res.TotalCompletedAmount != 15 {
		t.Fatalf("total completed amount = %v, want normalized total 15", res.TotalCompletedAmount)
	}
	if res.Source != "payment_orders" || !res.Complete || res.ObservedItems != 4 {
		t.Fatalf("payment order metadata = %#v", res)
	}
}

func TestCreateRechargePrefersQRCodeOnDesktop(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"pay_url":"https://pay.example.com/redirect","qr_code":"weixin://wxpay/bizpayurl?pr=test","expires_at":"2026-01-02T03:04:05Z"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	launch, err := c.CreateRecharge(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.RechargeRequest{
		Amount:        12.5,
		PaymentMethod: "wxpay",
		IsMobile:      false,
	})
	if err != nil {
		t.Fatalf("CreateRecharge: %v", err)
	}
	if launch.Mode != "qrcode" || launch.QRCode == "" {
		t.Fatalf("launch = %#v", launch)
	}
}

func TestCreateRechargePrefersRedirectOnMobile(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"pay_url":"https://pay.example.com/redirect","qr_code":"weixin://wxpay/bizpayurl?pr=test"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	launch, err := c.CreateRecharge(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.RechargeRequest{
		Amount:        12.5,
		PaymentMethod: "wxpay",
		IsMobile:      true,
	})
	if err != nil {
		t.Fatalf("CreateRecharge: %v", err)
	}
	if launch.Mode != "redirect" || launch.PayURL != "https://pay.example.com/redirect" {
		t.Fatalf("launch = %#v", launch)
	}
}

func TestCreateRechargeUsesPaymentModeRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"payment_mode":"redirect","pay_url":"https://pay.example.com/redirect","qr_code":"weixin://wxpay/bizpayurl?pr=test"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	launch, err := c.CreateRecharge(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.RechargeRequest{
		Amount:        12.5,
		PaymentMethod: "wxpay",
		IsMobile:      false,
	})
	if err != nil {
		t.Fatalf("CreateRecharge: %v", err)
	}
	if launch.Mode != "redirect" || launch.PayURL != "https://pay.example.com/redirect" {
		t.Fatalf("launch = %#v", launch)
	}
}

func TestCreateRechargeUsesPaymentModeQRCode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"payment_mode":"native","pay_url":"https://pay.example.com/redirect","qr_code":"weixin://wxpay/bizpayurl?pr=test"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	launch, err := c.CreateRecharge(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.RechargeRequest{
		Amount:        12.5,
		PaymentMethod: "wxpay",
		IsMobile:      true,
	})
	if err != nil {
		t.Fatalf("CreateRecharge: %v", err)
	}
	if launch.Mode != "qrcode" || launch.QRCode == "" {
		t.Fatalf("launch = %#v", launch)
	}
}

func TestCreateRechargeRejectsComplexFlow(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"result_type":"oauth_required","oauth":{"authorize_url":"/api/v1/auth/oauth/wechat/payment/start"}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	_, err := c.CreateRecharge(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.RechargeRequest{
		Amount:        12.5,
		PaymentMethod: "wxpay",
	})
	if err == nil || !strings.Contains(err.Error(), "暂不支持") {
		t.Fatalf("err = %v, want unsupported error", err)
	}
}

func TestGetSubscriptionInfo(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/checkout-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"methods":{"alipay_direct":{"payment_type":"alipay","currency":"CNY","single_min":5,"single_max":100,"available":true},"wxpay":{"payment_type":"wxpay","currency":"CNY","single_min":8,"single_max":80,"available":true},"stripe":{"payment_type":"stripe","available":true}},"plans":[{"id":7,"group_id":3,"group_name":"pro","name":"Pro","description":"专业版","price":29.9,"daily_limit_usd":10,"weekly_limit_usd":50,"monthly_limit_usd":200,"validity_days":30,"validity_unit":"day","features":["高速","独享"],"for_sale":true}]}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetSubscriptionInfo(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetSubscriptionInfo: %v", err)
	}
	if len(info.Plans) != 1 || info.Plans[0].ID != "7" || info.Plans[0].GroupName != "pro" || len(info.Plans[0].Features) != 2 {
		t.Fatalf("plans = %#v", info.Plans)
	}
	if info.Plans[0].DailyLimitUSD == nil || *info.Plans[0].DailyLimitUSD != 10 || info.Plans[0].WeeklyLimitUSD == nil || *info.Plans[0].WeeklyLimitUSD != 50 || info.Plans[0].MonthlyLimitUSD == nil || *info.Plans[0].MonthlyLimitUSD != 200 {
		t.Fatalf("limits = %#v", info.Plans[0])
	}
	if len(info.Methods) != 2 || info.Methods[0].Type != "alipay" || info.Methods[1].Type != "wxpay" {
		t.Fatalf("methods = %#v", info.Methods)
	}
	if got := strings.Join(info.Plans[0].PaymentMethods, ","); got != "alipay,wxpay" {
		t.Fatalf("payment methods = %q", got)
	}
}

func TestGetSubscriptionUsage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/subscriptions/progress", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"subscription":{"id":9,"group_id":3,"status":"active","starts_at":"2026-01-01T00:00:00Z","expires_at":"2026-02-01T00:00:00Z","group":{"id":3,"name":"pro"}},"progress":{"id":9,"group_name":"pro","expires_at":"2026-02-01T00:00:00Z","expires_in_days":12,"daily":{"limit_usd":10,"used_usd":8,"remaining_usd":2,"percentage":80,"window_start":"2026-01-02T00:00:00Z","resets_at":"2026-01-03T00:00:00Z","resets_in_seconds":3600},"weekly":{"limit_usd":0,"used_usd":0,"remaining_usd":0,"percentage":0},"monthly":{"limit_usd":100,"used_usd":95,"remaining_usd":5,"percentage":95,"window_start":"2026-01-01T00:00:00Z","resets_at":"2026-02-01T00:00:00Z","resets_in_seconds":86400}}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetSubscriptionUsage(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetSubscriptionUsage: %v", err)
	}
	if len(info.Items) != 1 {
		t.Fatalf("items = %#v", info.Items)
	}
	item := info.Items[0]
	if item.ID != 9 || item.GroupID != 3 || item.GroupName != "pro" || item.Status != "active" {
		t.Fatalf("item = %#v", item)
	}
	if item.Daily == nil || item.Daily.UsedPercent != 80 || item.Daily.RemainingPercent != 20 || item.Daily.RemainingUSD != 2 {
		t.Fatalf("daily = %#v", item.Daily)
	}
	if item.Weekly != nil {
		t.Fatalf("weekly should be hidden for unlimited limit: %#v", item.Weekly)
	}
	if item.Monthly == nil || item.Monthly.RemainingPercent != 5 {
		t.Fatalf("monthly = %#v", item.Monthly)
	}
}

func TestGetSubscriptionUsageDirectSubscriptionList(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/subscriptions/progress", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"id":21,"user_id":1,"group_id":14,"starts_at":"2026-06-17T20:08:51.441599+08:00","expires_at":"2026-06-18T20:08:51.441599+08:00","status":"active","daily_window_start":null,"weekly_window_start":null,"monthly_window_start":null,"daily_usage_usd":25,"weekly_usage_usd":0,"monthly_usage_usd":0,"group":{"id":14,"name":"Codex 100刀","daily_limit_usd":100,"weekly_limit_usd":0,"monthly_limit_usd":0}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetSubscriptionUsage(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetSubscriptionUsage: %v", err)
	}
	if len(info.Items) != 1 {
		t.Fatalf("items = %#v", info.Items)
	}
	item := info.Items[0]
	if item.ID != 21 || item.GroupID != 14 || item.GroupName != "Codex 100刀" || item.Status != "active" {
		t.Fatalf("item = %#v", item)
	}
	if item.Daily == nil || item.Daily.LimitUSD != 100 || item.Daily.UsedUSD != 25 || item.Daily.RemainingUSD != 75 || item.Daily.RemainingPercent != 75 {
		t.Fatalf("daily = %#v", item.Daily)
	}
	if item.Weekly != nil || item.Monthly != nil {
		t.Fatalf("unlimited windows should be hidden: weekly=%#v monthly=%#v", item.Weekly, item.Monthly)
	}
}

func TestGetSubscriptionUsageSubscriptionFallbackLimits(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/subscriptions/progress", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"subscription":{"id":21,"group_id":14,"status":"active","starts_at":"2026-06-17T20:08:51.441599+08:00","expires_at":"2026-06-18T20:08:51.441599+08:00","daily_usage_usd":0,"weekly_usage_usd":0,"monthly_usage_usd":0,"group":{"id":14,"name":"Codex 100刀","daily_limit_usd":100,"weekly_limit_usd":0,"monthly_limit_usd":0}},"progress":{"id":21,"group_name":"Codex 100刀","expires_at":"2026-06-18T20:08:51.441599+08:00","expires_in_days":1}}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetSubscriptionUsage(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetSubscriptionUsage: %v", err)
	}
	if len(info.Items) != 1 {
		t.Fatalf("items = %#v", info.Items)
	}
	item := info.Items[0]
	if item.Daily == nil || item.Daily.LimitUSD != 100 || item.Daily.UsedUSD != 0 || item.Daily.RemainingUSD != 100 || item.Daily.RemainingPercent != 100 {
		t.Fatalf("daily = %#v", item.Daily)
	}
	if item.Weekly != nil || item.Monthly != nil {
		t.Fatalf("unlimited windows should be hidden: weekly=%#v monthly=%#v", item.Weekly, item.Monthly)
	}
}

func TestCreateSubscriptionQRCode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["order_type"] != "subscription" || body["plan_id"] != float64(7) || body["payment_type"] != "wxpay" {
			t.Fatalf("body = %#v", body)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"payment_mode":"native","pay_url":"https://pay.example.com/redirect","qr_code":"weixin://wxpay/bizpayurl?pr=test","expires_at":"2026-01-02T03:04:05Z"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	launch, err := c.CreateSubscription(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.SubscriptionRequest{
		PlanID:        "7",
		PaymentMethod: "wxpay",
		IsMobile:      true,
	})
	if err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}
	if launch.Mode != "qrcode" || launch.QRCode == "" {
		t.Fatalf("launch = %#v", launch)
	}
}

func TestCreateSubscriptionRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"payment_mode":"redirect","pay_url":"https://pay.example.com/redirect","qr_code":"weixin://wxpay/bizpayurl?pr=test"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	launch, err := c.CreateSubscription(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.SubscriptionRequest{
		PlanID:        "7",
		PaymentMethod: "alipay",
	})
	if err != nil {
		t.Fatalf("CreateSubscription: %v", err)
	}
	if launch.Mode != "redirect" || launch.PayURL != "https://pay.example.com/redirect" {
		t.Fatalf("launch = %#v", launch)
	}
}

func TestCreateSubscriptionRejectsComplexFlow(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/payment/orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"client_secret":"secret"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	_, err := c.CreateSubscription(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{AccessToken: "token"}, connector.SubscriptionRequest{
		PlanID:        "7",
		PaymentMethod: "wxpay",
	})
	if err == nil || !strings.Contains(err.Error(), "暂不支持") {
		t.Fatalf("err = %v, want unsupported error", err)
	}
}

func TestGroupingRateEvidenceAndPeakBudget(t *testing.T) {
	for _, tc := range []struct {
		name, rates string
		status      int
		verified    bool
		live, max   float64
	}{
		{"override and peak", `{"code":0,"data":{"3":0.04}}`, 200, true, .04, .08},
		{"higher override", `{"code":0,"data":{"3":0.1}}`, 200, true, .1, .1},
		{"rates unavailable", `{"error":"offline"}`, 503, false, .05, .08},
		{"malformed rates", `{"code":0,"data":[]}`, 200, false, .05, .08},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/api/v1/groups/available", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"code":0,"data":[{"id":3,"name":"Pro","rate_multiplier":0.05,"peak_rate_enabled":true,"peak_rate_multiplier":0.08}]}`))
			})
			mux.HandleFunc("/api/v1/groups/rates", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.rates))
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			groups, err := New().ListAPIKeyGroups(context.Background(), &connector.Channel{SiteURL: server.URL}, &connector.AuthSession{AccessToken: "fixture"})
			if err != nil || len(groups) != 1 {
				t.Fatalf("groups=%v error=%v", groups, err)
			}
			g := groups[0]
			if g.RateVerified != tc.verified || g.Ratio != tc.live || g.MaxRatio != tc.max {
				t.Fatalf("incorrect price evidence: %+v", g)
			}
		})
	}
}

func TestListAPIKeys(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/groups/available", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"id":3,"name":"pro","description":"专业组","rate_multiplier":1.2}]}`))
	})
	mux.HandleFunc("/api/v1/groups/rates", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"3":1.5}}`))
	})
	mux.HandleFunc("/api/v1/keys", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("page"); got != "2" {
			t.Fatalf("page = %q, want 2", got)
		}
		if got := r.URL.Query().Get("page_size"); got != "10" {
			t.Fatalf("page_size = %q, want 10", got)
		}
		if got := r.URL.Query().Get("search"); got != "main" {
			t.Fatalf("search = %q, want main", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"items":[{"id":8,"key":"sk-full","key_masked":"sk-fu****ll","key_prefix":"sk-fu","name":"main","group_id":3,"status":"active","ip_whitelist":["1.1.1.1"],"ip_blacklist":[],"quota":10,"quota_used":2,"rate_limit_5h":1,"usage_5h":0.5}],"total":1,"page":2,"page_size":10,"pages":1}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	page, err := c.ListAPIKeys(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "token"}, connector.APIKeyQuery{
		Page:     2,
		PageSize: 10,
		Search:   "main",
	})
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Key != "sk-full" || page.Items[0].KeyMasked != "sk-fu****ll" || page.Items[0].KeyPrefix != "sk-fu" || page.Items[0].GroupID == nil || *page.Items[0].GroupID != 3 || page.Items[0].GroupName != "pro" || page.Items[0].GroupRatio != 1.5 {
		t.Fatalf("page = %#v", page)
	}
}

func TestListAPIKeyGroups(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/groups/available", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"id":3,"name":"pro","description":"专业组","rate_multiplier":1.2}]}`))
	})
	mux.HandleFunc("/api/v1/groups/rates", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"3":1.5}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	groups, err := c.ListAPIKeyGroups(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("ListAPIKeyGroups: %v", err)
	}
	if len(groups) != 1 || groups[0].ID == nil || *groups[0].ID != 3 || groups[0].Name != "pro" || groups[0].Ratio != 1.5 {
		t.Fatalf("groups = %#v", groups)
	}
}

func TestGetAnnouncements(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/announcements", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer token" {
			t.Fatalf("authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"id":9,"title":"维护公告","content":"今晚维护","notify_mode":"popup","created_at":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T04:04:05Z"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	items, err := c.GetAnnouncements(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetAnnouncements: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items len = %d, want 1", len(items))
	}
	if items[0].SourceKey != "9" || items[0].Title != "维护公告" || items[0].Type != "popup" {
		t.Fatalf("item = %#v", items[0])
	}
	if items[0].PublishedAt == nil || items[0].PublishedAt.Format("2006-01-02T15:04:05Z") != "2026-01-02T03:04:05Z" {
		t.Fatalf("published at = %#v", items[0].PublishedAt)
	}
	if items[0].SourceUpdatedAt == nil || items[0].SourceUpdatedAt.Format("2006-01-02T15:04:05Z") != "2026-01-02T04:04:05Z" {
		t.Fatalf("updated at = %#v", items[0].SourceUpdatedAt)
	}
}

func TestCreateUpdateDeleteRevealAPIKey(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/keys", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode create: %v", err)
		}
		if body["name"] != "main" || body["custom_key"] != "sk-custom" {
			t.Fatalf("create body = %#v", body)
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"id":8,"key":"sk-custom","name":"main","status":"active"}}`))
	})
	mux.HandleFunc("/api/v1/keys/8", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode update: %v", err)
			}
			if body["status"] != "inactive" {
				t.Fatalf("update body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"id":8,"key":"sk-custom","name":"main","status":"disabled"}}`))
		case http.MethodDelete:
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"message":"ok"}}`))
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"id":8,"key":"sk-custom","name":"main","status":"active"}}`))
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	session := &connector.AuthSession{AccessToken: "token"}
	created, err := c.CreateAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, connector.APIKeyCreateRequest{
		Name:      "main",
		CustomKey: "sk-custom",
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	if created.Key != "sk-custom" {
		t.Fatalf("created = %#v", created)
	}
	updated, err := c.UpdateAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 8, connector.APIKeyUpdateRequest{
		Status: strPtr("disabled"),
	})
	if err != nil {
		t.Fatalf("UpdateAPIKey: %v", err)
	}
	if updated.Status != "disabled" {
		t.Fatalf("updated status = %q", updated.Status)
	}
	if err := c.DeleteAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 8); err != nil {
		t.Fatalf("DeleteAPIKey: %v", err)
	}
	key, err := c.RevealAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 8)
	if err != nil {
		t.Fatalf("RevealAPIKey: %v", err)
	}
	if key != "sk-custom" {
		t.Fatalf("key = %q", key)
	}
}

func TestSub2APIDeleteOrphanKeyUnbindsRemovedGroupThenRetries(t *testing.T) {
	deleteCalls, unbindCalls := 0, 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/keys/42", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Fatalf("unexpected method %s", r.Method)
		}
		deleteCalls++
		if deleteCalls == 1 {
			http.Error(w, `{"code":404,"message":"group not found"}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"message":"ok"}}`))
	})
	mux.HandleFunc("/api/v1/admin/api-keys/42", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Fatalf("unexpected method %s", r.Method)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode unbind: %v", err)
		}
		if body["group_id"] != float64(0) {
			t.Fatalf("group_id = %#v, want 0", body["group_id"])
		}
		unbindCalls++
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"api_key":{"id":42,"group_id":null}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	session := &connector.AuthSession{AccessToken: "token"}
	if err := c.DeleteAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 42); err != nil {
		t.Fatalf("DeleteAPIKey: %v", err)
	}
	if deleteCalls != 2 || unbindCalls != 1 {
		t.Fatalf("deleteCalls=%d unbindCalls=%d, want 2/1", deleteCalls, unbindCalls)
	}
}

func TestSub2APIDeleteOrphanKeyDoesNotSwallowFailedUnbind(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/keys/42", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"code":404,"message":"group not found"}`, http.StatusNotFound)
	})
	mux.HandleFunc("/api/v1/admin/api-keys/42", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"code":403,"message":"forbidden"}`, http.StatusForbidden)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	session := &connector.AuthSession{AccessToken: "token"}
	err := c.DeleteAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 42)
	if err == nil {
		t.Fatal("DeleteAPIKey succeeded while upstream key still exists")
	}
}

func strPtr(v string) *string {
	return &v
}

func TestSub2APIKeyModeBalanceCostsRates(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/usage", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk-sub2-test" {
			t.Fatalf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"mode":"unrestricted","isValid":true,"balance":88.5,"remaining":88.5,"usage":{"today":{"actual_cost":4.2},"total":{"actual_cost":36.8}}}`))
	})
	mux.HandleFunc("/v1/sub2api/billing", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk-sub2-test" {
			t.Fatalf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"object":"sub2api.key_billing","group_id":3,"group_name":"codex-pro","group_description":"Pro 通道","group_rate_multiplier":0.8,"resolved_rate_multiplier":0.8,"effective_rate_multiplier":0.8}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	ch := &connector.Channel{SiteURL: srv.URL}
	sess := &connector.AuthSession{APIKey: "sk-sub2-test"}
	if err := c.CheckAuth(context.Background(), ch, sess); err != nil {
		t.Fatalf("CheckAuth: %v", err)
	}
	bal, err := c.GetBalance(context.Background(), ch, sess)
	if err != nil || bal.Balance != 88.5 {
		t.Fatalf("GetBalance = %#v, err=%v", bal, err)
	}
	costs, err := c.GetCosts(context.Background(), ch, sess)
	if err != nil || costs.TodayCost != 4.2 || costs.TotalCost != 36.8 {
		t.Fatalf("GetCosts = %#v, err=%v", costs, err)
	}
	rates, err := c.GetRates(context.Background(), ch, sess)
	if err != nil || rates.Complete || len(rates.Items) != 1 || rates.Items[0].GroupID != 3 || rates.Items[0].ModelName != "codex-pro" || rates.Items[0].Ratio != 0.8 {
		t.Fatalf("GetRates = %#v, err=%v", rates, err)
	}
	if anns, err := c.GetAnnouncements(context.Background(), ch, sess); err != nil || len(anns) != 0 {
		t.Fatalf("GetAnnouncements = %#v, err=%v", anns, err)
	}
}

func TestGetRatesAdminReturnsStableGroupIDs(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/groups/available", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"id":42,"name":"codex-renamed","description":"Pro 通道","rate_multiplier":0.8}]}`))
	})
	mux.HandleFunc("/api/v1/groups/rates", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	rates, err := New().GetRates(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "token"})
	if err != nil {
		t.Fatalf("GetRates: %v", err)
	}
	if !rates.Complete || len(rates.Items) != 1 || rates.Items[0].GroupID != 42 || rates.Items[0].ModelName != "codex-renamed" {
		t.Fatalf("rates = %#v", rates)
	}
}

func TestSampleRecentKeyUsageFiltersSinceAndSortsDesc(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/payment/checkout-info":
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		case "/api/v1/usage":
			if r.URL.Query().Get("api_key_id") != "77" || r.URL.Query().Get("page_size") != "50" || r.URL.Query().Get("sort_order") != "desc" {
				t.Fatalf("unexpected query params: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"items": []map[string]any{
						{"id": 1, "api_key_id": 77, "actual_cost": 0.12, "created_at": now.Add(-2 * time.Minute).Format(time.RFC3339)},
						{"id": 2, "api_key_id": 77, "actual_cost": 0.25, "created_at": now.Add(-1 * time.Minute).Format(time.RFC3339)},
						{"id": 3, "api_key_id": 77, "actual_cost": 0.99, "created_at": now.Add(-10 * time.Minute).Format(time.RFC3339)},
					},
					"total": 3,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	recs, err := New().SampleRecentKeyUsage(
		context.Background(),
		&connector.Channel{SiteURL: srv.URL},
		&connector.AuthSession{AccessToken: "tok"},
		77,
		"key-77",
		now.Add(-5*time.Minute),
		50,
	)
	if err != nil {
		t.Fatalf("SampleRecentKeyUsage: %v", err)
	}
	if len(recs) != 2 || recs[0].UpstreamID != 2 || recs[1].UpstreamID != 1 {
		t.Fatalf("unexpected sampled records: %+v", recs)
	}
}

func TestGetRechargeLedgerMarksIncompleteWhenTruncatedAtMaxPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/redeem/history":
			_, _ = w.Write([]byte(`{"code":0,"data":[]}`))
		case "/api/v1/payment/orders/my":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"items": []map[string]any{
						{"id": 1, "order_type": "balance", "status": "COMPLETED", "amount": 10.0, "created_at": time.Now().UTC().Format(time.RFC3339)},
					},
					"total": 25000,
				},
			})
		case "/api/v1/payment/checkout-info":
			_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	res, err := New().GetRechargeLedger(
		context.Background(),
		&connector.Channel{SiteURL: srv.URL},
		&connector.AuthSession{AccessToken: "tok"},
	)
	if err != nil {
		t.Fatalf("GetRechargeLedger: %v", err)
	}
	if res.Complete {
		t.Fatal("expected Complete=false when payment orders exceed 200-page cap")
	}
	if res.CompletedOrders != 200 {
		t.Fatalf("CompletedOrders = %d, want 200", res.CompletedOrders)
	}
}

func TestRedeemCodePersonalAPIKeyWriteDeniedGuidance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/redeem" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-User-UI-Request") != "1" {
			t.Errorf("expected X-User-UI-Request header to be set")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":403,"message":"Personal API key does not permit write operations on this endpoint"}`))
	}))
	defer srv.Close()

	_, err := New().RedeemCode(
		context.Background(),
		&connector.Channel{SiteURL: srv.URL},
		&connector.AuthSession{AccessToken: "pak_readonly_token"},
		"TEST-CODE-123",
	)
	if err == nil {
		t.Fatal("expected error for personal API key write denial")
	}
	if !strings.Contains(err.Error(), "Personal API Key") || !strings.Contains(err.Error(), "账密登录") {
		t.Fatalf("unexpected error guidance: %v", err)
	}
	var statusErr *connector.HTTPStatusErr
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusForbidden {
		t.Fatalf("expected wrapped HTTPStatusErr(403), got %v", err)
	}
}

func TestRedeemCodeAPIKeyOnlyRejected(t *testing.T) {
	_, err := New().RedeemCode(
		context.Background(),
		&connector.Channel{SiteURL: "https://example.invalid"},
		&connector.AuthSession{APIKey: "sk-test-only"},
		"TEST-CODE",
	)
	if err == nil || !strings.Contains(err.Error(), "仅填写普通 API Key") {
		t.Fatalf("expected api-key-only guidance error, got %v", err)
	}
}

func TestRedeemCodeSupportsBonusBalanceType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/redeem":
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"type":"subsite_bonus","value":50,"new_subsite_bonus_balance":120}}`))
		case "/api/v1/payment/checkout-info":
			_, _ = w.Write([]byte(`{"code":0,"data":{"balance_recharge_multiplier":2}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	res, err := New().RedeemCode(
		context.Background(),
		&connector.Channel{
			SiteURL:                srv.URL,
			RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
		},
		&connector.AuthSession{AccessToken: "jwt-token"},
		"BONUS-CODE",
	)
	if err != nil {
		t.Fatalf("RedeemCode bonus: %v", err)
	}
	if res.Type != "subsite_bonus" || res.Value != 25 || res.Message != "赠金兑换成功" {
		t.Fatalf("bonus redeem result = %#v", res)
	}
}

func TestRedeemCodeRejectsUnconfirmedReceipts(t *testing.T) {
	for _, body := range []string{
		`null`, `{}`, `{"error":"upstream unavailable"}`,
		`{"code":0,"data":null}`, `{"code":0,"data":{}}`,
		`{"code":0,"data":{"message":"success"}}`,
	} {
		t.Run(body, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			result, err := New().RedeemCode(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "test-session"}, "TEST-CODE")
			if result != nil || err == nil || !strings.Contains(err.Error(), "结果未确认") {
				t.Fatalf("unconfirmed receipt reported as success: result=%+v err=%v", result, err)
			}
			if calls != 1 {
				t.Fatalf("unconfirmed redemption was retried: calls=%d", calls)
			}
		})
	}
}

func TestCollectUsageRecordsForRangeResumesFromOffsetRetries429AndAllowsZeroAPIKey(t *testing.T) {
	origBackoffs := sub2RateLimitBackoffs
	sub2RateLimitBackoffs = []time.Duration{5 * time.Millisecond, 10 * time.Millisecond}
	defer func() { sub2RateLimitBackoffs = origBackoffs }()

	var requestedPages []string
	var hit429Once bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/usage" {
			http.NotFound(w, r)
			return
		}
		page := r.URL.Query().Get("page")
		requestedPages = append(requestedPages, page)
		if page == "4" && !hit429Once {
			hit429Once = true
			w.Header().Set("Retry-After", "")
			http.Error(w, "Too many requests", http.StatusTooManyRequests)
			return
		}
		switch page {
		case "1":
			// Real sub2api prepends synthetic negative-ID inflight rows (actual_cost=0) on page 1.
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"id":-8739975591521664285,"inflight":true,"api_key_id":17975,"actual_cost":0,"created_at":"2026-12-16T19:33:22+08:00"},{"id":1,"api_key_id":10,"actual_cost":0.1,"created_at":"2026-12-16T01:00:00+08:00"},{"id":2,"api_key_id":10,"actual_cost":0.2,"created_at":"2026-12-16T01:01:00+08:00"}],"total":8,"page":1,"page_size":2,"pages":4}}`))
		case "3":
			// api_key_id == 0 is valid when key was deleted or unkeyed
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"id":5,"api_key_id":0,"actual_cost":0.5,"created_at":"2026-12-16T03:00:00+08:00"},{"id":6,"api_key_id":10,"actual_cost":0.6,"created_at":"2026-12-16T03:01:00+08:00"}],"total":8,"page":3,"page_size":2,"pages":4}}`))
		case "4":
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"id":7,"api_key_id":10,"actual_cost":0.7,"created_at":"2026-12-16T04:00:00+08:00"},{"id":8,"api_key_id":10,"actual_cost":0.8,"created_at":"2026-12-16T04:01:00+08:00"}],"total":8,"page":4,"page_size":2,"pages":4}}`))
		default:
			t.Fatalf("unexpected page %s (should have jumped over page 2)", page)
		}
	}))
	defer srv.Close()

	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	start := time.Date(2026, 12, 16, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	ctx := connector.WithUsageRecordResumeOffset(context.Background(), 6) // 6 records / page_size 2 -> jump to page 3
	var collected []connector.UsageRecord
	err := New().CollectUsageRecordsForRange(ctx, &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{AccessToken: "tok"}, start, end, func(batch []connector.UsageRecord) error {
		collected = append(collected, batch...)
		return nil
	})
	if err != nil {
		t.Fatalf("CollectUsageRecordsForRange: %v", err)
	}
	if !hit429Once {
		t.Fatal("expected 429 retry to trigger")
	}
	if got := strings.Join(requestedPages, ","); got != "1,3,4,4" {
		t.Fatalf("requestedPages = %q, want 1,3,4,4", got)
	}
	if len(collected) != 6 {
		t.Fatalf("collected len = %d, want 6", len(collected))
	}
}
