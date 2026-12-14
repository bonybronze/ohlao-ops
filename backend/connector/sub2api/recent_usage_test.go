package sub2api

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
	for _, scenario := range []string{"complete", "short", "overlap", "second_page_error", "repeated_page", "since"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Now().UTC().Truncate(time.Second)
			pages := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path != "/api/v1/usage" {
					http.NotFound(w, r)
					return
				}
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				if r.URL.Query().Get("page_size") != "100" || r.URL.Query().Get("api_key_id") != "77" {
					t.Errorf("bad params %s", r.URL.RawQuery)
				}
				pages++
				if page == 2 && scenario == "second_page_error" {
					w.WriteHeader(500)
					return
				}
				offset := (page - 1) * 100
				if scenario == "repeated_page" {
					offset = 0
				}
				if scenario == "overlap" && page == 2 {
					offset--
				}
				count := 100
				if scenario == "short" {
					count = 3
				}
				items := []map[string]any{}
				for i := 0; i < count; i++ {
					items = append(items, map[string]any{"id": offset + i + 1, "api_key_id": 77, "actual_cost": 0.00000321, "created_at": now.Add(-time.Duration(offset+i) * time.Second)})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"items": items}})
			}))
			defer server.Close()
			multiplier := 1.01
			since := now.Add(-time.Hour)
			if scenario == "since" {
				since = now.Add(-10 * time.Second)
			}
			records, err := New().SampleRecentKeyUsage(context.Background(), &connector.Channel{SiteURL: server.URL, RechargeMultiplier: &multiplier}, &connector.AuthSession{AccessToken: "test"}, 77, "key", since, 200)
			if scenario == "second_page_error" || scenario == "repeated_page" {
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
					t.Fatalf("short page fetched again: %d", pages)
				}
			}
			if scenario == "overlap" {
				want = 199
			}
			if scenario == "since" {
				want = 11
			}
			if len(records) != want {
				t.Fatalf("records %d want %d", len(records), want)
			}
			total := 0.0
			seen := map[int64]bool{}
			for _, record := range records {
				if seen[record.UpstreamID] {
					t.Fatal("duplicate record")
				}
				seen[record.UpstreamID] = true
				total += record.Cost
			}
			if math.Abs(total-float64(want)*0.00000321/1.01) > 1e-14 {
				t.Fatalf("rounded request costs: %.16f", total)
			}
		})
	}
}
