package api

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/bejix/upstream-ops/backend/connector"
	"github.com/bejix/upstream-ops/backend/storage"
)

type maskedRevealStub struct {
	apiKeyChannelServiceStub
	pages       map[uint]*connector.APIKeyPage
	reveals     map[int64]string
	revealErr   error
	revealCalls atomic.Int32
}

func (s *maskedRevealStub) ListAPIKeys(_ context.Context, channelID uint, _ connector.APIKeyQuery) (*connector.APIKeyPage, error) {
	if p, ok := s.pages[channelID]; ok {
		items := append([]connector.APIKey(nil), p.Items...)
		return &connector.APIKeyPage{
			Items: items,
			Total: int64(len(items)),
			Page:  1,
			Pages: 1,
		}, nil
	}
	return &connector.APIKeyPage{}, nil
}

func (s *maskedRevealStub) RevealAPIKey(_ context.Context, _ uint, keyID int64) (string, error) {
	s.revealCalls.Add(1)
	if s.revealErr != nil {
		return "", s.revealErr
	}
	if plain, ok := s.reveals[keyID]; ok {
		return plain, nil
	}
	return "", errors.New("sub2api 未返回完整密钥")
}

func TestAccountKeyMatchesUpstreamKeyAfterAccountIDMigration(t *testing.T) {
	account := ohlaoAccountKeyBaseline{ID: 5910, APIKey: "  sk-migrated-account  "}
	keys := map[string]connector.APIKey{
		"sk-migrated-account": {Key: "sk-migrated-account"},
	}

	if !accountKeyMatchesUpstreamKey(account, keys) {
		t.Fatal("migrated account should match its stable upstream API key")
	}
}

func TestAccountKeyMatchesUpstreamKeyRejectsUnknownKey(t *testing.T) {
	account := ohlaoAccountKeyBaseline{ID: 5910, APIKey: "sk-unknown"}
	keys := map[string]connector.APIKey{
		"sk-current": {Key: "sk-current"},
	}

	if accountKeyMatchesUpstreamKey(account, keys) {
		t.Fatal("account with an unknown upstream key must not be matched")
	}
}

func TestListAllChannelAPIKeysHydratesMaskedAndCachesPlaintext(t *testing.T) {
	resetOHLaoRevealedAPIKeyCacheForTest()
	defer resetOHLaoRevealedAPIKeyCacheForTest()

	stub := &maskedRevealStub{
		pages: map[uint]*connector.APIKeyPage{
			17: {
				Items: []connector.APIKey{
					{ID: 101, Name: "k1", Key: "sk-abc****wxyz", GroupRatio: 0.35},
					{ID: 102, Name: "k2", Key: "sk-def****1234", GroupRatio: 0.50},
				},
			},
		},
		reveals: map[int64]string{
			101: "sk-abc000000wxyz",
			102: "sk-def0000001234",
		},
	}
	d := &Deps{ChannelSvc: stub}

	keys, err := listAllChannelAPIKeys(context.Background(), d, 17)
	if err != nil {
		t.Fatalf("first listAllChannelAPIKeys failed: %v", err)
	}
	if len(keys) != 2 || keys[0].Key != "sk-abc000000wxyz" || keys[1].Key != "sk-def0000001234" {
		t.Fatalf("hydrated keys mismatch: %+v", keys)
	}
	if got := stub.revealCalls.Load(); got != 2 {
		t.Fatalf("expected 2 reveal calls on cold cache, got %d", got)
	}

	keys2, err := listAllChannelAPIKeys(context.Background(), d, 17)
	if err != nil {
		t.Fatalf("second listAllChannelAPIKeys failed: %v", err)
	}
	if len(keys2) != 2 || keys2[0].Key != "sk-abc000000wxyz" || keys2[1].Key != "sk-def0000001234" {
		t.Fatalf("cached keys mismatch: %+v", keys2)
	}
	if got := stub.revealCalls.Load(); got != 2 {
		t.Fatalf("expected positive cache hit without extra reveal calls, got %d", got)
	}
}

func TestBuildRateMonitorMatchesHashedMaskedKeysWithNegativeCache(t *testing.T) {
	resetOHLaoRevealedAPIKeyCacheForTest()
	defer resetOHLaoRevealedAPIKeyCacheForTest()

	stub := &maskedRevealStub{
		pages: map[uint]*connector.APIKeyPage{
			17: {
				Items: []connector.APIKey{
					{ID: 15097, Name: "SIX-KIRO-03", Key: "", KeyMasked: "sk-8f3a1****cd6d", KeyPrefix: "sk-8f3a1", GroupName: "Claude-Kiro【企业】", GroupRatio: 0.35},
					{ID: 15098, Name: "SIX-HS-01", Key: "", KeyMasked: "sk-9b2c4****ee12", KeyPrefix: "sk-9b2c4", GroupName: "GPT 不降智2", GroupRatio: 0.09},
					{ID: 15099, Name: "dup-a", Key: "", KeyMasked: "sk-same1****aaaa", KeyPrefix: "sk-same1", GroupName: "g-a", GroupRatio: 0.2},
					{ID: 15100, Name: "dup-b", Key: "", KeyMasked: "sk-same1****aaaa", KeyPrefix: "sk-same1", GroupName: "g-b", GroupRatio: 0.3},
				},
			},
		},
		revealErr: errors.New("sub2api 未返回完整密钥"),
	}
	channels := []storage.Channel{{
		ID:             17,
		Name:           "Upstream-A",
		Type:           storage.ChannelTypeSub2API,
		SiteURL:        "https://upstream-a.example.com",
		MonitorEnabled: true,
	}}
	accounts := []ohlaoAccountKeyBaseline{
		{
			ID:          6228,
			Name:        "UP-A-KIRO-03",
			BaseURL:     "https://upstream-a.example.com",
			APIKey:      "sk-8f3a199999999cd6d",
			Schedulable: true,
			GroupRates:  []ohlaoSchedulerGroupRate{{ID: 9, Name: "KIRO 企业版", RateMultiplier: 0.30}},
		},
		{
			ID:          5911,
			Name:        "UP-A-HS-01",
			BaseURL:     "",
			APIKey:      "sk-9b2c488888888ee12",
			Schedulable: true,
			GroupRates:  []ohlaoSchedulerGroupRate{{ID: 76, Name: "ChatGPT 高缓高速", RateMultiplier: 0.10}},
		},
		{
			ID:          6999,
			Name:        "dup-name-mismatch",
			BaseURL:     "https://upstream-a.example.com",
			APIKey:      "sk-same155555555aaaa",
			Schedulable: true,
			GroupRates:  []ohlaoSchedulerGroupRate{{ID: 1, Name: "dup", RateMultiplier: 0.25}},
		},
	}

	items, errs := buildOHLaoRateMonitorItems(context.Background(), &Deps{ChannelSvc: stub}, channels, accounts, nil)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %+v", errs)
	}
	if got := stub.revealCalls.Load(); got != 1 {
		t.Fatalf("probe-first should stop after 1 unsupported reveal call, got %d", got)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items (including missing base_url matched by mask), got %d: %+v", len(items), items)
	}
	byAcc := map[int64]ohlaoRateMonitorItem{}
	for _, it := range items {
		byAcc[it.AccountID] = it
	}
	if !byAcc[6228].Matched || byAcc[6228].MatchSource != "掩码 key 匹配" || byAcc[6228].UpstreamRatio == nil || *byAcc[6228].UpstreamRatio != 0.35 {
		t.Fatalf("expected 6228 masked match with 0.35 upstream ratio, got %+v", byAcc[6228])
	}
	if !byAcc[5911].Matched || byAcc[5911].MatchSource != "掩码 key 匹配" || byAcc[5911].UpstreamRatio == nil || *byAcc[5911].UpstreamRatio != 0.09 {
		t.Fatalf("expected 5911 masked match with empty base_url, got %+v", byAcc[5911])
	}
	if byAcc[6999].Matched {
		t.Fatalf("ambiguous mask without unique name must not match, got %+v", byAcc[6999])
	}

	// Second call must respect channel negative cache (0 extra reveal calls).
	if _, errs2 := buildOHLaoRateMonitorItems(context.Background(), &Deps{ChannelSvc: stub}, channels, accounts, nil); len(errs2) != 0 {
		t.Fatalf("unexpected second call errors: %+v", errs2)
	}
	if got := stub.revealCalls.Load(); got != 1 {
		t.Fatalf("channel unsupported cache should avoid repeated reveal probes, got %d", got)
	}
}
