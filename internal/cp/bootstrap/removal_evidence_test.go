package bootstrap

import (
	"net/netip"
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

func removalStep(f discardFixture) postgres.ManagedStepEvidence {
	step := f.step
	step.Action, step.Slot, step.Replicas = "planAppScale", 2, 1
	return step
}

// A scale-down Drain retires the slot the placement serves, so it must never be
// handled as the discard of a failed candidate: that path needs no current
// authority.
func TestRemovedSlotDrainIsNeverADiscard(t *testing.T) {
	f := newDiscardFixture(t)
	step := removalStep(f)
	if !step.RemovedSlot() || discardTarget(step) || stepSignable(step) {
		t.Fatalf("removed slot: removed %t, discard %t, signable %t", step.RemovedSlot(), discardTarget(step), stepSignable(step))
	}
	step.CurrentAuthority = true
	if !stepSignable(step) {
		t.Fatal("a removal with its current authority must stay signable")
	}
	for name, mutate := range map[string]func(*postgres.ManagedStepEvidence){
		"kept slot":       func(e *postgres.ManagedStepEvidence) { e.Slot = 1 },
		"deployment":      func(e *postgres.ManagedStepEvidence) { e.Action = "planAppDeploy" },
		"not a drain":     func(e *postgres.ManagedStepEvidence) { e.Stage = postgres.StagePrepare },
		"no replica data": func(e *postgres.ManagedStepEvidence) { e.Replicas = 0 },
	} {
		other := removalStep(f)
		mutate(&other)
		if other.RemovedSlot() {
			t.Errorf("%s is treated as a removed slot", name)
		}
	}
}

func TestStopDrainRequiresAnExplicitRouteFreeApproval(t *testing.T) {
	step := removalStep(newDiscardFixture(t))
	step.Stop, step.Slot, step.Replicas = true, 1, 0
	if !step.RemovedSlot() || discardTarget(step) || stepSignable(step) {
		t.Fatal("a stop must require current authority, even for slot one")
	}
	step.CurrentAuthority = true
	if !stepSignable(step) {
		t.Fatal("the reviewed stop is not signable")
	}
	for name, mutate := range map[string]func(*postgres.ManagedStepEvidence){
		"missing count":       func(e *postgres.ManagedStepEvidence) { e.Stop = false },
		"missing slot":        func(e *postgres.ManagedStepEvidence) { e.Slot = 0 },
		"invalid slot":        func(e *postgres.ManagedStepEvidence) { e.Slot = 33 },
		"route":               func(e *postgres.ManagedStepEvidence) { e.Routes = 1 },
		"shift":               func(e *postgres.ManagedStepEvidence) { e.HasShift = true },
		"reclaim":             func(e *postgres.ManagedStepEvidence) { e.Reclaim = true },
		"credential delivery": func(e *postgres.ManagedStepEvidence) { e.PullDelivery = true },
		"restart":             func(e *postgres.ManagedStepEvidence) { e.Action = "planAppRestart" },
		"prepare":             func(e *postgres.ManagedStepEvidence) { e.Stage = postgres.StagePrepare },
	} {
		other := step
		mutate(&other)
		if other.RemovedSlot() {
			t.Errorf("%s authorized a stop", name)
		}
	}
}

func TestRemovalNeedsTheRouteToDropTheSlot(t *testing.T) {
	f := newDiscardFixture(t)
	step := removalStep(f)
	removedTarget, keptTarget := step.Target, restartEvidenceID(0x60)
	other := runtime.RouteWorkBackend{Server: restartEvidenceID(0x31), Address: netip.MustParseAddrPort("10.0.0.9:31000"),
		Revision: step.Revision, Placement: step.Placement, Target: keptTarget}
	kept := f.route(t, other)
	names := f.route(t, other, f.backend(step.Revision, removedTarget))
	unbound := f.route(t, f.backend(work.ID{}, work.ID{}))
	for _, tc := range []struct {
		name   string
		routes postgres.DiscardRouteRecord
		want   bool
	}{
		{"route without the slot", postgres.DiscardRouteRecord{Server: f.server, Signed: [][]byte{kept}, Served: [][]byte{kept}}, true},
		{"served route still names the slot", postgres.DiscardRouteRecord{Server: f.server, Signed: [][]byte{kept}, Served: [][]byte{names}}, false},
		{"signed route names the slot", postgres.DiscardRouteRecord{Server: f.server, Signed: [][]byte{names}, Served: [][]byte{kept}}, false},
		{"unbound backend on the slot's host", postgres.DiscardRouteRecord{Server: f.server, Served: [][]byte{unbound}}, false},
		{"route work still open", postgres.DiscardRouteRecord{Server: f.server, Pending: true, Served: [][]byte{kept}}, false},
		{"no completed route work", postgres.DiscardRouteRecord{Server: f.server, Signed: [][]byte{kept}}, false},
		{"unknown host", postgres.DiscardRouteRecord{Served: [][]byte{kept}}, false},
	} {
		if got := routesClearOfRemovedSlot(tc.routes, step); got != tc.want {
			t.Errorf("%s: clear %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestEmptyRouteSetSignsOnlyWithoutLiveRoutes(t *testing.T) {
	for _, tc := range []struct {
		name           string
		approved, live int
		want           bool
	}{
		{"no route at approval or now", 0, 0, true},
		{"route attached after approval", 0, 1, false},
		{"several routes attached after approval", 0, 3, false},
		{"approved routes are not an empty set", 1, 0, false},
	} {
		if got := emptyRouteSetSigns(tc.approved, tc.live); got != tc.want {
			t.Errorf("%s: signs %t, want %t", tc.name, got, tc.want)
		}
	}
}
