package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestIsWithinQuietHoursOvernightAndDaytime(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	at := func(h, m int) time.Time {
		return time.Date(2026, 12, 9, h, m, 0, 0, loc)
	}
	if !IsWithinQuietHours(at(23, 45), "23:30", "08:30") {
		t.Fatal("23:45 should be inside overnight quiet hours")
	}
	if !IsWithinQuietHours(at(3, 10), "23:30", "08:30") {
		t.Fatal("03:10 should be inside overnight quiet hours")
	}
	if IsWithinQuietHours(at(8, 30), "23:30", "08:30") {
		t.Fatal("08:30 end boundary should be outside quiet hours")
	}
	if IsWithinQuietHours(at(14, 0), "23:30", "08:30") {
		t.Fatal("14:00 should be outside overnight quiet hours")
	}
	if !IsWithinQuietHours(at(13, 0), "12:00", "14:00") {
		t.Fatal("13:00 should be inside daytime quiet window")
	}
}

func TestQuietHoursAllowsP0AndDigestButSuppressesP1(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	d := NewDispatcherWithCooldown(nil, nil, nil, Policy{
		QuietHoursEnabled: true,
		QuietHoursStart:   "23:30",
		QuietHoursEnd:     "08:30",
	}, nil)
	d.nowFunc = func() time.Time {
		return time.Date(2026, 12, 9, 2, 0, 0, 0, loc)
	}

	if d.suppressedByQuietHours(Message{Event: storage.EventRealCostSurgePaused}) {
		t.Fatal("P0 real cost surge must bypass quiet hours")
	}
	if d.suppressedByQuietHours(Message{Event: storage.EventDailyAutopilotDigest}) {
		t.Fatal("scheduled daily digest must bypass quiet hours")
	}
	if !d.suppressedByQuietHours(Message{Event: storage.EventGroupRedundancyDegraded}) {
		t.Fatal("P1 alert should be suppressed during quiet hours")
	}
}

func TestBuildDecisionCardAndDeepLinkFormatting(t *testing.T) {
	card := BuildDecisionCardMessage(DecisionCard{
		Event:       storage.EventRealCostSurgePaused,
		ChannelID:   5,
		ModelName:   "ChatGPT 免费UltraFast",
		Headline:    "MD 暗涨触发实测熔断，已自动摘除",
		AccountLine: "MD-FAST-01 实测 0.28x > 售价 0.18x",
		ActionTaken: "已自动从 168 组移除并回写成本倍率",
		Redundancy:  "168 组剩余 1 家独立上游（SIX）",
		NextStep:    "建议从预备池补入第 2 家独立上游",
		DeepLink:    "/channels/keys?view=inbox&group_id=168",
	})
	if card.Severity != SeverityP0 {
		t.Fatalf("severity = %q, want p0", card.Severity)
	}
	d := NewDispatcherWithCooldown(nil, nil, nil, Policy{
		NotificationPrefix: "[OHLao] ",
		PublicBaseURL:      "https://ops.example.com/ops",
	}, nil)
	formatted := d.withNotificationPrefix(card)
	if !strings.HasPrefix(formatted.Subject, "[OHLao] [P0] ") {
		t.Fatalf("unexpected subject: %q", formatted.Subject)
	}
	if !strings.Contains(formatted.Body, "直达处理：https://ops.example.com/ops/channels/keys?view=inbox&group_id=168") {
		t.Fatalf("missing resolved deep link in body: %q", formatted.Body)
	}
}

func TestRelevanceFilterSuppressesIrrelevantRateChange(t *testing.T) {
	d := NewDispatcherWithCooldown(nil, nil, nil, Policy{
		RelevanceFilterEnabled: true,
		BatchRateChanges:       true,
	}, nil)
	d.SetRateImpactEnricher(func(ctx context.Context, ch *storage.Channel, event storage.NotificationEvent, changes []RateChange) *RateImpactAssessment {
		return &RateImpactAssessment{Relevant: false, Arbitrage: false}
	})
	// repo is nil: if relevance filter fails to suppress, this would panic or fail on repo access.
	err := d.DispatchRateBatch(context.Background(), &storage.Channel{ID: 1, Name: "MD", MonitorEnabled: true}, []RateChange{
		{GroupName: "unused-group", OldRatio: 0.10, NewRatio: 0.20},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
