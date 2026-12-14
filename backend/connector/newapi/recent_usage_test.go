package newapi

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/connector"
)

func TestRecentUsageReviewPaginationAndPrecision(t *testing.T) {
	for _, scenario := range []string{"complete", "short", "array", "second_page_error", "repeated_page", "malformed", "since"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			pages := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/status" {
					_, _ = w.Write([]byte(`{"success":true,"data":{"quota_per_unit":500000,"price":1}}`))
					return
				}
				if r.URL.Path != "/api/log/self" {
					http.NotFound(w, r)
					return
				}
				page, _ := strconv.Atoi(r.URL.Query().Get("p"))
				if r.URL.Query().Get("size") != "100" || r.URL.Query().Get("token_name") != "key" {
					t.Errorf("bad params %s", r.URL.RawQuery)
				}
				pages++
				if page == 2 && scenario == "second_page_error" {
					w.WriteHeader(500)
					return
				}
				if scenario == "malformed" {
					_, _ = w.Write([]byte(`{"success":true,"data":"invalid"}`))
					return
				}
				offset := (page - 1) * 100
				if scenario == "repeated_page" {
					offset = 0
				}
				count := 100
				if scenario == "short" {
					count = 3
				}
				items := []map[string]any{}
				for i := 0; i < count; i++ {
					items = append(items, map[string]any{"id": offset + i + 1, "quota": 1, "created_at": now.Add(-time.Duration(offset+i) * time.Second).Unix()})
				}
				var data any = map[string]any{"items": items}
				if scenario == "array" {
					data = items
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
			}))
			defer server.Close()
			multiplier := 1.01
			since := now.Add(-time.Hour)
			if scenario == "since" {
				since = now.Add(-10 * time.Second)
			}
			records, err := New().SampleRecentKeyUsage(context.Background(), &connector.Channel{SiteURL: server.URL, RechargeMultiplier: &multiplier}, &connector.AuthSession{UserID: "1", AccessToken: "test"}, 77, "key", since, 200)
			if scenario == "second_page_error" || scenario == "repeated_page" || scenario == "malformed" {
				if err == nil || len(records) != 0 {
					t.Fatalf("partial review returned as success: %d %v", len(records), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := 200
			if scenario == "short" {
				want = 3
				if pages != 1 {
					t.Fatalf("short page fetched again %d", pages)
				}
			}
			if scenario == "since" {
				want = 11
			}
			if len(records) != want {
				t.Fatalf("records %d want %d", len(records), want)
			}
			total := 0.0
			for _, record := range records {
				total += record.Cost
			}
			if math.Abs(total-float64(want)/500000/1.01) > 1e-14 {
				t.Fatalf("rounded request costs: %.16f", total)
			}
		})
	}
}
