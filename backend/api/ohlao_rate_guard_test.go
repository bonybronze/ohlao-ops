package api

import (
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
)

func TestBuildOHLaoRateGuardStatesScopesByGroup(t *testing.T) {
	upstream := 0.15
	invertedMargin := -0.05
	safeMargin := 0.02
	items := []ohlaoRateMonitorItem{
		{
			ChannelID:             1,
			ChannelMonitorEnabled: true,
			AccountID:             10,
			AccountName:           "pro",
			LocalGroupID:          101,
			LocalGroup:            "pro",
			Matched:               true,
			UpstreamRatio:         &upstream,
			Margin:                &invertedMargin,
		},
		{
			ChannelID:             2,
			ChannelMonitorEnabled: true,
			AccountID:             10,
			AccountName:           "pro",
			LocalGroupID:          102,
			LocalGroup:            "vip",
			Matched:               false,
		},
		{
			ChannelID:             1,
			ChannelMonitorEnabled: true,
			AccountID:             11,
			LocalGroupID:          201,
			Matched:               true,
			UpstreamRatio:         &upstream,
			Margin:                &safeMargin,
		},
		{
			ChannelID:             3,
			ChannelMonitorEnabled: false,
			AccountID:             12,
			LocalGroupID:          301,
			Matched:               true,
			UpstreamRatio:         &upstream,
			Margin:                &invertedMargin,
		},
	}

	states := buildOHLaoRateGuardStates(items)
	if len(states) != 3 {
		t.Fatalf("states = %d, want 3", len(states))
	}
	if got := states[ohlaoRateGuardGroupKey{AccountID: 10, GroupID: 101}]; got == nil || len(got.Observed) != 1 || len(got.Inverted) != 1 || got.Unknown != 0 {
		t.Fatalf("account 10/pro state = %+v", got)
	}
	if got := states[ohlaoRateGuardGroupKey{AccountID: 10, GroupID: 102}]; got == nil || len(got.Observed) != 0 || got.Unknown != 1 {
		t.Fatalf("account 10/vip state = %+v", got)
	}
	if got := states[ohlaoRateGuardGroupKey{AccountID: 11, GroupID: 201}]; got == nil || len(got.Observed) != 1 || len(got.Inverted) != 0 {
		t.Fatalf("account 11 state = %+v", got)
	}
}

func TestRateGuardExemptionSuppressesInversion(t *testing.T) {
	upstream := 0.15
	margin := -0.05
	item := ohlaoRateMonitorItem{
		ChannelID:             1,
		ChannelMonitorEnabled: true,
		AccountID:             10,
		LocalGroupID:          101,
		Matched:               true,
		RateGuardExempt:       true,
		UpstreamRatio:         &upstream,
		Margin:                &margin,
	}
	if isActiveRateMonitorInversion(item) {
		t.Fatal("an exempt account must not be an active inversion")
	}
	if states := buildOHLaoRateGuardStates([]ohlaoRateMonitorItem{item}); len(states) != 0 {
		t.Fatalf("exempt account should not enter guard states: %+v", states)
	}
}

func TestFilterOHLaoRateGuardExemptItems(t *testing.T) {
	items := []ohlaoRateMonitorItem{
		{AccountID: 10, AccountName: "image-account"},
		{AccountID: 11, AccountName: "regular-account"},
	}
	filtered := filterOHLaoRateGuardExemptItems(items, map[int64]bool{10: true})
	if len(filtered) != 1 || filtered[0].AccountID != 11 {
		t.Fatalf("filtered items = %+v", filtered)
	}
	if unfiltered := filterOHLaoRateGuardExemptItems(items, nil); len(unfiltered) != len(items) {
		t.Fatalf("unfiltered items = %+v", unfiltered)
	}
}

func TestSelectOHLaoRateGuardExemptItems(t *testing.T) {
	items := []ohlaoRateMonitorItem{
		{AccountID: 10, AccountName: "image-account"},
		{AccountID: 11, AccountName: "regular-account"},
	}
	selected := selectOHLaoRateGuardExemptItems(items, map[int64]bool{10: true})
	if len(selected) != 1 || selected[0].AccountID != 10 {
		t.Fatalf("selected items = %+v", selected)
	}
	if selected := selectOHLaoRateGuardExemptItems(items, nil); len(selected) != 0 {
		t.Fatalf("selected without exemptions = %+v", selected)
	}
}

func TestDecideOHLaoRateGuardAction(t *testing.T) {
	const recoveryMargin = 0.01
	safeMargin := 0.02
	breakEvenMargin := 0.0
	lowMargin := 0.005
	thresholdMargin := recoveryMargin
	inversion := &ohlaoRateGuardGroupState{Inverted: []ohlaoRateMonitorItem{{}}}
	safe := &ohlaoRateGuardGroupState{Observed: []ohlaoRateMonitorItem{{Margin: &safeMargin}}}
	breakEven := &ohlaoRateGuardGroupState{Observed: []ohlaoRateMonitorItem{{Margin: &breakEvenMargin}}}
	belowThreshold := &ohlaoRateGuardGroupState{Observed: []ohlaoRateMonitorItem{{Margin: &lowMargin}}}
	atThreshold := &ohlaoRateGuardGroupState{Observed: []ohlaoRateMonitorItem{{Margin: &thresholdMargin}}}
	unknown := &ohlaoRateGuardGroupState{Unknown: 1}
	observedAndUnknown := &ohlaoRateGuardGroupState{
		Observed: []ohlaoRateMonitorItem{{}},
		Unknown:  1,
	}

	if got := decideOHLaoRateGuardAction(true, false, inversion, recoveryMargin); got != ohlaoRateGuardActionPause {
		t.Fatalf("inverted group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(false, true, safe, recoveryMargin); got != ohlaoRateGuardActionRecover {
		t.Fatalf("guard-owned safe group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(false, true, breakEven, recoveryMargin); got != ohlaoRateGuardActionNone {
		t.Fatalf("break-even group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(false, true, belowThreshold, recoveryMargin); got != ohlaoRateGuardActionNone {
		t.Fatalf("below-threshold group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(false, true, atThreshold, recoveryMargin); got != ohlaoRateGuardActionRecover {
		t.Fatalf("threshold group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(true, false, safe, recoveryMargin); got != ohlaoRateGuardActionNone {
		t.Fatalf("healthy assigned group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(false, false, safe, recoveryMargin); got != ohlaoRateGuardActionNone {
		t.Fatalf("manually removed group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(false, true, unknown, recoveryMargin); got != ohlaoRateGuardActionNone {
		t.Fatalf("unknown-only group action = %q", got)
	}
	if got := decideOHLaoRateGuardAction(false, true, observedAndUnknown, recoveryMargin); got != ohlaoRateGuardActionNone {
		t.Fatalf("partially unknown group action = %q", got)
	}
}

func TestBuildOHLaoRateGuardMessage(t *testing.T) {
	upstream := 0.15
	margin := -0.05
	transition := ohlaoRateGuardTransition{
		Action:      ohlaoRateGuardActionPause,
		AccountID:   10,
		AccountName: "pro",
		Item: ohlaoRateMonitorItem{
			ChannelID:     7,
			ChannelName:   "upstream",
			LocalGroupID:  101,
			LocalGroup:    "pro",
			LocalRatio:    0.1,
			UpstreamGroup: "pro-key",
			UpstreamRatio: &upstream,
			Margin:        &margin,
		},
	}
	msg := buildOHLaoRateGuardMessage(ohlaoRateGuardActionPause, 7, "upstream", []ohlaoRateGuardTransition{transition})
	if msg.Event != storage.EventRateGuardPaused || msg.ChannelID != 7 || msg.ModelName != "pro" {
		t.Fatalf("unexpected message: %+v", msg)
	}
	if msg.Subject == "" || msg.Body == "" {
		t.Fatalf("message should include subject and body: %+v", msg)
	}
}

func TestActiveRateMonitorInversionExcludesGuardPausedGroup(t *testing.T) {
	upstream := 0.12
	margin := -0.02
	item := ohlaoRateMonitorItem{
		ChannelMonitorEnabled: true,
		Schedulable:           true,
		Matched:               true,
		UpstreamRatio:         &upstream,
		Margin:                &margin,
	}
	if !isActiveRateMonitorInversion(item) {
		t.Fatal("active inverted item should be reported")
	}
	item.GuardPaused = true
	if isActiveRateMonitorInversion(item) {
		t.Fatal("guard-paused item should not be reported as enabled")
	}
}

func TestRateMonitorInversionIncludesManuallyPausedAccount(t *testing.T) {
	upstream := 0.12
	margin := -0.02
	item := ohlaoRateMonitorItem{
		ChannelMonitorEnabled: true,
		AccountStatus:         "active",
		Schedulable:           false,
		Matched:               true,
		UpstreamRatio:         &upstream,
		Margin:                &margin,
	}
	if !isActiveRateMonitorInversion(item) {
		t.Fatal("manual scheduling pause must not suppress an unresolved inversion alert")
	}
	item.AccountStatus = "inactive"
	if isActiveRateMonitorInversion(item) {
		t.Fatal("inactive account must not be reported as an active inversion")
	}
}

func TestRateMonitorInversionRequiresMoreThanOneCentMargin(t *testing.T) {
	upstream := 0.12
	margin := -0.01
	item := ohlaoRateMonitorItem{
		ChannelMonitorEnabled: true,
		AccountStatus:         "active",
		Matched:               true,
		UpstreamRatio:         &upstream,
		Margin:                &margin,
	}
	if isActiveRateMonitorInversion(item) {
		t.Fatal("a margin at the 0.01 boundary must not be treated as inverted")
	}
	margin = -0.010001
	if !isActiveRateMonitorInversion(item) {
		t.Fatal("a margin beyond the 0.01 boundary must be treated as inverted")
	}
}
