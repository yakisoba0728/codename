package postgres

import (
	"strings"
	"testing"
)

func TestRemovedSlotsAllowedOnlyForReplicatedScale(t *testing.T) {
	for _, test := range []struct {
		name            string
		active, desired int
		scale           bool
		availability    string
		want            bool
	}{
		{"exact", 3, 3, false, "replicated", true},
		{"scale down", 3, 1, true, "replicated", true},
		{"deploy never retires extra slots", 3, 1, false, "replicated", false},
		{"stateful is never scaled down", 3, 1, true, "stateful", false},
		{"missing slots stay a planning error", 1, 3, true, "replicated", false},
	} {
		if got := removedSlotsAllowed(test.active, test.desired, test.scale, test.availability); got != test.want {
			t.Errorf("%s: got %v", test.name, got)
		}
	}
}

// A removed slot owns the step after the kept slots' steps, in slot order, so
// the width of the rollout counts the active slots above the replica count.
func TestRolloutWidthCountsRemovedSlots(t *testing.T) {
	if !strings.Contains(rolloutPlacementWidth, "max(removable.slot)") || !strings.Contains(rolloutPlacementWidth, "4 * p.desired_replicas") {
		t.Fatalf("the rollout width ignores removed slots: %s", rolloutPlacementWidth)
	}
}
