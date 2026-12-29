package releases

import (
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
)

func residue(revision Revision, ordinal uint64) RetainedInstance {
	instance := Instance(revision, ordinal)
	instance.Operation, instance.Candidate = work.ID{9}, true
	return instance
}

func withRetained(state *State, target byte, kept ...RetainedInstance) {
	placement := state.Placements[work.ID{10}]
	entry := placement.Targets[work.ID{target}]
	entry.Retained = kept
	placement.Targets[work.ID{target}] = entry
	state.Placements[work.ID{10}] = placement
}

func retainedOf(state State, target byte) []RetainedInstance {
	return state.Placements[work.ID{10}].Targets[work.ID{target}].Retained
}

// A rollout retires what an earlier failed run left on the target before the
// target's Prepare, in the band that decodes back to that Prepare.
func TestRetainedCandidateIsReclaimedBeforePrepare(t *testing.T) {
	base, stray, next := revision(1), revision(3), revision(2)
	state := servedState(t, base, 20)
	withRetained(&state, 20, residue(stray, 0))
	start(t, &state, dockerPlan(2, next, 20))
	if !state.Reclaiming() {
		t.Fatal("the reclaim was not seen ahead of its command")
	}
	reclaim := step(t, &state, Prepare, Succeeded)
	logical, index, ok := work.ParseDockerReclaimStep(reclaim.Token.Sequence - 1)
	if !reclaim.Reclaim || !reclaim.Discard || reclaim.Retiring != stray || reclaim.ReclaimOrdinal != 0 || !ok || logical != 0 || index != 0 {
		t.Fatalf("reclaim command: %+v", reclaim)
	}
	if reclaim.Desired != next || reclaim.Ordinal != 0 {
		t.Fatalf("the reclaim does not carry its target's approval: %+v", reclaim)
	}
	if kept := retainedOf(state, 20); len(kept) != 0 {
		t.Fatalf("a retired instance stays retained: %+v", kept)
	}
	prepare := step(t, &state, Prepare, Succeeded)
	if prepare.Reclaim || prepare.Discard || prepare.Token.Sequence != 1 || prepare.Retiring.ID != (work.ID{}) {
		t.Fatalf("prepare after the reclaim: %+v", prepare)
	}
	if state.Reclaiming() {
		t.Fatal("a reclaim is still pending")
	}
	step(t, &state, Verify, Succeeded)
	step(t, &state, Shift, Succeeded)
	step(t, &state, Drain, Succeeded)
	if state.Run.Status != Successful {
		t.Fatalf("rollout after a reclaim: %+v", state.Run)
	}
}

func TestReclaimIsPerTargetAndKeepsTheStepNumbers(t *testing.T) {
	base, stray, next := revision(1), revision(3), revision(2)
	state := servedState(t, base, 20, 21)
	withRetained(&state, 21, residue(stray, 4))
	start(t, &state, dockerPlan(2, next, 20, 21))
	complete(t, &state)
	reclaim := step(t, &state, Prepare, Succeeded)
	logical, _, _ := work.ParseDockerReclaimStep(reclaim.Token.Sequence - 1)
	if reclaim.Token.Target.TargetID != (work.ID{21}) || logical != 4 || reclaim.ReclaimOrdinal != 4 {
		t.Fatalf("second target reclaim: %+v", reclaim)
	}
	if prepare := step(t, &state, Prepare, Succeeded); prepare.Token.Sequence != 5 {
		t.Fatalf("prepare keeps the approved step: %+v", prepare)
	}
}

// A rollout takes DockerReclaimPerTarget instances; the next one takes the rest.
func TestReclaimIsBoundedPerTarget(t *testing.T) {
	base, next := revision(1), revision(2)
	state := servedState(t, base, 20)
	var kept []RetainedInstance
	for ordinal := range work.DockerReclaimPerTarget + 1 {
		kept = append(kept, residue(revision(byte(10+ordinal)), 0))
	}
	withRetained(&state, 20, slices.Clone(kept)...)
	start(t, &state, dockerPlan(2, next, 20))
	for i := range work.DockerReclaimPerTarget {
		reclaim := step(t, &state, Prepare, Succeeded)
		if _, index, _ := work.ParseDockerReclaimStep(reclaim.Token.Sequence - 1); !reclaim.Reclaim || index != i {
			t.Fatalf("reclaim %d: %+v", i, reclaim)
		}
	}
	if prepare := step(t, &state, Prepare, Succeeded); prepare.Reclaim {
		t.Fatalf("a fifth reclaim: %+v", prepare)
	}
	left := retainedOf(state, 20)
	if len(left) != 2 || left[0].Revision != kept[work.DockerReclaimPerTarget].Revision || left[1].Revision != next {
		t.Fatalf("instances left for the next rollout: %+v", left)
	}
}

// A reclaim that fails or that the signer refuses keeps the instance retained
// and the rollout goes on to Prepare.
func TestUnsettledReclaimKeepsTheInstanceAndPrepares(t *testing.T) {
	base, stray, other, next := revision(1), revision(3), revision(4), revision(2)
	for name, settle := range map[string]func(*testing.T, *State, Command){
		"failed": func(t *testing.T, state *State, reclaim Command) {
			if err := state.Record(Result{Token: reclaim.Token, Effect: Failed, ObservedAt: time.Now(), Completed: true}); err != nil {
				t.Fatal(err)
			}
		},
		"refused": func(t *testing.T, state *State, reclaim Command) {
			if err := state.SkipReclaim(reclaim.Token); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			state := servedState(t, base, 20)
			withRetained(&state, 20, residue(stray, 0), residue(other, 0))
			start(t, &state, dockerPlan(2, next, 20))
			first, _, _ := state.Next(state.Run.Plan.OperationID)
			settle(t, &state, first)
			second, _, _ := state.Next(state.Run.Plan.OperationID)
			if !second.Reclaim || second.Retiring != other {
				t.Fatalf("the instance already tried comes up again: %+v", second)
			}
			settle(t, &state, second)
			if prepare, _, _ := state.Next(state.Run.Plan.OperationID); prepare.Reclaim || prepare.Token.Phase != Prepare {
				t.Fatalf("prepare after the reclaims: %+v", prepare)
			}
			if kept := retainedOf(state, 20); len(kept) != 2 || !state.ProtectsDigest(stray.Digest) || !state.ProtectsDigest(other.Digest) {
				t.Fatalf("the instances are no longer protected: %+v", kept)
			}
		})
	}
}

func TestUnknownReclaimHoldsTheRollout(t *testing.T) {
	base, stray, next := revision(1), revision(3), revision(2)
	state := servedState(t, base, 20)
	withRetained(&state, 20, residue(stray, 0))
	start(t, &state, dockerPlan(2, next, 20))
	reclaim := step(t, &state, Prepare, Unknown)
	if state.Run.Status != EffectUnknown || len(retainedOf(state, 20)) != 1 || len(state.Run.Reclaimed) != 0 {
		t.Fatalf("unknown reclaim: %+v", state.Run)
	}
	if again, pending, _ := state.Next(state.Run.Plan.OperationID); pending || again.Token == reclaim.Token {
		t.Fatalf("an unknown reclaim moves on: %+v", again)
	}
	if err := state.Record(Result{Token: reclaim.Token, Effect: Succeeded, ObservedAt: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	if len(retainedOf(state, 20)) != 0 || state.Run.Status != Pending {
		t.Fatalf("a later observation settles the reclaim: %+v", state.Run)
	}
}

// Only a failed candidate no instance serves is reclaimed. The instance an
// exclusive Prepare stopped was routed before, an element with no restart
// ordinal names no Docker instance, and the serving instance is never retired.
func TestOnlyFailedCandidatesAreReclaimed(t *testing.T) {
	base, other, next := revision(1), revision(3), revision(2)
	state := servedState(t, base, 20)
	previous := Instance(other, 0)
	previous.Operation = work.ID{9}
	oldFormat := RetainedInstance{Revision: revision(5), Operation: work.ID{9}, Candidate: true}
	serving := residue(base, 0)
	own := residue(revision(6), 0)
	own.Operation = work.ID{2}
	unnamed := residue(revision(7), 0)
	unnamed.Operation = work.ID{}
	withRetained(&state, 20, previous, oldFormat, serving, own, unnamed)
	start(t, &state, dockerPlan(2, next, 20))
	if state.Reclaiming() {
		t.Fatalf("a reclaim for %+v", retainedOf(state, 20))
	}
	if prepare := step(t, &state, Prepare, Succeeded); prepare.Reclaim {
		t.Fatalf("reclaim command: %+v", prepare)
	}
}

// Two instances of one revision are told apart by their ordinal.
func TestReclaimRetiresOnlyItsOrdinal(t *testing.T) {
	base, stray, next := revision(1), revision(3), revision(2)
	state := servedState(t, base, 20)
	withRetained(&state, 20, residue(stray, 7), residue(stray, 8))
	start(t, &state, dockerPlan(2, next, 20))
	first, _, _ := state.Next(state.Run.Plan.OperationID)
	if first.ReclaimOrdinal != 7 {
		t.Fatalf("reclaim order: %+v", first)
	}
	if err := state.Record(Result{Token: first.Token, Effect: Succeeded, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	kept := retainedOf(state, 20)
	if len(kept) != 1 || !kept[0].Is(work.RuntimeDocker, stray, 8) {
		t.Fatalf("the other ordinal was settled with it: %+v", kept)
	}
	if second, _, _ := state.Next(state.Run.Plan.OperationID); second.ReclaimOrdinal != 8 {
		t.Fatalf("the other ordinal is next: %+v", second)
	}
}

// A Kubernetes target keeps one instance per revision and retires it in the
// same band, unless the selector holds the revision.
func TestKubernetesResidueIsReclaimedByRevision(t *testing.T) {
	base, stray, next := revision(1), revision(3), revision(2)
	state := servedCluster(t, base)
	placement := state.Placements[work.ID{11}]
	entry := placement.Targets[work.ID{22}]
	entry.Retained = []RetainedInstance{residue(stray, 0), residue(base, 0)}
	placement.Targets[work.ID{22}] = entry
	state.Placements[work.ID{11}] = placement
	start(t, &state, kubernetesPlan(2, next))
	reclaim := step(t, &state, Prepare, Succeeded)
	if !reclaim.Reclaim || reclaim.Retiring != stray || reclaim.Token.Target.Kind != work.RuntimeKubernetes {
		t.Fatalf("kubernetes reclaim: %+v", reclaim)
	}
	if prepare := step(t, &state, Prepare, Succeeded); prepare.Reclaim {
		t.Fatalf("the selected revision was reclaimed: %+v", prepare)
	}
	if kept := state.Placements[work.ID{11}].Targets[work.ID{22}].Retained; len(kept) != 2 || kept[0].Revision != base {
		t.Fatalf("kubernetes residue: %+v", kept)
	}
}
