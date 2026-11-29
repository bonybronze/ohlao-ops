package api

import (
	"testing"

	"github.com/bejix/upstream-ops/backend/config"
)

func TestApplyAdaptiveDispatchPatch(t *testing.T) {
	mode := "priority"
	profile := "performance"
	enabled := false
	autoPause := false
	emergencyAuto := true
	groupIDs := []int64{10, 20, 10, -1}
	got, err := applyAdaptiveDispatchPatch(config.AdaptiveDispatchConfig{}, ohlaoAdaptiveDispatchPatch{
		Enabled:         &enabled,
		Mode:            &mode,
		PriorityProfile: &profile,
		EnabledGroupIDs: &groupIDs,
		AutoPause:       &autoPause,
		EmergencyAuto:   &emergencyAuto,
	})
	if err != nil {
		t.Fatalf("apply patch: %v", err)
	}
	if got.Enabled || got.Mode != "priority" || got.PriorityProfile != "performance" || got.AutoPause || !got.EmergencyAuto {
		t.Fatalf("unexpected config: %#v", got)
	}
	if len(got.EnabledGroupIDs) != 2 || got.EnabledGroupIDs[0] != 10 || got.EnabledGroupIDs[1] != 20 {
		t.Fatalf("expected deduplicated positive group IDs, got %#v", got.EnabledGroupIDs)
	}
	if got.MinRequests1m != 10 || got.OpenPriority != 999 {
		t.Fatalf("defaults were not preserved: %#v", got)
	}
}

func TestApplyAdaptiveDispatchPatchRejectsInvalidOrShadowMode(t *testing.T) {
	for _, bad := range []string{"unsafe", "shadow"} {
		mode := bad
		if _, err := applyAdaptiveDispatchPatch(config.AdaptiveDispatchConfig{}, ohlaoAdaptiveDispatchPatch{Mode: &mode}); err == nil {
			t.Fatalf("expected invalid mode error for %q", bad)
		}
	}
}

func TestApplyAdaptiveDispatchPatchAppliesPresets(t *testing.T) {
	aggressive := "aggressive"
	got, err := applyAdaptiveDispatchPatch(config.AdaptiveDispatchConfig{}, ohlaoAdaptiveDispatchPatch{Preset: &aggressive})
	if err != nil {
		t.Fatalf("apply aggressive preset: %v", err)
	}
	if got.Preset != "aggressive" || got.ConfirmationSeconds != 30 || got.CooldownSeconds != 180 || got.MinAvailablePerGroup != 1 {
		t.Fatalf("unexpected aggressive preset values: %#v", got)
	}

	conservative := "conservative"
	got, err = applyAdaptiveDispatchPatch(got, ohlaoAdaptiveDispatchPatch{Preset: &conservative})
	if err != nil {
		t.Fatalf("apply conservative preset: %v", err)
	}
	if got.Preset != "conservative" || got.ConfirmationSeconds != 180 || got.CooldownSeconds != 600 || got.MinAvailablePerGroup != 3 {
		t.Fatalf("unexpected conservative preset values: %#v", got)
	}
}

func TestApplyAdaptiveDispatchPatchUpdatesCapacityAndPriorityGuards(t *testing.T) {
	minimum := 3
	queueGuard := false
	queueThreshold := int64(200)
	cooldown := 1800
	observe := int64(250)
	degraded := int64(500)
	open := int64(900)

	got, err := applyAdaptiveDispatchPatch(config.AdaptiveDispatchConfig{}, ohlaoAdaptiveDispatchPatch{
		MinAvailablePerGroup: &minimum,
		QueueGuardEnabled:    &queueGuard,
		QueueDepthThreshold:  &queueThreshold,
		CooldownSeconds:      &cooldown,
		ObservePriority:      &observe,
		DegradedPriority:     &degraded,
		OpenPriority:         &open,
	})
	if err != nil {
		t.Fatalf("apply guard patch: %v", err)
	}
	if got.Preset != "custom" {
		t.Fatalf("expected preset=custom when thresholds overridden, got %q", got.Preset)
	}
	if got.MinAvailablePerGroup != minimum || got.QueueGuardEnabled || got.QueueDepthThreshold != queueThreshold {
		t.Fatalf("capacity guards were not updated: %#v", got)
	}
	if got.CooldownSeconds != cooldown || got.ObservePriority != observe || got.DegradedPriority != degraded || got.OpenPriority != open {
		t.Fatalf("priority guards were not updated: %#v", got)
	}
}

func TestApplyAdaptiveDispatchPatchRejectsReversedPriorityBands(t *testing.T) {
	observe := int64(700)
	degraded := int64(500)
	if _, err := applyAdaptiveDispatchPatch(config.AdaptiveDispatchConfig{}, ohlaoAdaptiveDispatchPatch{
		ObservePriority:  &observe,
		DegradedPriority: &degraded,
	}); err == nil {
		t.Fatal("expected reversed priority bands to be rejected")
	}
}
