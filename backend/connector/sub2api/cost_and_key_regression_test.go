package sub2api

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestGetCostForRangeAppliesRechargeMultiplier(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/usage":
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[
				{"id":1,"request_id":"req-1","model":"gpt-4o","actual_cost":10,"api_key_id":7,"created_at":"2026-12-18T10:00:00+08:00"},
				{"id":2,"request_id":"req-2","model":"gpt-4o","actual_cost":5,"api_key_id":7,"created_at":"2026-12-18T12:00:00+08:00"}
			],"total":2,"page":1,"page_size":1000}}`))
		case "/api/v1/keys":
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"id":7,"name":"k1"}],"total":1,"page":1,"page_size":100}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := New()
	mult := 2.0
	ch := &connector.Channel{
		Name:                   "Sub2-Mult",
		SiteURL:                srv.URL,
		RechargeMultiplier:     &mult,
		RechargeMultiplierMode: "divide",
	}
	sess := &connector.AuthSession{AccessToken: "jwt-token"}
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	start := time.Date(2026, 12, 18, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)

	res, err := client.GetCostForRange(context.Background(), ch, sess, start, end)
	if err != nil {
		t.Fatalf("GetCostForRange: %v", err)
	}
	// Raw actual_cost is 15; divide by multiplier 2.0 => 7.5.
	if math.Abs(res.Cost-7.5) > 1e-6 {
		t.Fatalf("GetCostForRange Cost = %v, want 7.5", res.Cost)
	}
	if len(res.Daily) != 1 || math.Abs(res.Daily[0].Cost-7.5) > 1e-6 {
		t.Fatalf("GetCostForRange Daily = %+v, want [{2026-12-18 7.5 true}]", res.Daily)
	}
}

func TestBuildSub2UpdateAPIKeyPreservesOmittedIPLists(t *testing.T) {
	name := "renamed-key"
	partialBody, err := buildSub2UpdateAPIKey(connector.APIKeyUpdateRequest{Name: &name})
	if err != nil {
		t.Fatalf("partial update: %v", err)
	}
	if _, exists := partialBody["ip_whitelist"]; exists {
		t.Fatalf("omitted ip_whitelist must not be sent, got %+v", partialBody)
	}
	if _, exists := partialBody["ip_blacklist"]; exists {
		t.Fatalf("omitted ip_blacklist must not be sent, got %+v", partialBody)
	}

	explicitClear, err := buildSub2UpdateAPIKey(connector.APIKeyUpdateRequest{
		IPWhitelist: []string{},
		IPBlacklist: []string{"1.2.3.4"},
	})
	if err != nil {
		t.Fatalf("explicit clear: %v", err)
	}
	wl, ok := explicitClear["ip_whitelist"].([]string)
	if !ok || len(wl) != 0 {
		t.Fatalf("explicit empty ip_whitelist should send [], got %#v", explicitClear["ip_whitelist"])
	}
	bl, ok := explicitClear["ip_blacklist"].([]string)
	if !ok || len(bl) != 1 || bl[0] != "1.2.3.4" {
		t.Fatalf("explicit ip_blacklist mismatch: got %#v", explicitClear["ip_blacklist"])
	}
}
