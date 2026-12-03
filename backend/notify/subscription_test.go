package notify

import (
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestSubscriptionMatchesLegacyAllEvents(t *testing.T) {
	sub := Subscription{
		ChannelIDs: []uint{1},
		Mode:       SubscriptionModeGroups,
		Groups:     []string{"beta"},
	}

	if !sub.Matches(Message{ChannelID: 1, Event: storage.EventAnnouncement}) {
		t.Fatal("legacy subscription should match non-rate events")
	}
	if !sub.Matches(Message{ChannelID: 1, Event: storage.EventRateChanged, ModelName: "beta"}) {
		t.Fatal("legacy subscription should match selected rate group")
	}
	if sub.Matches(Message{ChannelID: 1, Event: storage.EventRateChanged, ModelName: "gamma"}) {
		t.Fatal("legacy subscription should reject unselected rate group")
	}
}

func TestSubscriptionMatchesSpecifiedEvents(t *testing.T) {
	sub := Subscription{
		ChannelIDs: []uint{1},
		Mode:       SubscriptionModeAll,
		Events: []storage.NotificationEvent{
			storage.EventAnnouncement,
			storage.EventBalanceLow,
		},
	}

	if !sub.Matches(Message{ChannelID: 1, Event: storage.EventAnnouncement}) {
		t.Fatal("subscription should match selected announcement event")
	}
	if !sub.Matches(Message{ChannelID: 1, Event: storage.EventBalanceLow}) {
		t.Fatal("subscription should match selected balance event")
	}
	if sub.Matches(Message{ChannelID: 1, Event: storage.EventMonitorFailed}) {
		t.Fatal("subscription should reject unselected event")
	}
	if sub.Matches(Message{ChannelID: 2, Event: storage.EventAnnouncement}) {
		t.Fatal("subscription should reject another channel")
	}
}

func TestSubscriptionMatchesSpecifiedEventsAndGroups(t *testing.T) {
	sub := Subscription{
		ChannelIDs: []uint{1},
		Mode:       SubscriptionModeGroups,
		Groups:     []string{"beta"},
		Events: []storage.NotificationEvent{
			storage.EventRateChanged,
			storage.EventSubscriptionExpiring,
		},
	}

	if !sub.Matches(Message{ChannelID: 1, Event: storage.EventRateChanged, ModelName: "beta"}) {
		t.Fatal("subscription should match selected rate event and group")
	}
	if sub.Matches(Message{ChannelID: 1, Event: storage.EventRateChanged, ModelName: "gamma"}) {
		t.Fatal("subscription should reject selected rate event with unselected group")
	}
	if !sub.Matches(Message{ChannelID: 1, Event: storage.EventSubscriptionExpiring}) {
		t.Fatal("subscription should match selected non-rate event without group")
	}
	if sub.Matches(Message{ChannelID: 1, Event: storage.EventAnnouncement}) {
		t.Fatal("subscription should reject unselected non-rate event")
	}
}

func TestSubscriptionRateChangedIncludesRateGuardTransitions(t *testing.T) {
	sub := Subscription{
		ChannelIDs: []uint{1},
		Mode:       SubscriptionModeGroups,
		Groups:     []string{"pro"},
		Events:     []storage.NotificationEvent{storage.EventRateChanged},
	}

	for _, event := range []storage.NotificationEvent{
		storage.EventRateGuardPaused,
		storage.EventRateGuardRecovered,
		storage.EventRateAutoAdjusted,
	} {
		if !sub.Matches(Message{ChannelID: 1, Event: event, ModelName: "pro"}) {
			t.Fatalf("rate_changed subscription should include %s", event)
		}
		if sub.Matches(Message{ChannelID: 1, Event: event, ModelName: "plus"}) {
			t.Fatalf("group filter should reject %s for another group", event)
		}
	}
}

// 多选渠道：一条规则覆盖多个上游，任一命中即放行。
func TestSubscriptionMatchesMultipleChannels(t *testing.T) {
	sub := Subscription{
		ChannelIDs: []uint{1, 2, 3},
		Mode:       SubscriptionModeAll,
	}

	if !sub.Matches(Message{ChannelID: 1, Event: storage.EventAnnouncement}) {
		t.Fatal("subscription should match first channel")
	}
	if !sub.Matches(Message{ChannelID: 2, Event: storage.EventBalanceLow}) {
		t.Fatal("subscription should match second channel")
	}
	if !sub.Matches(Message{ChannelID: 3, Event: storage.EventMonitorFailed}) {
		t.Fatal("subscription should match third channel")
	}
	if sub.Matches(Message{ChannelID: 4, Event: storage.EventAnnouncement}) {
		t.Fatal("subscription should reject channel not in list")
	}
}

// 解析旧格式 channel_id（单值）应自动规整为 ChannelIDs。
func TestParseSubscriptionsLegacyChannelID(t *testing.T) {
	list, err := ParseSubscriptions(`[{"channel_id":7,"mode":"all"}]`)
	if err != nil {
		t.Fatalf("parse legacy: %v", err)
	}
	if len(list) != 1 || len(list[0].ChannelIDs) != 1 || list[0].ChannelIDs[0] != 7 {
		t.Fatalf("legacy channel_id should migrate to ChannelIDs=[7], got %+v", list)
	}
	if !list[0].ActiveOnly {
		t.Fatal("legacy subscription should default to active_only=true")
	}
}

func TestSubscriptionActiveOnly(t *testing.T) {
	sub := Subscription{
		ChannelIDs: []uint{1},
		ActiveOnly: true,
		Mode:       SubscriptionModeAll,
	}
	msg := Message{ChannelID: 1, Event: storage.EventAnnouncement}
	if !sub.MatchesWithChannelActive(msg, true) {
		t.Fatal("active_only subscription should match active channel")
	}
	if sub.MatchesWithChannelActive(msg, false) {
		t.Fatal("active_only subscription should reject inactive channel")
	}

	sub.ActiveOnly = false
	if !sub.MatchesWithChannelActive(msg, false) {
		t.Fatal("active_only=false should allow inactive channel when explicitly configured")
	}
}

func TestSubscriptionMatchesExplicitGlobalSchedulerAlert(t *testing.T) {
	sub := Subscription{
		ChannelIDs: []uint{1},
		Events:     []storage.NotificationEvent{storage.EventSchedulerKeyErrorRateHigh},
	}
	if !sub.Matches(Message{Event: storage.EventSchedulerKeyErrorRateHigh}) {
		t.Fatal("explicit scheduler alert should match without an upstream channel")
	}
	if sub.Matches(Message{Event: storage.EventMonitorFailed}) {
		t.Fatal("global matching must not widen unrelated events")
	}
}
