package releases

import (
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
)

func dockerPlan(number byte, revision Revision, targets ...byte) Plan {
	deployment := Deployment{PlacementID: work.ID{10}, Revision: revision}
	for _, id := range targets {
		deployment.Targets = append(deployment.Targets, target(work.RuntimeDocker, id))
	}
	return Plan{OperationID: work.ID{number}, Generation: work.Generation(number), Fence: work.ResourceFence(number),
		Deployments: []Deployment{deployment}}
}

func servedState(t *testing.T, base Revision, targets ...byte) State {
	t.Helper()
	var state State
	start(t, &state, dockerPlan(1, base, targets...))
	for range targets {
		complete(t, &state)
	}
	if state.Run.Status != Successful {
		t.Fatalf("기준 배포 실패: %+v", state.Run)
	}
	return state
}

// A candidate that fails its sustained readiness is retired by the same run in
// the target's Drain step. The run then ends without touching what served.
func TestFailedCandidateIsDiscardedBeforeTheRunEnds(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedState(t, base, 20)
	start(t, &state, dockerPlan(2, candidate, 20))
	step(t, &state, Prepare, Succeeded)
	verify := step(t, &state, Verify, Failed)
	if state.Run.Status != Pending || !state.Run.Discarding || !state.ProtectsDigest(candidate.Digest) {
		t.Fatalf("정리 전에 종결하거나 후보 보호를 잃음: %+v", state.Run)
	}
	discard := step(t, &state, Drain, Succeeded)
	if !discard.Discard || discard.Retiring != candidate || discard.Ordinal != 0 ||
		discard.Token.Sequence != verify.Token.Sequence+2 {
		t.Fatalf("정리 명령 불일치: %+v", discard)
	}
	run, placement := state.Run, state.Placements[work.ID{10}]
	target := placement.Targets[work.ID{20}]
	if run.Status != Unsuccessful || run.Progress[0].Phase != Verify || run.Progress[0].Effect != Failed {
		t.Fatalf("실패 단계 표시 또는 종결 불일치: %+v", run)
	}
	if placement.LastHealthy != base || target.Serving != base || keeps(target.Retained, candidate) {
		t.Fatalf("정리 뒤 배치 상태 불일치: %+v", placement)
	}
	if _, more, err := state.Next(run.Plan.OperationID); err != nil || more {
		t.Fatalf("종결 뒤 명령: %v %v", more, err)
	}
}

// Redeploying the serving instance only converges it, so its failure retires nothing.
func TestConvergedInstanceIsNeverDiscarded(t *testing.T) {
	base := revision(1)
	state := servedState(t, base, 20)
	start(t, &state, dockerPlan(2, base, 20))
	prepare := step(t, &state, Prepare, Succeeded)
	if prepare.Previous != base || prepare.Ordinal != prepare.PreviousOrdinal {
		t.Fatalf("수렴 후보 불일치: %+v", prepare)
	}
	step(t, &state, Verify, Failed)
	if state.Run.Status != Unsuccessful || state.Run.Discarding {
		t.Fatalf("서빙 인스턴스 정리 시도: %+v", state.Run)
	}
	if state.Placements[work.ID{10}].Targets[work.ID{20}].Serving != base {
		t.Fatal("서빙 인스턴스가 바뀜")
	}
}

// A rejected Prepare had no effect, so it retires nothing.
func TestDiscardOnlyFollowsAnEffectiveFailure(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedState(t, base, 20)
	start(t, &state, dockerPlan(2, candidate, 20))
	step(t, &state, Prepare, Failed)
	if state.Run.Status != Unsuccessful || state.Run.Discarding {
		t.Fatalf("거부된 준비 뒤 정리 시도: %+v", state.Run)
	}
}

func kubernetesPlan(number byte, revision Revision) Plan {
	return Plan{OperationID: work.ID{number}, Generation: work.Generation(number), Fence: work.ResourceFence(number),
		Deployments: []Deployment{{PlacementID: work.ID{11}, Revision: revision,
			Targets: []Target{target(work.RuntimeKubernetes, 22)}}}}
}

func servedCluster(t *testing.T, base Revision) State {
	t.Helper()
	var state State
	start(t, &state, kubernetesPlan(1, base))
	complete(t, &state)
	if state.Run.Status != Successful {
		t.Fatalf("기준 배포 실패: %+v", state.Run)
	}
	return state
}

// A Kubernetes candidate that failed its Prepare or its readiness is retired in
// the target's planned Retire step, with the steps between left unissued.
func TestFailedKubernetesCandidateIsRetired(t *testing.T) {
	base, candidate := revision(1), revision(2)
	for name, fail := range map[string]struct {
		failed   Phase
		distance work.StepNumber
	}{"Prepare": {Prepare, 5}, "Verify": {Verify, 4}} {
		t.Run(name, func(t *testing.T) {
			state := servedCluster(t, base)
			start(t, &state, kubernetesPlan(2, candidate))
			failed := failCandidate(t, &state, fail.failed)
			retire := step(t, &state, Retire, Succeeded)
			if !retire.Discard || retire.Retiring != candidate || retire.Token.Sequence != failed.Token.Sequence+fail.distance {
				t.Fatalf("정리 명령 불일치: %+v", retire)
			}
			assertCandidateRetired(t, state, base, candidate)
		})
	}
}

// failCandidate fails the candidate's Prepare or Verify and returns the failed command.
func failCandidate(t *testing.T, state *State, phase Phase) Command {
	t.Helper()
	if phase == Verify {
		step(t, state, Prepare, Succeeded)
		return step(t, state, Verify, Failed)
	}
	prepare, _, _ := state.Next(state.Run.Plan.OperationID)
	if err := state.Record(Result{Token: prepare.Token, Effect: Failed, ObservedAt: time.Now(), Completed: true}); err != nil {
		t.Fatal(err)
	}
	return prepare
}

func assertCandidateRetired(t *testing.T, state State, base, candidate Revision) {
	t.Helper()
	target := state.Placements[work.ID{11}].Targets[work.ID{22}]
	if state.Run.Status != Unsuccessful || target.Serving != base || keeps(target.Retained, candidate) ||
		state.Placements[work.ID{11}].LastHealthy != base {
		t.Fatalf("정리 뒤 상태 불일치: %+v %+v", state.Run, target)
	}
}

// Redeploying the revision the selector holds only converges it.
func TestSelectedKubernetesRevisionIsNeverRetired(t *testing.T) {
	base := revision(1)
	state := servedCluster(t, base)
	start(t, &state, kubernetesPlan(2, base))
	step(t, &state, Prepare, Succeeded)
	step(t, &state, Verify, Failed)
	if state.Run.Status != Unsuccessful || state.Run.Discarding {
		t.Fatalf("선택된 리비전 정리 시도: %+v", state.Run)
	}
}

// A failed Kubernetes retirement keeps the candidate for the next rollout.
func TestFailedKubernetesRetirementKeepsTheCandidate(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedCluster(t, base)
	start(t, &state, kubernetesPlan(2, candidate))
	step(t, &state, Prepare, Succeeded)
	step(t, &state, Verify, Failed)
	step(t, &state, Retire, Failed)
	step(t, &state, Retire, Failed)
	target := state.Placements[work.ID{11}].Targets[work.ID{22}]
	if state.Run.Status != Unsuccessful || !keeps(target.Retained, candidate) || !state.ProtectsDigest(candidate.Digest) {
		t.Fatalf("정리 실패 뒤 후보를 잃음: %+v %+v", state.Run, target)
	}
}

// A Prepare the node completed with a failure code can leave its instance, so
// the run retires it in the target's Drain step before it ends.
func TestCompletedPrepareFailureIsDiscarded(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedState(t, base, 20)
	start(t, &state, dockerPlan(2, candidate, 20))
	prepare, _, err := state.Next(state.Run.Plan.OperationID)
	if err != nil || prepare.Token.Phase != Prepare {
		t.Fatalf("준비 명령: %+v %v", prepare, err)
	}
	if err := state.Record(Result{Token: prepare.Token, Effect: Failed, ObservedAt: time.Now(), Completed: true}); err != nil {
		t.Fatal(err)
	}
	if state.Run.Status != Pending || !state.Run.Discarding || !state.ProtectsDigest(candidate.Digest) {
		t.Fatalf("실패 코드 완료 뒤 정리로 가지 않음: %+v", state.Run)
	}
	discard := step(t, &state, Drain, Succeeded)
	if !discard.Discard || discard.Retiring != candidate || discard.Token.Sequence != prepare.Token.Sequence+3 {
		t.Fatalf("정리 명령 불일치: %+v", discard)
	}
	placement := state.Placements[work.ID{10}]
	target := placement.Targets[work.ID{20}]
	if state.Run.Status != Unsuccessful || state.Run.Progress[0].Phase != Prepare || target.Serving != base ||
		placement.LastHealthy != base || keeps(target.Retained, candidate) {
		t.Fatalf("정리 뒤 상태 불일치: %+v %+v", state.Run, placement)
	}

	converged := servedState(t, base, 20)
	start(t, &converged, dockerPlan(2, base, 20))
	same, _, _ := converged.Next(converged.Run.Plan.OperationID)
	if err := converged.Record(Result{Token: same.Token, Effect: Failed, ObservedAt: time.Now(), Completed: true}); err != nil {
		t.Fatal(err)
	}
	if converged.Run.Status != Unsuccessful || converged.Run.Discarding {
		t.Fatalf("수렴한 서빙 인스턴스 정리 시도: %+v", converged.Run)
	}
}

// A discard that fails or stays unknown keeps the candidate protected.
func TestUnsettledDiscardKeepsTheCandidate(t *testing.T) {
	base, candidate := revision(1), revision(2)
	for _, effect := range []Effect{Failed, Unknown} {
		state := servedState(t, base, 20)
		start(t, &state, dockerPlan(2, candidate, 20))
		step(t, &state, Prepare, Succeeded)
		step(t, &state, Verify, Failed)
		discard, _, _ := state.Next(state.Run.Plan.OperationID)
		if err := state.Record(Result{Token: discard.Token, Effect: effect, ObservedAt: time.Now(), Completed: true}); err != nil {
			t.Fatal(err)
		}
		want := Unsuccessful
		if effect == Unknown {
			want = EffectUnknown
		}
		target := state.Placements[work.ID{10}].Targets[work.ID{20}]
		if state.Run.Status != want || !keeps(target.Retained, candidate) || !state.ProtectsDigest(candidate.Digest) {
			t.Fatalf("정리 %v 뒤 상태 불일치: %+v %+v", effect, state.Run, target)
		}
	}
}

// In a replicated placement only the failed slot's candidate is discarded. The
// slots that already shifted stay, and the run is partially applied.
func TestDiscardIsLimitedToTheFailedSlot(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedState(t, base, 20, 21)
	start(t, &state, dockerPlan(2, candidate, 20, 21))
	complete(t, &state)
	step(t, &state, Prepare, Succeeded)
	verify := step(t, &state, Verify, Failed)
	discard := step(t, &state, Drain, Succeeded)
	if discard.Token.Target.TargetID != (work.ID{21}) || discard.Token.Sequence != verify.Token.Sequence+2 || discard.Retiring != candidate {
		t.Fatalf("다른 슬롯 정리: %+v", discard)
	}
	placement := state.Placements[work.ID{10}]
	if state.Run.Status != PartiallyApplied || placement.Targets[work.ID{20}].Serving != candidate ||
		placement.Targets[work.ID{21}].Serving != base || placement.LastHealthy != base {
		t.Fatalf("슬롯 단위 정리 불일치: %+v %+v", state.Run, placement)
	}
}

// A normal drain removes only what it retired and what now serves. A failed
// candidate that was never retired keeps its protection.
func TestDrainKeepsUnretiredInstances(t *testing.T) {
	base, stray, candidate := revision(1), revision(3), revision(2)
	state := servedState(t, base, 20)
	placement := state.Placements[work.ID{10}]
	target := placement.Targets[work.ID{20}]
	target.Retained = []RetainedInstance{{Revision: stray}}
	placement.Targets[work.ID{20}] = target
	state.Placements[work.ID{10}] = placement
	start(t, &state, dockerPlan(2, candidate, 20))
	complete(t, &state)
	got := state.Placements[work.ID{10}].Targets[work.ID{20}].Retained
	if len(got) != 1 || got[0].Revision != stray || got[0].RestartOrdinal != nil || !state.ProtectsDigest(stray.Digest) || state.ProtectsDigest(work.Digest{9}) {
		t.Fatalf("drain이 은퇴하지 않은 인스턴스를 지움: %+v", got)
	}
}

func keeps(retained []RetainedInstance, revision Revision) bool {
	return slices.ContainsFunc(retained, func(r RetainedInstance) bool { return r.Revision == revision })
}

func rejectedDiscardState(t *testing.T) (State, Command) {
	t.Helper()
	state := servedState(t, revision(1), 20)
	start(t, &state, dockerPlan(2, revision(2), 20))
	step(t, &state, Prepare, Succeeded)
	step(t, &state, Verify, Failed)
	discard, _, _ := state.Next(state.Run.Plan.OperationID)
	if err := state.Record(Result{Token: discard.Token, Effect: Failed, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return state, discard
}

// A node that rejects the discard never ran it, so the same step is issued once
// more and the run neither ends nor loses the candidate.
func TestRejectedDiscardIsReissuedOnce(t *testing.T) {
	state, discard := rejectedDiscardState(t)
	if state.Run.Status != Pending || !state.Run.Discarding || !state.Reissuing(discard.Token) {
		t.Fatalf("첫 거부 뒤 재발급 대기 아님: %+v", state.Run)
	}
	again, more, err := state.Next(state.Run.Plan.OperationID)
	if err != nil || !more || again.Token != discard.Token || !again.Reissued || again.Receipt != nil || !again.Discard {
		t.Fatalf("재발급 명령 불일치: %+v %v %v", again, more, err)
	}
	target := state.Placements[work.ID{10}].Targets[work.ID{20}]
	if !keeps(target.Retained, revision(2)) || !state.ProtectsDigest(revision(2).Digest) {
		t.Fatalf("재발급 중 후보 보호를 잃음: %+v", target)
	}
	if err := state.Record(Result{Token: again.Token, Effect: Succeeded, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	target = state.Placements[work.ID{10}].Targets[work.ID{20}]
	if state.Run.Status != Unsuccessful || keeps(target.Retained, revision(2)) {
		t.Fatalf("재발급이 은퇴시키지 못함: %+v %+v", state.Run, target)
	}
}

// A second rejection settles the discard Failed and the run ends. The
// candidate stays retained for the next rollout's reclaim.
func TestSecondRejectionSettlesTheDiscardFailed(t *testing.T) {
	state, discard := rejectedDiscardState(t)
	if err := state.Record(Result{Token: discard.Token, Effect: Failed, ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	target := state.Placements[work.ID{10}].Targets[work.ID{20}]
	if state.Run.Status != Unsuccessful || state.Reissuing(discard.Token) || state.Run.Current != nil {
		t.Fatalf("두 번째 거부 뒤 종결 아님: %+v", state.Run)
	}
	if !keeps(target.Retained, revision(2)) || !state.ProtectsDigest(revision(2).Digest) {
		t.Fatalf("잔여 원소가 사라짐: %+v", target)
	}
	if _, more, err := state.Next(state.Run.Plan.OperationID); err != nil || more {
		t.Fatalf("종결 뒤 명령: %v %v", more, err)
	}
}

// A discard the node ran to a failure code, or whose result is unknown, is not
// a rejection: it is never reissued.
func TestCompletedOrUnknownDiscardIsNotReissued(t *testing.T) {
	for _, result := range []Result{{Effect: Failed, Completed: true}, {Effect: Unknown}} {
		state := servedState(t, revision(1), 20)
		start(t, &state, dockerPlan(2, revision(2), 20))
		step(t, &state, Prepare, Succeeded)
		step(t, &state, Verify, Failed)
		discard, _, _ := state.Next(state.Run.Plan.OperationID)
		result.Token, result.ObservedAt = discard.Token, time.Now()
		if err := state.Record(result); err != nil {
			t.Fatal(err)
		}
		if state.Reissuing(discard.Token) {
			t.Fatalf("재발급하면 안 되는 결과: %+v", result)
		}
	}
}

// A reclaim the node rejected is reissued once too, then leaves the instance
// retained and goes on to Prepare.
func TestRejectedReclaimIsReissuedOnce(t *testing.T) {
	base, stray, next := revision(1), revision(3), revision(2)
	state := servedState(t, base, 20)
	withRetained(&state, 20, residue(stray, 0))
	start(t, &state, dockerPlan(2, next, 20))
	reclaim, _, _ := state.Next(state.Run.Plan.OperationID)
	for range 2 {
		if err := state.Record(Result{Token: reclaim.Token, Effect: Failed, ObservedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if !state.Reissuing(reclaim.Token) {
			break
		}
	}
	prepare, _, _ := state.Next(state.Run.Plan.OperationID)
	if prepare.Reclaim || prepare.Token.Phase != Prepare || len(retainedOf(state, 20)) != 1 {
		t.Fatalf("두 번째 거부 뒤 상태 불일치: %+v %+v", prepare, retainedOf(state, 20))
	}
}

// A Kubernetes discard the node rejected never ran, so the same Retire step is
// issued once more and the candidate stays protected meanwhile.
func TestRejectedKubernetesDiscardIsReissuedOnce(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedCluster(t, base)
	start(t, &state, kubernetesPlan(2, candidate))
	step(t, &state, Prepare, Succeeded)
	step(t, &state, Verify, Failed)
	discard := step(t, &state, Retire, Failed)
	if state.Run.Status != Pending || !state.Reissuing(discard.Token) || !state.ProtectsDigest(candidate.Digest) {
		t.Fatalf("첫 거부 뒤 재발급 대기 아님: %+v", state.Run)
	}
	again, more, err := state.Next(state.Run.Plan.OperationID)
	if err != nil || !more || again.Token != discard.Token || !again.Reissued || again.Receipt != nil || !again.Discard {
		t.Fatalf("재발급 명령 불일치: %+v %v %v", again, more, err)
	}
	step(t, &state, Retire, Succeeded)
	assertCandidateRetired(t, state, base, candidate)
}

func TestFreshRejectionReopensAnUnknownRetirementOnlyOnce(t *testing.T) {
	for _, reclaim := range []bool{false, true} {
		base, candidate := revision(1), revision(2)
		state := servedCluster(t, base)
		start(t, &state, kubernetesPlan(2, candidate))
		step(t, &state, Prepare, Succeeded)
		step(t, &state, Verify, Failed)
		phase := Retire
		if reclaim {
			step(t, &state, Retire, Failed)
			step(t, &state, Retire, Failed)
			start(t, &state, kubernetesPlan(3, revision(3)))
			phase = Prepare
		}
		unknown := step(t, &state, phase, Unknown)
		if unknown.Reclaim != reclaim || !unknown.Discard || state.Run.Status != EffectUnknown {
			t.Fatalf("unexpected retirement: %+v", unknown)
		}
		rejected := Result{Token: unknown.Token, Effect: Failed, ObservedAt: state.Run.UncertainAt.Add(time.Second)}
		if err := state.Record(rejected); err != nil {
			t.Fatal(err)
		}
		if !state.Reissuing(unknown.Token) || !state.Run.UncertainAt.IsZero() || !state.ProtectsDigest(candidate.Digest) {
			t.Fatalf("confirmed rejection left the retirement held or unprotected: %+v", state.Run)
		}
		again, ok, err := state.Next(state.Run.Plan.OperationID)
		if err != nil || !ok || !again.Reissued || again.Token != unknown.Token {
			t.Fatalf("unexpected reissue: %+v, %v", again, err)
		}
		rejected.ObservedAt = rejected.ObservedAt.Add(time.Second)
		if err := state.Record(rejected); err != nil {
			t.Fatal(err)
		}
		if state.Reissuing(again.Token) || state.Run.Current != nil {
			t.Fatalf("unexpected reissue after the second rejection: %+v", state.Run)
		}
	}
}

// A second rejection settles the Kubernetes discard Failed and keeps the
// candidate for the next rollout's reclaim.
func TestSecondRejectionSettlesTheKubernetesDiscardFailed(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedCluster(t, base)
	start(t, &state, kubernetesPlan(2, candidate))
	step(t, &state, Prepare, Succeeded)
	step(t, &state, Verify, Failed)
	discard := step(t, &state, Retire, Failed)
	step(t, &state, Retire, Failed)
	target := state.Placements[work.ID{11}].Targets[work.ID{22}]
	if state.Run.Status != Unsuccessful || state.Reissuing(discard.Token) || state.Run.Current != nil ||
		!keeps(target.Retained, candidate) || !state.ProtectsDigest(candidate.Digest) {
		t.Fatalf("두 번째 거부 뒤 상태 불일치: %+v %+v", state.Run, target)
	}
}

// A Kubernetes discard the node completed with a failure code is no rejection.
func TestCompletedKubernetesDiscardFailureIsNotReissued(t *testing.T) {
	base, candidate := revision(1), revision(2)
	state := servedCluster(t, base)
	start(t, &state, kubernetesPlan(2, candidate))
	step(t, &state, Prepare, Succeeded)
	step(t, &state, Verify, Failed)
	discard, _, _ := state.Next(state.Run.Plan.OperationID)
	if err := state.Record(Result{Token: discard.Token, Effect: Failed, ObservedAt: time.Now(), Completed: true}); err != nil {
		t.Fatal(err)
	}
	if state.Reissuing(discard.Token) || state.Run.Status != Unsuccessful {
		t.Fatalf("재발급하면 안 되는 결과: %+v", state.Run)
	}
}
