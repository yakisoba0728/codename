package releases

import (
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

func dockerStop(initial Plan) Plan {
	stop := scaleDownPlan(initial, len(initial.Deployments[0].Targets))
	stop.Stop, stop.Resume = true, false
	return stop
}

func resumeAfter(initial Plan, number byte, ordinal uint64) Plan {
	resume := clonePlan(initial)
	resume.OperationID, resume.Generation, resume.Fence = work.ID{number}, work.Generation(number), work.ResourceFence(number)
	resume.Resume, resume.Deployments[0].RestartOrdinal = true, ordinal
	for i := range resume.Deployments[0].Targets {
		resume.Deployments[0].Targets[i].ResourceID[1]++
	}
	return resume
}

func TestStopRequiresEveryRetirementAndPreservesHealthyHistory(t *testing.T) {
	state, initial := servingDockerState(t, revision(2))
	id := initial.Deployments[0].PlacementID
	p := state.Placements[id]
	p.PreviousHealthy = revision(1)
	state.Placements[id] = p
	stop := dockerStop(initial)
	start(t, &state, stop)
	first := step(t, &state, Drain, Unknown)
	if !first.InitialDrain || !first.Remove || first.Retiring != revision(2) || first.Token.Sequence != 1 ||
		state.Run.Status != EffectUnknown || state.Run.Applied() || len(state.Placements[id].Targets) != 3 {
		t.Fatal("unknown retirement must hold all slots")
	}
	if err := state.Start(resumeAfter(initial, 3, 1)); !errors.Is(err, errcode.RES002) {
		t.Fatalf("resume during an uncertain retirement: %v", err)
	}
	result := Result{Token: first.Token, Effect: Succeeded, ObservedAt: state.Run.UncertainAt.Add(time.Second)}
	for range 2 {
		if err := state.Record(result); err != nil {
			t.Fatal(err)
		}
	}
	if !state.Run.Applied() || len(state.Placements[id].Targets) != 2 {
		t.Fatal("the late receipt must retire exactly one slot")
	}
	remaining := clonePlan(stop)
	remaining.Deployments[0].Targets = remaining.Deployments[0].Targets[1:]
	if err := state.Start(remaining); !errors.Is(err, errcode.WORK001) {
		t.Fatalf("accepted renumbered replay: %v", err)
	}
	remaining.Deployments[0].Targets[0].RemovalGap = 1
	start(t, &state, remaining)
	for slot := 2; slot <= 3; slot++ {
		cmd := step(t, &state, Drain, Succeeded)
		if cmd.InitialDrain || !cmd.Remove || cmd.Token.Sequence != work.StepNumber(slot) || cmd.Retiring != revision(2) {
			t.Fatalf("unexpected removal at slot %d: %+v", slot, cmd)
		}
	}
	p = state.Placements[id]
	if len(p.Targets) != 0 || p.LastHealthy != revision(2) || p.PreviousHealthy != revision(1) ||
		state.Run.Status != Successful || state.Run.Shifted != 0 || !state.Run.Applied() {
		t.Fatalf("bad stop projection: %+v", p)
	}
	requireHealthyResume(t, state, initial)
}

func requireHealthyResume(t *testing.T, state State, initial Plan) {
	t.Helper()
	id := initial.Deployments[0].PlacementID
	resume := resumeAfter(initial, 3, 7)
	start(t, &state, resume)
	for range 3 {
		cmd := complete(t, &state)
		if cmd.Remove || cmd.Restart || cmd.Ordinal != 7 || cmd.Desired != revision(2) || cmd.Previous != (Revision{}) {
			t.Fatalf("bad resumed instance: %+v", cmd)
		}
	}
	p := state.Placements[id]
	if state.Run.Status != Successful || len(p.Targets) != 3 || p.LastHealthy != revision(2) || p.PreviousHealthy != revision(1) {
		t.Fatalf("resuming overwrote rollback history: %+v", p)
	}
}

func TestStopPartialFailureAndCancellationRetryTheOriginalSlots(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		state, initial := servingDockerState(t, revision(1))
		stop := dockerStop(initial)
		start(t, &state, stop)
		step(t, &state, Drain, Succeeded)
		step(t, &state, Drain, Succeeded)
		if cancel {
			if err := state.StopSettled(stop.OperationID, false); err != nil {
				t.Fatal(err)
			}
		} else {
			step(t, &state, Drain, Failed)
		}
		if state.Run.Status != PartiallyApplied || !state.Run.Applied() || len(state.Placements[work.ID{10}].Targets) != 1 {
			t.Fatal("two confirmed retirements must be reported as partial")
		}
		if err := state.Start(resumeAfter(initial, 3, 1)); err == nil {
			t.Fatal("premature resume")
		}
		retry := dockerStop(initial)
		retry.OperationID, retry.Generation, retry.Fence = work.ID{3}, 3, 3
		retry.Deployments[0].Targets = retry.Deployments[0].Targets[2:]
		retry.Deployments[0].Targets[0].RemovalGap = 2
		start(t, &state, retry)
		cmd := step(t, &state, Drain, Succeeded)
		if !cmd.InitialDrain || cmd.Token.Sequence != 3 || cmd.Token.Target.TargetID != (work.ID{22}) || state.Run.Status != Successful {
			t.Fatalf("gap lost during retry: %+v", cmd)
		}
	}
}

func TestResumeRetryPreservesServingOrdinalsAndCanStopAgain(t *testing.T) {
	state, initial := servingDockerState(t, revision(1))
	start(t, &state, dockerStop(initial))
	for range 3 {
		step(t, &state, Drain, Succeeded)
	}
	resume := resumeAfter(initial, 3, 8)
	start(t, &state, resume)
	complete(t, &state)
	step(t, &state, Prepare, Failed)
	if state.Run.Status != PartiallyApplied {
		t.Fatal("missing partial resume")
	}
	if err := state.Start(resumeAfter(initial, 4, 8)); err == nil {
		t.Fatal("reused a failed ordinal")
	}
	retry := resumeAfter(initial, 4, 9)
	start(t, &state, retry)
	for _, expected := range []uint64{8, 9, 9} {
		if cmd := complete(t, &state); cmd.Ordinal != expected {
			t.Fatalf("changed serving ordinal: %+v", cmd)
		}
	}
	next := dockerStop(retry)
	next.OperationID, next.Generation, next.Fence = work.ID{5}, 5, 5
	next.Deployments[0].RestartOrdinal = 0
	start(t, &state, next)
	for _, expected := range []uint64{8, 9, 9} {
		if cmd := step(t, &state, Drain, Succeeded); cmd.PreviousOrdinal != expected {
			t.Fatalf("wrong ordinal retired: %+v", cmd)
		}
	}
}

func TestStopAndResumeRejectUnsafeShapes(t *testing.T) {
	state, initial := servingDockerState(t, revision(1))
	for name, change := range map[string]func(*Plan){
		"kept":           func(p *Plan) { p.Deployments[0].Targets[0].Removed = false },
		"restart":        func(p *Plan) { p.Restart = true },
		"rollback":       func(p *Plan) { p.Rollback = true },
		"resume":         func(p *Plan) { p.Resume = true },
		"wrong revision": func(p *Plan) { p.Deployments[0].Revision = revision(2) },
		"exclusive":      func(p *Plan) { p.Deployments[0].Targets[0].Exclusive = true },
		"omitted slot":   func(p *Plan) { p.Deployments[0].Targets = p.Deployments[0].Targets[1:] },
		"connector":      func(p *Plan) { p.Deployments[0].Targets[0].Ref.Kind = work.RuntimeKubernetes },
	} {
		stop := dockerStop(initial)
		change(&stop)
		if err := state.Start(stop); err == nil {
			t.Fatalf("accepted %s stop", name)
		}
	}
	if err := state.Start(resumeAfter(initial, 2, 1)); err == nil {
		t.Fatal("resume before a stop")
	}
	start(t, &state, dockerStop(initial))
	for range 3 {
		step(t, &state, Drain, Succeeded)
	}
	for name, change := range map[string]func(*Plan){
		"zero ordinal": func(p *Plan) { p.Deployments[0].RestartOrdinal = 0 },
		"wrong image":  func(p *Plan) { p.Deployments[0].Revision.Digest = work.Digest{2} },
		"connector":    func(p *Plan) { p.Deployments[0].Targets = []Target{target(work.RuntimeKubernetes, 20)} },
		"restart":      func(p *Plan) { p.Restart = true },
		"retired":      func(p *Plan) { p.Deployments[0].Targets[0].Removed = true },
	} {
		resume := resumeAfter(initial, 3, 1)
		change(&resume)
		if err := state.Start(resume); err == nil {
			t.Fatalf("accepted %s resume", name)
		}
	}
}
