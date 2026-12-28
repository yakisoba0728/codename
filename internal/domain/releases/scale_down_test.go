package releases

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// servingDockerState completes a three-slot Docker rollout.
func servingDockerState(t *testing.T, desired Revision) (State, Plan) {
	t.Helper()
	var state State
	initial := Plan{OperationID: work.ID{1}, Generation: 1, Fence: 1, Deployments: []Deployment{{
		PlacementID: work.ID{10}, Revision: desired,
		Targets: []Target{target(work.RuntimeDocker, 20), target(work.RuntimeDocker, 21), target(work.RuntimeDocker, 22)},
	}}}
	start(t, &state, initial)
	for range 3 {
		complete(t, &state)
	}
	if state.Run.Status != Successful {
		t.Fatalf("초기 롤아웃 상태 = %v", state.Run.Status)
	}
	return state, initial
}

func scaleDownPlan(initial Plan, removed int) Plan {
	plan := initial
	plan.OperationID, plan.Generation, plan.Fence = work.ID{2}, 2, 2
	deployment := initial.Deployments[0]
	deployment.Targets = append([]Target(nil), deployment.Targets...)
	for i := len(deployment.Targets) - removed; i < len(deployment.Targets); i++ {
		deployment.Targets[i].Removed = true
	}
	plan.Deployments = []Deployment{deployment}
	return plan
}

func TestScaleDownDrainsRemovedSlotsAfterKeptSlotsShift(t *testing.T) {
	desired := revision(1)
	state, initial := servingDockerState(t, desired)
	start(t, &state, scaleDownPlan(initial, 2))

	// The kept slot converges and re-shifts the route without the removed slots.
	for _, phase := range []Phase{Prepare, Verify, Shift, Drain} {
		if got := step(t, &state, phase, Succeeded); got.Remove {
			t.Fatalf("유지 슬롯이 제거로 표시됨: %+v", got)
		}
	}
	// Each removed slot gets one Drain after every kept slot has shifted.
	for index, id := range []byte{21, 22} {
		got := step(t, &state, Drain, Succeeded)
		if !got.Remove || got.Retiring != desired || got.Token.Target.TargetID != (work.ID{id}) || got.Token.Sequence != work.StepNumber(5+index) {
			t.Fatalf("제거 슬롯 %d 단계 불일치: %+v", id, got)
		}
	}
	if state.Run.Status != Successful {
		t.Fatalf("스케일 다운 상태 = %v", state.Run.Status)
	}
	targets := state.Placements[work.ID{10}].Targets
	if len(targets) != 1 || targets[work.ID{20}].Serving != desired {
		t.Fatalf("제거 슬롯이 상태에 남음: %+v", targets)
	}
	if _, more, err := state.Next(work.ID{2}); more || err != nil {
		t.Fatalf("완료 뒤 단계 = %v, %v", more, err)
	}
}

func TestScaleDownFailedDrainKeepsTheRemovedSlot(t *testing.T) {
	desired := revision(1)
	state, initial := servingDockerState(t, desired)
	start(t, &state, scaleDownPlan(initial, 1))
	for range 2 {
		for _, phase := range []Phase{Prepare, Verify, Shift, Drain} {
			step(t, &state, phase, Succeeded)
		}
	}
	step(t, &state, Drain, Failed)
	if state.Run.Status != PartiallyApplied {
		t.Fatalf("실패한 제거 뒤 상태 = %v", state.Run.Status)
	}
	removed := state.Placements[work.ID{10}].Targets[work.ID{22}]
	if removed.Serving != desired || len(removed.Retained) != 0 {
		t.Fatalf("실패한 제거가 슬롯을 바꿈: %+v", removed)
	}
}

func TestScaleUpJoinsTheApprovedRestartedInstance(t *testing.T) {
	state, initial := servingDockerState(t, revision(1))
	start(t, &state, scaleDownPlan(initial, 2))
	complete(t, &state)
	step(t, &state, Drain, Succeeded)
	step(t, &state, Drain, Succeeded)

	restart := clonePlan(initial)
	restart.Deployments[0].Targets = restart.Deployments[0].Targets[:1]
	restart.Restart, restart.Deployments[0].RestartOrdinal = true, 7
	restart.OperationID, restart.Generation, restart.Fence = work.ID{3}, 3, 3
	start(t, &state, restart)
	complete(t, &state)
	// A later issued ordinal never went live. Scale must use the applied
	// ordinal on the surviving copy and the newly reserved slots alike.
	restart.OperationID, restart.Generation, restart.Fence = work.ID{4}, 4, 4
	restart.Deployments[0].RestartOrdinal = 8
	start(t, &state, restart)
	step(t, &state, Prepare, Failed)
	grow := clonePlan(initial)
	grow.OperationID, grow.Generation, grow.Fence = work.ID{5}, 5, 5
	grow.Deployments[0].RestartOrdinal = 7
	start(t, &state, grow)
	for slot := range 3 {
		start(t, &state, grow)
		for _, phase := range []Phase{Prepare, Verify, Shift, Drain} {
			cmd := step(t, &state, phase, Succeeded)
			if cmd.Restart || cmd.Ordinal != 7 || (slot == 0) != (cmd.Previous == revision(1)) {
				t.Fatalf("slot %d did not converge on the applied instance: %+v", slot+1, cmd)
			}
		}
	}
	if state.Run.Status != Successful || len(state.Placements[work.ID{10}].Targets) != 3 {
		t.Fatal("restarted placement did not grow to three copies")
	}
}

func TestScaleDownRejectsUnsafeShapes(t *testing.T) {
	state, initial := servingDockerState(t, revision(1))

	if err := state.Start(scaleDownPlan(initial, 3)); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("모든 슬롯 제거 = %v", err)
	}
	reordered := scaleDownPlan(initial, 1)
	targets := reordered.Deployments[0].Targets
	targets[0], targets[2] = targets[2], targets[0]
	if err := state.Start(reordered); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("제거 슬롯이 앞선 계획 = %v", err)
	}
	other := scaleDownPlan(initial, 1)
	other.Deployments[0].Revision = revision(2)
	if err := state.Start(other); !errors.Is(err, errcode.RES002) {
		t.Fatalf("다른 리비전 스케일 다운 = %v", err)
	}
	restart := scaleDownPlan(initial, 1)
	restart.Restart, restart.Deployments[0].RestartOrdinal = true, 1
	if err := state.Start(restart); err == nil {
		t.Fatal("제거를 포함한 재시작을 받음")
	}
	rollback := scaleDownPlan(initial, 1)
	rollback.Rollback = true
	if err := state.Start(rollback); err == nil {
		t.Fatal("제거를 포함한 롤백을 받음")
	}
	if state.Run.Plan.OperationID != (work.ID{1}) {
		t.Fatalf("거부한 계획이 실행을 바꿈: %+v", state.Run.Plan.OperationID)
	}
}

func TestScaleDownRetriesOnlyOutstandingDrains(t *testing.T) {
	state, initial := servingDockerState(t, revision(1))
	plan := scaleDownPlan(initial, 2)
	start(t, &state, plan)
	complete(t, &state)
	first := step(t, &state, Drain, Succeeded)
	reloaded := scaleDownPlan(initial, 2)
	original := reloaded.Deployments[0].Targets
	reloaded.Deployments[0].Targets = []Target{original[0], original[2]}
	if err := state.Start(reloaded); !errors.Is(err, errcode.WORK001) {
		t.Fatalf("accepted a renumbered removal: %v", err)
	}
	reloaded.Deployments[0].Targets[1].RemovalGap = 1
	start(t, &state, reloaded)
	last := step(t, &state, Drain, Failed)
	if state.Run.Status != PartiallyApplied {
		t.Fatalf("expected a partial scale-down, got %v", state.Run.Status)
	}
	retry := scaleDownPlan(initial, 2)
	retry.OperationID, retry.Generation, retry.Fence = work.ID{3}, 3, 3
	targets := retry.Deployments[0].Targets
	targets[2].RemovalGap = 1
	retry.Deployments[0].Targets = []Target{targets[0], targets[2]}
	start(t, &state, retry)
	complete(t, &state)
	got := step(t, &state, Drain, Succeeded)
	if got.Token.Sequence != last.Token.Sequence || got.Token.Target != last.Token.Target ||
		got.Token.Target == first.Token.Target || state.Run.Status != Successful {
		t.Fatalf("retried the wrong removal: %+v", got)
	}
}
