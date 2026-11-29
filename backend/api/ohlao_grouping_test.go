package api

import (
	"errors"
	"github.com/bejix/upstream-ops/backend/connector"
	"testing"
)

func TestGroupingPriceIdentityAndManualState(t *testing.T) {
	gid := int64(20)
	base := groupingAccount{ID: 1, Name: "fixed key", Platform: "openai", Status: "active", Schedulable: true, Cost: 0.05, Secret: "test-only", Binding: groupingBinding{ChannelID: 8, GroupID: 20, KeyID: 9, GroupName: "Pro", Platform: "openai", Source: "fixed_upstream_group", Compatible: []int64{1, 2, 3, 4, 5}}, Groups: []groupingMembership{{ID: 6, Priority: 7}}}
	groups := []groupingGroup{{ID: 1, Name: "exact", Platform: "openai", Status: "active", SubscriptionType: "standard", Rate: .06}, {ID: 2, Name: "short", Platform: "openai", Status: "active", SubscriptionType: "standard", Rate: .0599996}, {ID: 3, Name: "image", Platform: "gemini", Status: "active", SubscriptionType: "standard", Rate: .5}, {ID: 4, Name: "subscription", Platform: "openai", Status: "active", SubscriptionType: "subscription", Rate: .5}, {ID: 5, Name: "paused", Platform: "openai", Status: "active", SubscriptionType: "standard", Rate: .5}, {ID: 6, Name: "existing deficit", Platform: "openai", Status: "active", SubscriptionType: "standard", Rate: .01}}
	base.Paused = []int64{5}
	key := connector.APIKey{ID: 9, Key: "test-only", GroupID: &gid, GroupName: "Pro", Status: "active", GroupRatio: .05, GroupRateVerified: true}
	for _, tc := range []struct {
		name   string
		change func(*groupingAccount, *connector.APIKey)
		err    error
		want   string
		adds   int
	}{
		{name: "safe only", want: "ready", adds: 1},
		{name: "unknown", err: errors.New("timeout"), want: "unknown"},
		{name: "manual pause", change: func(a *groupingAccount, k *connector.APIKey) { a.Schedulable = false }, want: "paused"},
		{name: "different secret", change: func(a *groupingAccount, k *connector.APIKey) { k.Key = "another" }, want: "manual"},
		{name: "rates unavailable", change: func(a *groupingAccount, k *connector.APIKey) { k.GroupRateVerified = false }, want: "unknown"},
		{name: "price drift", change: func(a *groupingAccount, k *connector.APIKey) { k.GroupRatio = .1 }, want: "manual"},
		{name: "media manual", change: func(a *groupingAccount, k *connector.APIKey) { a.Binding.Manual = true }, want: "manual"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, k := base, key
			if tc.change != nil {
				tc.change(&a, &k)
			}
			r := planGroupingRow(a, groups, []connector.APIKey{k}, tc.err)
			if r.State != tc.want {
				t.Fatalf("state=%s want=%s", r.State, tc.want)
			}
			adds := 0
			for _, g := range r.Targets {
				if g.Action == "add" {
					adds++
					if g.ID != 1 {
						t.Fatalf("unsafe group %d", g.ID)
					}
				}
				if g.ID == 6 && g.Action != "keep" {
					t.Fatal("existing relationship removed")
				}
			}
			if adds != tc.adds {
				t.Fatalf("additions=%d want=%d", adds, tc.adds)
			}
		})
	}
}
