package api

import (
	"reflect"
	"testing"
)

func TestLegacyRateGuardRotationPreservesFairness(t *testing.T) {
	ids := []int64{2, 99, 5916}
	for _, tc := range []struct {
		after int64
		want  []int64
	}{
		{0, []int64{2, 99, 5916}},
		{2, []int64{99, 5916, 2}},
		{100, []int64{5916, 2, 99}},
		{5916, []int64{2, 99, 5916}},
		{999999, []int64{2, 99, 5916}},
	} {
		if got := rotateOHLaoLegacyRateGuardAccountIDs(ids, tc.after); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("after %d got %v want %v", tc.after, got, tc.want)
		}
	}
	if len(rotateOHLaoLegacyRateGuardAccountIDs(nil, 1)) != 0 {
		t.Fatal("empty candidates should stay empty")
	}
	if !reflect.DeepEqual(ids, []int64{2, 99, 5916}) {
		t.Fatal("rotation mutated shared sorted inventory")
	}
}

func TestLegacyRateGuardCandidateRequiresCompleteObservation(t *testing.T) {
	known := &ohlaoRateGuardGroupState{Observed: []ohlaoRateMonitorItem{{}}}
	unknown := &ohlaoRateGuardGroupState{Observed: []ohlaoRateMonitorItem{{}}, Unknown: 1}
	for _, states := range [][]*ohlaoRateGuardGroupState{nil, {nil}, {{}}, {known, unknown}} {
		if legacyOHLaoRateGuardAccountFullyObserved(states) {
			t.Fatalf("unsafe migration of unknown account: %+v", states)
		}
	}
	if !legacyOHLaoRateGuardAccountFullyObserved([]*ohlaoRateGuardGroupState{known, known}) {
		t.Fatal("fully observed account should enter migration queue")
	}
}
