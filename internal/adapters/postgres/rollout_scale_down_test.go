package postgres

import (
	"testing"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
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
		{"stop with slots", 2, 0, true, "replicated", true},
		{"empty stop", 0, 0, true, "replicated", false},
		{"ordinary deploy at zero", 1, 0, false, "replicated", false},
		{"stateful stop", 1, 0, true, "stateful", false},
	} {
		if got := removedSlotsAllowed(test.active, test.desired, test.scale, test.availability); got != test.want {
			t.Errorf("%s: got %v", test.name, got)
		}
	}
}

func TestScaleSlotsPreserveGapsOnlyAboveDesired(t *testing.T) {
	rows := func(slots ...int32) []sqlgen.ReadAssignmentReservationsRow {
		out := make([]sqlgen.ReadAssignmentReservationsRow, len(slots))
		for i, slot := range slots {
			out[i].Slot = slot
		}
		return out
	}
	if validScaleSlots(rows(1, 3, 4), 2) {
		t.Fatal("accepted a missing kept slot")
	}
	if validScaleSlots(nil, 0) || !validScaleSlots(rows(2, 4), 0) {
		t.Fatal("a stop requires at least one remaining slot and preserves outstanding gaps")
	}
	for _, test := range []struct {
		name  string
		slots []sqlgen.ReadAssignmentReservationsRow
		want  bool
	}{
		{"none", rows(), false},
		{"one to three", rows(1, 2, 3), true},
		{"gap after partial scale-down", rows(1, 3, 4), true},
		{"duplicate", rows(1, 3, 3), false},
		{"out of range", rows(1, maxInitialDockerReplicas+1), false},
		{"not starting at one", rows(2, 3), false},
	} {
		if got := validScaleSlots(test.slots, 1); got != test.want {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}
