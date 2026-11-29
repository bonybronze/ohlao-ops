package api

import "testing"

func TestLegacyGuardUnknownBaselineCannotEnableAccount(t *testing.T) {
	key := ohlaoRateGuardGroupKey{AccountID: 99, GroupID: 1}
	known := rateGuardFixtureState(99, 1, 0.02)
	states := map[ohlaoRateGuardGroupKey]*ohlaoRateGuardGroupState{key: known}
	accounts := []ohlaoAccountKeyBaseline{{ID: 99, GroupRates: []ohlaoSchedulerGroupRate{{ID: 1}, {ID: 2}}}}
	got := reconciledOHLaoRateGuardLegacyStates(states, accounts, nil)
	missing := got[ohlaoRateGuardGroupKey{AccountID: 99, GroupID: 2}]
	if missing == nil || missing.Unknown != 1 || legacyOHLaoRateGuardAccountFullyObserved([]*ohlaoRateGuardGroupState{got[key], missing}) {
		t.Fatal("unmatched baseline relation must block legacy global recovery")
	}
	if got := reconciledOHLaoRateGuardLegacyStates(states, accounts, map[int64]bool{99: true}); len(got) != 0 {
		t.Fatal("failed/deferred account must not enter legacy recovery")
	}
	if len(states) != 1 || states[key] != known {
		t.Fatal("baseline reconciliation mutated scan")
	}
}
