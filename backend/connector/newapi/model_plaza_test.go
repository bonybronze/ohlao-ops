package newapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestModelPlazaCompleteness(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		items      int
		complete   bool
	}{
		{"expanded", `{"success":true,"total":1,"data":[{"model_name":"one","enable_groups":["a","b"]}]}`, 2, true},
		{"business failure", `{"success":false,"data":[{"model_name":"one"}]}`, 0, false},
		{"partial", `{"success":true,"partial":true,"data":[{"model_name":"one"}]}`, 1, false},
		{"nested outer", `{"success":true,"complete":false,"data":{"data":[{"model_name":"one"}]}}`, 1, false},
		{"nested inner", `{"success":true,"data":{"has_more":true,"data":[{"model_name":"one"}]}}`, 1, false},
		{"nested complete", `{"success":true,"data":{"data":[{"model_name":"one"}]}}`, 1, true},
		{"more pages", `{"success":true,"page":1,"pages":2,"data":[{"model_name":"one"}]}`, 1, false},
		{"raw count", `{"success":true,"total":2,"data":[{"model_name":"one","enable_groups":["a","b"]}]}`, 2, false},
		{"invalid", `{"success":true,"data":[{"model_name":"one"},{"model_name":" "}]}`, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			got, err := New().GetModelPlaza(context.Background(), &connector.Channel{SiteURL: server.URL}, nil)
			if tc.items == 0 {
				if err == nil || got != nil {
					t.Fatal("expected business failure")
				}
				return
			}
			if err != nil || got.Complete != tc.complete || len(got.Items) != tc.items {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestModelPlazaNegativeVendorIDAndAutoGroupDesc(t *testing.T) {
	body := `{
		"success": true,
		"group_ratio": {"default": 1.0},
		"usable_group": {"default": "默认分组", "auto": {"ratio": "自动", "desc": "自动智能路由"}},
		"vendors": [{"id": -1012, "name": "OpenAI"}],
		"data": [{
			"model_name": "gpt-4o",
			"quota_type": 0,
			"model_ratio": 1.25,
			"completion_ratio": 4,
			"cache_ratio": 0.5,
			"vendor_id": -1012,
			"enable_groups": ["default", "auto"]
		}]
	}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()

	got, err := New().GetModelPlaza(context.Background(), &connector.Channel{SiteURL: server.URL}, nil)
	if err != nil {
		t.Fatalf("GetModelPlaza: %v", err)
	}
	if !got.Complete || len(got.Items) != 2 {
		t.Fatalf("got = %+v", got)
	}
	byGroup := map[string]connector.ModelPlazaModel{}
	for _, it := range got.Items {
		byGroup[it.GroupName] = it
	}
	if byGroup["default"].Vendor != "OpenAI" {
		t.Fatalf("vendor = %q, want OpenAI (negative vendor_id -1012)", byGroup["default"].Vendor)
	}
	if byGroup["default"].Pricing["group_desc"] != "默认分组" {
		t.Fatalf("default group desc = %#v", byGroup["default"].Pricing)
	}
	if byGroup["auto"].Pricing["group_desc"] != "自动智能路由" {
		t.Fatalf("auto group desc = %#v, want 自动智能路由", byGroup["auto"].Pricing)
	}
	if byGroup["default"].Raw["cache_ratio"] != 0.5 {
		t.Fatalf("cache_ratio = %#v, want 0.5", byGroup["default"].Raw["cache_ratio"])
	}
}
