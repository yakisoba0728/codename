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
