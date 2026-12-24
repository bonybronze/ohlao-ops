package newapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestSubscriptionValidation(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{" \n<!DOCTYPE html><html>private</html>", "网页"},
		{`{}`, "额度"},
		{`{"hard_limit_usd":null}`, "额度"},
		{`{"error":{"message":"private"}}`, "额度"},
		{`{"hard_limit_usd":0}`, ""},
		{`{"system_hard_limit_usd":10}`, ""},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
			_, _ = writer.Write([]byte(tc.body))
		}))
		client := New()
		channel := &connector.Channel{SiteURL: server.URL}
		key := &connector.AuthSession{APIKey: "sk-test"}
		err := client.CheckAuth(context.Background(), channel, key)
		if tc.want == "" {
			if err != nil {
				t.Errorf("valid subscription: %v", err)
			}
		} else {
			_, balanceErr := client.GetBalance(context.Background(), channel, key)
			failures := []error{err, balanceErr}
			if tc.want == "网页" {
				_, pricingErr := client.getJSON(context.Background(), server.URL+"/api/pricing", nil)
				failures = append(failures, pricingErr, client.CheckAuth(context.Background(), channel, &connector.AuthSession{AccessToken: "test"}))
			}
			for _, failure := range failures {
				if failure == nil || !strings.Contains(failure.Error(), tc.want) || strings.Contains(failure.Error(), "private") {
					t.Errorf("expected %s without response content, got %v", tc.want, failure)
				}
			}
		}
		server.Close()
	}
}

func TestSetHTTPConfigAppliesUserAgentAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "custom-agent" {
			t.Fatalf("user agent = %q", got)
		}
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{}}`))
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
	mux.HandleFunc("/api/user/login", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["username"] != "u" || body["password"] != "p" || body["device_id"] != "d1" {
			t.Fatalf("body = %#v", body)
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc"})
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"id":7}}`))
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
	if session.UserID != "7" || session.Cookie == "" {
		t.Fatalf("session = %#v", session)
	}
}

func TestGetCosts(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000}}`))
	})
	mux.HandleFunc("/api/log/self/stat", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("type"); got != "0" {
			t.Fatalf("type = %q, want 0", got)
		}
		if r.URL.Query().Get("start_timestamp") == "" || r.URL.Query().Get("end_timestamp") == "" {
			t.Fatalf("expected start/end timestamp")
		}
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1000000,"rpm":0,"tpm":0}}`))
	})
	mux.HandleFunc("/api/user/self", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":3416846,"used_quota":39091119}}`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	res, err := c.GetCosts(context.Background(), &connector.Channel{
		SiteURL: srv.URL,
	}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	})
	if err != nil {
		t.Fatalf("GetCosts: %v", err)
	}
	if res.TodayCost != 2 {
		t.Fatalf("today cost = %v, want 2", res.TodayCost)
	}
	if res.TotalCost != 78.1822 {
		t.Fatalf("total cost = %v, want 78.1822", res.TotalCost)
	}
}

func TestGetCostForRangeUsesConfiguredUsageStatsPath(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000}}`))
	})
	mux.HandleFunc("/custom/usage/stat", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("type"); got != "0" {
			t.Fatalf("type = %q, want 0", got)
		}
		if r.URL.Query().Get("start_timestamp") == "" || r.URL.Query().Get("end_timestamp") == "" {
			t.Fatalf("expected start/end timestamp")
		}
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1000000}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	start := time.Date(2026, time.August, 3, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	res, err := New().GetCostForRange(context.Background(), &connector.Channel{
		SiteURL:        srv.URL,
		UsageStatsPath: "/custom/usage/stat",
	}, &connector.AuthSession{Cookie: "session=1", UserID: "7"}, start, start.AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("GetCostForRange: %v", err)
	}
	if res.Cost != 2 {
		t.Fatalf("cost = %v, want 2", res.Cost)
	}
}

func TestGetCostsAppliesManualRechargeMultiplier(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000}}`))
	})
	mux.HandleFunc("/api/log/self/stat", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1000000}}`))
	})
	mux.HandleFunc("/api/user/self", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"used_quota":5000000}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	multiplier := 2.0
	res, err := c.GetCosts(context.Background(), &connector.Channel{
		SiteURL:                srv.URL,
		RechargeMultiplier:     &multiplier,
		RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
	}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	})
	if err != nil {
		t.Fatalf("GetCosts: %v", err)
	}
	if res.TodayCost != 1 {
		t.Fatalf("today cost = %v, want 1", res.TodayCost)
	}
	if res.TotalCost != 5 {
		t.Fatalf("total cost = %v, want 5", res.TotalCost)
	}
}

func TestGetCostsAppliesUpstreamRechargeMultiplier(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000,"price":7.2}}`))
	})
	mux.HandleFunc("/api/log/self/stat", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1000000}}`))
	})
	mux.HandleFunc("/api/user/self", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"used_quota":5000000}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	res, err := c.GetCosts(context.Background(), &connector.Channel{
		SiteURL:                srv.URL,
		RechargeMultiplierMode: connector.RechargeMultiplierModeDivide,
	}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	})
	if err != nil {
		t.Fatalf("GetCosts: %v", err)
	}
	if res.TodayCost != 14.4 {
		t.Fatalf("today cost = %v, want 14.4", res.TodayCost)
	}
	if res.TotalCost != 72 {
		t.Fatalf("total cost = %v, want 72", res.TotalCost)
	}
}

func TestGetRechargeInfo(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/topup/info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"pay_methods":"[{\"name\":\"支付宝\",\"type\":\"alipay\",\"min_topup\":\"10\"},{\"name\":\"微信\",\"type\":\"wxpay\",\"min_topup\":\"12\"},{\"name\":\"Stripe\",\"type\":\"stripe\",\"min_topup\":\"30\"}]","min_topup":8,"amount_options":"[10,20,50]"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	info, err := c.GetRechargeInfo(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	})
	if err != nil {
		t.Fatalf("GetRechargeInfo: %v", err)
	}
	if len(info.Methods) != 2 {
		t.Fatalf("methods len = %d, want 2", len(info.Methods))
	}
	if info.Methods[0].Type != "alipay" || info.Methods[0].MinAmount != 10 {
		t.Fatalf("alipay method = %#v", info.Methods[0])
	}
	if info.AmountStep != 1 {
		t.Fatalf("amount step = %v, want 1", info.AmountStep)
	}
	if len(info.PresetAmounts) != 3 || info.PresetAmounts[2] != 50 {
		t.Fatalf("preset amounts = %#v", info.PresetAmounts)
	}
}

func TestCreateRecharge(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/pay", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Cookie"); got != "session=1" {
			t.Fatalf("cookie = %q", got)
		}
		if got := r.Header.Get("New-Api-User"); got != "7" {
			t.Fatalf("user header = %q", got)
		}
		_, _ = w.Write([]byte(`{"message":"success","data":{"pid":"123","type":"alipay"},"url":"https://pay.example.com/submit"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	launch, err := c.CreateRecharge(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	}, connector.RechargeRequest{
		Amount:        20,
		PaymentMethod: "alipay",
	})
	if err != nil {
		t.Fatalf("CreateRecharge: %v", err)
	}
	if launch.Mode != "form" {
		t.Fatalf("mode = %q, want form", launch.Mode)
	}
	if launch.FormAction != "https://pay.example.com/submit" {
		t.Fatalf("action = %q", launch.FormAction)
	}
	if launch.FormFields["pid"] != "123" {
		t.Fatalf("pid = %q", launch.FormFields["pid"])
	}
}

func TestCreateRechargeReturnsDataError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/pay", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"message":"error","data":"支付方式不存在"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	_, err := c.CreateRecharge(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	}, connector.RechargeRequest{
		Amount:        20,
		PaymentMethod: "alipay",
	})
	if err == nil || !strings.Contains(err.Error(), "支付方式不存在") {
		t.Fatalf("err = %v, want data error", err)
	}
}

func TestCreateRechargeRejectsFloatAmount(t *testing.T) {
	c := New()
	_, err := c.CreateRecharge(context.Background(), &connector.Channel{}, &connector.AuthSession{}, connector.RechargeRequest{
		Amount:        1.5,
		PaymentMethod: "alipay",
	})
	if err == nil || !strings.Contains(err.Error(), "正整数") {
		t.Fatalf("err = %v, want integer error", err)
	}
}

func TestSubscriptionUnsupported(t *testing.T) {
	c := New()
	_, err := c.GetSubscriptionInfo(context.Background(), &connector.Channel{}, &connector.AuthSession{})
	if err == nil || !strings.Contains(err.Error(), "不支持订阅") {
		t.Fatalf("GetSubscriptionInfo err = %v, want unsupported error", err)
	}
	_, err = c.CreateSubscription(context.Background(), &connector.Channel{}, &connector.AuthSession{}, connector.SubscriptionRequest{})
	if err == nil || !strings.Contains(err.Error(), "不支持订阅") {
		t.Fatalf("CreateSubscription err = %v, want unsupported error", err)
	}
	_, err = c.GetSubscriptionUsage(context.Background(), &connector.Channel{}, &connector.AuthSession{})
	if err == nil || !strings.Contains(err.Error(), "不支持订阅") {
		t.Fatalf("GetSubscriptionUsage err = %v, want unsupported error", err)
	}
}

func TestListAPIKeys(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/self/groups", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"default":{"ratio":1.25,"desc":"默认分组"}}}`))
	})
	mux.HandleFunc("/api/token/", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("p"); got != "2" {
			t.Fatalf("p = %q, want 2", got)
		}
		if got := r.URL.Query().Get("page_size"); got != "10" {
			t.Fatalf("page_size = %q, want 10", got)
		}
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"items":[{"id":9,"key":"sk**********abcd","status":1,"name":"main","created_time":1700000000,"accessed_time":1700000100,"expired_time":-1,"remain_quota":100,"used_quota":5,"unlimited_quota":false,"model_limits_enabled":true,"model_limits":"gpt-4","allow_ips":"1.1.1.1","group":"default","cross_group_retry":true}],"total":1,"page":2,"page_size":10,"pages":1}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	page, err := c.ListAPIKeys(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	}, connector.APIKeyQuery{Page: 2, PageSize: 10})
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Status != "active" || page.Items[0].AllowIPs != "1.1.1.1" || page.Items[0].GroupName != "default" || page.Items[0].GroupRatio != 1.25 {
		t.Fatalf("page = %#v", page)
	}
}

func TestListAPIKeyGroups(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/self/groups", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"default":{"ratio":1.25,"desc":"默认分组"},"auto":{"ratio":"自动","desc":"跳过"}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	groups, err := c.ListAPIKeyGroups(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{
		Cookie: "session=1",
		UserID: "7",
	})
	if err != nil {
		t.Fatalf("ListAPIKeyGroups: %v", err)
	}
	if len(groups) != 1 || groups[0].Name != "default" || groups[0].Description != "默认分组" || groups[0].Ratio != 1.25 {
		t.Fatalf("groups = %#v", groups)
	}
}

func TestGetRatesMarksFilteredGroupListIncomplete(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/self/groups", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"default":{"ratio":1.25,"desc":"默认分组"},"auto":{"ratio":"自动","desc":"动态分组"}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	rates, err := New().GetRates(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{Cookie: "session=1", UserID: "7"})
	if err != nil {
		t.Fatalf("GetRates: %v", err)
	}
	if rates.Complete || len(rates.Items) != 1 || rates.Items[0].ModelName != "default" {
		t.Fatalf("filtered rate list should be marked incomplete: %#v", rates)
	}
}

func TestGetAnnouncements(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"announcements":[{"id":12,"title":"平台公告","content":"维护通知","type":"warning","publishDate":"2026-01-02T03:04:05Z","updated_at":"2026-01-02T04:04:05Z"}]}}`))
	})
	mux.HandleFunc("/api/notice", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":"站点公告"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	items, err := c.GetAnnouncements(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{})
	if err != nil {
		t.Fatalf("GetAnnouncements: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items len = %d, want 2", len(items))
	}
	if items[0].SourceKey != "id:12" || items[0].Title != "平台公告" || items[0].Type != "warning" {
		t.Fatalf("first item = %#v", items[0])
	}
	if !strings.HasPrefix(items[1].SourceKey, "hash:") || items[1].Content != "站点公告" {
		t.Fatalf("second item = %#v", items[1])
	}
}

func TestGetAnnouncementsFromNoticeOnly(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"announcements":[]}}`))
	})
	mux.HandleFunc("/api/notice", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":"文本公告"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	items, err := c.GetAnnouncements(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{})
	if err != nil {
		t.Fatalf("GetAnnouncements: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items len = %d, want 1", len(items))
	}
	if !strings.HasPrefix(items[0].SourceKey, "hash:") || items[0].Content != "文本公告" {
		t.Fatalf("item = %#v", items[0])
	}
}

func TestGetAnnouncementsEmpty(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"announcements":[]}}`))
	})
	mux.HandleFunc("/api/notice", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":""}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	items, err := c.GetAnnouncements(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{})
	if err != nil {
		t.Fatalf("GetAnnouncements: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("items len = %d, want 0", len(items))
	}
}

func TestSearchAPIKeys(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token/search", func(w http.ResponseWriter, r *http.Request) {
		kw := r.URL.Query().Get("keyword")
		tok := r.URL.Query().Get("token")
		if kw == "main" && tok != "" {
			t.Fatalf("name search must not pass token filter, got keyword=%q token=%q", kw, tok)
		}
		if tok == "abc123" && kw != "" {
			t.Fatalf("key search must not pass keyword filter, got keyword=%q token=%q", kw, tok)
		}
		if kw != "main" && tok != "abc123" {
			t.Fatalf("unexpected search query keyword=%q token=%q", kw, tok)
		}
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"items":[],"total":0,"page":1,"page_size":20,"pages":1}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	sess := &connector.AuthSession{Cookie: "session=1", UserID: "7"}
	if _, err := c.ListAPIKeys(context.Background(), &connector.Channel{SiteURL: srv.URL}, sess, connector.APIKeyQuery{Search: "main"}); err != nil {
		t.Fatalf("ListAPIKeys name search: %v", err)
	}
	if _, err := c.ListAPIKeys(context.Background(), &connector.Channel{SiteURL: srv.URL}, sess, connector.APIKeyQuery{Search: "sk-abc123"}); err != nil {
		t.Fatalf("ListAPIKeys key search: %v", err)
	}
}

func TestCreateUpdateDeleteRevealAPIKey(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/token/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode create: %v", err)
			}
			if body["name"] != "main" || body["custom_key"] != "sk-custom" {
				t.Fatalf("create body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"message":""}`))
		case http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode update: %v", err)
			}
			if body["id"] != float64(9) || body["status"] != float64(2) {
				t.Fatalf("update body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"id":9,"status":2,"name":"main disabled"}}`))
		default:
			t.Fatalf("unexpected method %s", r.Method)
		}
	})
	mux.HandleFunc("/api/token/9", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Fatalf("method = %s, want DELETE", r.Method)
		}
		_, _ = w.Write([]byte(`{"success":true,"message":""}`))
	})
	mux.HandleFunc("/api/token/9/key", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"key":"sk-full"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	session := &connector.AuthSession{Cookie: "session=1", UserID: "7"}
	_, err := c.CreateAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, connector.APIKeyCreateRequest{
		Name:      "main",
		CustomKey: "sk-custom",
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	updated, err := c.UpdateAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 9, connector.APIKeyUpdateRequest{
		Status: strPtr("disabled"),
	})
	if err != nil {
		t.Fatalf("UpdateAPIKey: %v", err)
	}
	if updated.Status != "disabled" {
		t.Fatalf("updated status = %q", updated.Status)
	}
	if err := c.DeleteAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 9); err != nil {
		t.Fatalf("DeleteAPIKey: %v", err)
	}
	key, err := c.RevealAPIKey(context.Background(), &connector.Channel{SiteURL: srv.URL}, session, 9)
	if err != nil {
		t.Fatalf("RevealAPIKey: %v", err)
	}
	if key != "sk-full" {
		t.Fatalf("key = %q", key)
	}
}

func strPtr(v string) *string {
	return &v
}

func TestNewAPIKeyModeBalanceCostsRates(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/dashboard/billing/subscription", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk-newapi-test" {
			t.Fatalf("Authorization = %q", got)
		}
		_, _ = w.Write([]byte(`{"hard_limit_usd":100.0,"system_hard_limit_usd":100.0}`))
	})
	mux.HandleFunc("/v1/dashboard/billing/usage", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk-newapi-test" {
			t.Fatalf("Authorization = %q", got)
		}
		// Simulate cumulative 25.00 USD (2500 cents)
		_, _ = w.Write([]byte(`{"total_usage":2500}`))
	})
	mux.HandleFunc("/api/pricing", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"group_ratio":{"default":1.0,"vip":0.6}}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	ch := &connector.Channel{SiteURL: srv.URL}
	sess := &connector.AuthSession{APIKey: "sk-newapi-test"}
	if err := c.CheckAuth(context.Background(), ch, sess); err != nil {
		t.Fatalf("CheckAuth: %v", err)
	}
	bal, err := c.GetBalance(context.Background(), ch, sess)
	if err != nil || bal.Balance != 75.0 {
		t.Fatalf("GetBalance = %#v, err=%v", bal, err)
	}
	costs, err := c.GetCosts(context.Background(), ch, sess)
	if err != nil || costs.TodayCost != 25.0 || costs.TotalCost != 25.0 {
		t.Fatalf("GetCosts = %#v, err=%v", costs, err)
	}
	rates, err := c.GetRates(context.Background(), ch, sess)
	if err != nil || !rates.Complete || len(rates.Items) != 2 || rates.Items[0].ModelName != "default" || rates.Items[1].Ratio != 0.6 {
		t.Fatalf("GetRates = %#v, err=%v", rates, err)
	}
}

func TestNewAPIV1JWTLoginRefreshAndHeaderPriority(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/user/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "refresh-token-1"})
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"access_token":"jwt-v1","access_expires_at":1999999999,"token_type":"Bearer","user":{"id":42,"username":"root"}}}`))
	})
	mux.HandleFunc("/api/user/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), "new_api_refresh=refresh-token-1") {
			t.Fatalf("refresh cookie = %q", r.Header.Get("Cookie"))
		}
		if r.Header.Get("New-Api-User") != "42" {
			t.Fatalf("New-Api-User = %q", r.Header.Get("New-Api-User"))
		}
		http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "refresh-token-2"})
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"access_token":"jwt-v2","access_expires_at":2000000100}}`))
	})
	mux.HandleFunc("/api/user/self", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer jwt-v2" {
			t.Fatalf("Authorization = %q, want Bearer jwt-v2", r.Header.Get("Authorization"))
		}
		if r.Header.Get("New-Api-User") != "42" {
			t.Fatalf("New-Api-User = %q, want 42", r.Header.Get("New-Api-User"))
		}
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"id":42,"quota":5000000,"used_quota":0}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	ch := &connector.Channel{SiteURL: srv.URL, Username: "root", Password: "secret"}
	sess, err := c.Login(context.Background(), ch)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if sess.AccessToken != "jwt-v1" || sess.UserID != "42" || !strings.Contains(sess.RefreshToken, "new_api_refresh=refresh-token-1") {
		t.Fatalf("unexpected v1 session: %#v", sess)
	}
	refreshed, err := c.RefreshSession(context.Background(), ch, sess)
	if err != nil {
		t.Fatalf("RefreshSession: %v", err)
	}
	if refreshed.AccessToken != "jwt-v2" || !strings.Contains(refreshed.RefreshToken, "new_api_refresh=refresh-token-2") {
		t.Fatalf("unexpected refreshed session: %#v", refreshed)
	}
	if err := c.CheckAuth(context.Background(), ch, refreshed); err != nil {
		t.Fatalf("CheckAuth after refresh: %v", err)
	}
}

func TestNewAPIQuotaNormalizationBareAndMaskedKeysAndSafeUpdate(t *testing.T) {
	var putQueries []string
	var putBodies []map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000,"price":1}}`))
	})
	mux.HandleFunc("/api/user/self/groups", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"default":{"ratio":1,"desc":"默认分组"}}}`))
	})
	mux.HandleFunc("/api/token/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			// Return raw array format (older NewAPI) with one masked key and one bare plaintext key.
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":[
				{"id":1,"name":"masked-one","key":"JZK4**********vNFu","status":1,"remain_quota":46250000,"used_quota":3750000,"unlimited_quota":false,"group":"default"},
				{"id":2,"name":"bare-two","key":"abc1234567890xyz","status":2,"remain_quota":0,"used_quota":500000,"unlimited_quota":false,"group":"default"}
			]}`))
		case http.MethodPut:
			putQueries = append(putQueries, r.URL.RawQuery)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			putBodies = append(putBodies, body)
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"id":1,"name":"renamed","status":1,"remain_quota":46250000,"used_quota":3750000,"unlimited_quota":false,"group":"default"}}`))
		}
	})
	mux.HandleFunc("/api/token/1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"id":1,"name":"masked-one","status":1,"remain_quota":46250000,"used_quota":3750000,"unlimited_quota":false,"expired_time":-1,"group":"default","allow_ips":"1.2.3.4"}}`))
	})
	mux.HandleFunc("/api/token/1/key", func(w http.ResponseWriter, r *http.Request) {
		// NewAPI v1.0 returns bare key without sk- prefix
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"key":"JZK4plaintext9999vNFu"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	ch := &connector.Channel{SiteURL: srv.URL}
	sess := &connector.AuthSession{AccessToken: "tok", UserID: "1"}

	page, err := c.ListAPIKeys(context.Background(), ch, sess, connector.APIKeyQuery{Status: "active"})
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("filtered active items = %d, want 1", len(page.Items))
	}
	item := page.Items[0]
	if item.Key != "" || item.KeyMasked != "sk-JZK4**********vNFu" {
		t.Fatalf("masked key normalization = key:%q masked:%q", item.Key, item.KeyMasked)
	}
	if item.Quota != 100 || item.QuotaUsed != 7.5 || item.UnlimitedQuota {
		t.Fatalf("quota USD conversion = quota:%v used:%v unlimited:%v, want 100/7.5/false", item.Quota, item.QuotaUsed, item.UnlimitedQuota)
	}

	allPage, err := c.ListAPIKeys(context.Background(), ch, sess, connector.APIKeyQuery{})
	if err != nil || len(allPage.Items) != 2 {
		t.Fatalf("allPage = %#v err=%v", allPage, err)
	}
	if allPage.Items[1].Key != "sk-abc1234567890xyz" {
		t.Fatalf("bare key normalization = %q", allPage.Items[1].Key)
	}

	revealed, err := c.RevealAPIKey(context.Background(), ch, sess, 1)
	if err != nil || revealed != "sk-JZK4plaintext9999vNFu" {
		t.Fatalf("RevealAPIKey = %q err=%v", revealed, err)
	}

	// Status-only update must use ?status_only=true
	if _, err := c.UpdateAPIKey(context.Background(), ch, sess, 1, connector.APIKeyUpdateRequest{Status: strPtr("disabled")}); err != nil {
		t.Fatalf("status-only UpdateAPIKey: %v", err)
	}
	// Partial edit must GET existing and preserve allow_ips & remain_quota
	if _, err := c.UpdateAPIKey(context.Background(), ch, sess, 1, connector.APIKeyUpdateRequest{Name: strPtr("renamed")}); err != nil {
		t.Fatalf("partial UpdateAPIKey: %v", err)
	}
	if len(putQueries) != 2 || putQueries[0] != "status_only=true" || putQueries[1] != "" {
		t.Fatalf("putQueries = %#v", putQueries)
	}
	if putBodies[1]["allow_ips"] != "1.2.3.4" || putBodies[1]["remain_quota"] != float64(46250000) || putBodies[1]["group"] != "default" {
		t.Fatalf("partial edit lost existing fields: %#v", putBodies[1])
	}
}

func TestNewAPIRechargeLedgerUsageStatsAndUsageRecords(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000,"price":1}}`))
	})
	mux.HandleFunc("/api/log/self/stat", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":3750000}}`))
	})
	mux.HandleFunc("/api/log/self", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("type") {
		case "1":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"items":[{"id":10,"quota":50000000,"created_at":1700000100}],"total":1}}`))
		case "2":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"items":[{"id":20,"quota":1250000,"created_at":1700000200,"token_id":1},{"id":21,"quota":2500000,"created_at":1700000300,"token_id":1}],"total":2}}`))
		default:
			t.Fatalf("unexpected log type %q", r.URL.Query().Get("type"))
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	ch := &connector.Channel{SiteURL: srv.URL}
	sess := &connector.AuthSession{AccessToken: "tok", UserID: "1"}
	start := time.Unix(1700000000, 0)
	end := time.Unix(1700001000, 0)

	ledger, err := c.GetRechargeLedger(context.Background(), ch, sess)
	if err != nil {
		t.Fatalf("GetRechargeLedger: %v", err)
	}
	if ledger.TotalCompletedAmount != 100 || ledger.CompletedOrders != 1 || !ledger.Complete {
		t.Fatalf("ledger = %#v", ledger)
	}

	stats, err := c.GetUsagePageStatsForRange(context.Background(), ch, sess, start, end)
	if err != nil {
		t.Fatalf("GetUsagePageStatsForRange: %v", err)
	}
	if stats.ActualCost != 7.5 || stats.Cost != 7.5 || stats.Requests != 2 {
		t.Fatalf("stats = %#v", stats)
	}

	var collected []connector.UsageRecord
	err = c.CollectUsageRecordsForRange(context.Background(), ch, sess, start, end, func(page []connector.UsageRecord) error {
		collected = append(collected, page...)
		return nil
	})
	if err != nil {
		t.Fatalf("CollectUsageRecordsForRange: %v", err)
	}
	if len(collected) != 2 || collected[0].ActualCost != 2.5 || collected[1].ActualCost != 5.0 {
		t.Fatalf("collected = %#v", collected)
	}
}

// Regression for issue #48: GetCosts must start "today" at Beijing midnight
// (the business-page billing day) even when the process runs with TZ=UTC,
// for both the session and the API-key branches.
func TestGetCostsUsesBeijingDayStartRegardlessOfProcessTimezone(t *testing.T) {
	origLocal := time.Local
	time.Local = time.UTC
	defer func() { time.Local = origLocal }()

	beijing := time.FixedZone("Asia/Shanghai", 8*3600)

	t.Run("session branch", func(t *testing.T) {
		var startTimestamps []int64
		mux := http.NewServeMux()
		mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota_per_unit":500000}}`))
		})
		mux.HandleFunc("/api/log/self/stat", func(w http.ResponseWriter, r *http.Request) {
			stamp, err := strconv.ParseInt(r.URL.Query().Get("start_timestamp"), 10, 64)
			if err != nil {
				t.Errorf("parse start_timestamp: %v", err)
				return
			}
			startTimestamps = append(startTimestamps, stamp)
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1000000}}`))
		})
		mux.HandleFunc("/api/user/self", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"quota":1,"used_quota":500000}}`))
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		before := time.Now().In(beijing).Format("2006-01-02")
		if _, err := New().GetCosts(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{Cookie: "session=1", UserID: "7"}); err != nil {
			t.Fatalf("GetCosts session: %v", err)
		}
		after := time.Now().In(beijing).Format("2006-01-02")
		if len(startTimestamps) != 1 {
			t.Fatalf("stat requests = %d, want 1", len(startTimestamps))
		}
		got := time.Unix(startTimestamps[0], 0).In(beijing)
		if got.Format("15:04:05") != "00:00:00" {
			t.Fatalf("start_timestamp in Beijing = %s, want 00:00:00", got.Format("2006-01-02 15:04:05"))
		}
		if got.Format("2006-01-02") != before && got.Format("2006-01-02") != after {
			t.Fatalf("start date in Beijing = %s, want %s", got.Format("2006-01-02"), before)
		}
	})

	t.Run("api key branch", func(t *testing.T) {
		var startDates []string
		mux := http.NewServeMux()
		mux.HandleFunc("/v1/dashboard/billing/usage", func(w http.ResponseWriter, r *http.Request) {
			startDates = append(startDates, r.URL.Query().Get("start_date"))
			_, _ = w.Write([]byte(`{"total_usage":100}`))
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		before := time.Now().In(beijing).Format("2006-01-02")
		if _, err := New().GetCosts(context.Background(), &connector.Channel{SiteURL: srv.URL}, &connector.AuthSession{APIKey: "sk-test"}); err != nil {
			t.Fatalf("GetCosts api key: %v", err)
		}
		after := time.Now().In(beijing).Format("2006-01-02")
		if len(startDates) == 0 {
			t.Fatalf("billing usage requests = 0, want at least 1")
		}
		// First call is today's usage; it must start on the Beijing date.
		if startDates[0] != before && startDates[0] != after {
			t.Fatalf("today start_date = %s, want Beijing date %s", startDates[0], before)
		}
	})
}
