package plans_test

import (
	"testing"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func restartRequest(scope model.TenantScope, generation work.Generation) plans.CreateRequest {
	return plans.CreateRequest{
		Scope: scope, RequestID: fixtureRequest, Action: deploy.RestartAction, Target: target,
		Input:          deploy.RestartRequest{BaseGeneration: generation, Service: "web"},
		IdempotencyKey: "create-restart-web",
	}
}

// acceptance counts what an apply leaves behind, so a replay can show it added no work.
type acceptance struct{ operations, outbox, restarts, proofs int }

func (f fixture) acceptance() acceptance {
	s := &f.repo.state
	return acceptance{len(s.operations), len(s.outbox), s.restarts, len(s.proofs)}
}

func (f fixture) requireReplay(t *testing.T, request plans.ApplyRequest, original model.OperationID, before acceptance) {
	t.Helper()
	replay, err := f.service.Apply(t.Context(), request)
	requireError(t, err, nil)
	if !replay.Replayed || replay.Operation.ID != original || f.acceptance() != before {
		t.Fatalf("replay = %+v, acceptance %+v, want operation %v and %+v", replay, f.acceptance(), original, before)
	}
}

// TestAppliedHeldResolutionReplayReturnsOriginalOperation retries a person's applied held resolution with the same
// key and request after the first response was lost. The parent has already left Held, so the reviewed input no
// longer describes it; the replay still returns the original operation without new work or another MFA proof, while
// the key, the person, their grant and the trust generation stay checked.
func TestAppliedHeldResolutionReplayReturnsOriginalOperation(t *testing.T) {
	f := newFixture(t)
	op := f.acceptDeployment(t)
	f.repo.state.liveStep.EffectDigest[0]++
	f.assertStep(t, op, false)
	resolution := f.create(t, resolutionRequest(f.human, f.repo.state.operations[op.ID]))
	apply := applyRequest(f.human, resolution, 2)
	apply.Session = ports.HumanSession{Subject: f.human.Subject().ID()}
	intent, err := plans.ApplyIntent(resolution, f.repo.state.meta[resolution.ID], work.ID{})
	requireError(t, err, nil)
	f.repo.state.proofs[intent] = true
	first, err := f.service.Apply(t.Context(), apply)
	requireError(t, err, nil)
	if parent := f.repo.state.operations[op.ID]; parent.Status.Phase != model.OperationQueued {
		t.Fatalf("resolution left the parent %+v", parent.Status)
	}
	accepted := f.acceptance()

	f.requireReplay(t, apply, first.Operation.ID, accepted)
	parent := f.repo.state.operations[op.ID]
	parent.Status, parent.Generation = model.PhaseChange{Phase: model.OperationSucceeded}, parent.Generation+1
	f.repo.state.operations[op.ID] = parent
	f.requireReplay(t, apply, first.Operation.ID, accepted)

	other := f.create(t, createRequest(f.human, target, f.repo.state.snapshot.Generation, 9))
	reused := applyRequest(f.human, other, 2)
	reused.Session = apply.Session
	_, err = f.service.Apply(t.Context(), reused)
	requireError(t, err, errcode.PLAN004)
	stranger := apply
	stranger.Scope = subjectScope(t, 14, model.SubjectHuman)
	stranger.Session = ports.HumanSession{Subject: stranger.Scope.Subject().ID()}
	_, err = f.service.Apply(t.Context(), stranger)
	requireError(t, err, errcode.RES001)
	f.repo.state.revoked = f.human.Subject().ID()
	_, err = f.service.Apply(t.Context(), apply)
	requireError(t, err, errcode.AUTH002)
	f.repo.state.revoked = model.SubjectID{}
	f.repo.state.trust++
	_, err = f.service.Apply(t.Context(), apply)
	requireError(t, err, errcode.PLAN003)
	f.repo.state.trust--
	if f.acceptance() != accepted || f.repo.state.plans[resolution.ID].Phase != model.PlanApplied ||
		f.repo.state.plans[other.ID].Phase != model.PlanReady {
		t.Fatal("rejected replays changed accepted work or plan phases")
	}
	f.requireReplay(t, apply, first.Operation.ID, accepted)
}

// TestAppliedRestartReplaySurvivesLaterGeneration retries an applied restart after a later change advanced the
// application generation the restart was reviewed against: the same request returns the original operation and
// reserves no second ordinal, and a different request under the key is refused.
func TestAppliedRestartReplaySurvivesLaterGeneration(t *testing.T) {
	f := newFixture(t)
	plan := f.create(t, restartRequest(f.ai, 1))
	if plan.Phase != model.PlanReady {
		t.Fatalf("restart plan phase = %s", plan.Phase)
	}
	apply := applyRequest(f.ai, plan, 1)
	first, err := f.service.Apply(t.Context(), apply)
	requireError(t, err, nil)
	accepted := f.acceptance()
	if accepted.restarts != 1 || f.repo.state.restartTarget.IssuedOrdinal != 1 {
		t.Fatalf("restart was not reserved once: %+v", accepted)
	}
	f.repo.state.snapshot.Generation++
	f.requireReplay(t, apply, first.Operation.ID, accepted)

	changed := apply
	changed.ApprovalID = work.ID{41}
	_, err = f.service.Apply(t.Context(), changed)
	requireError(t, err, errcode.PLAN004)
	f.repo.state.trust++
	_, err = f.service.Apply(t.Context(), apply)
	requireError(t, err, errcode.PLAN003)
	f.repo.state.trust--
	f.requireReplay(t, apply, first.Operation.ID, accepted)
}

// TestUnappliedRestartBecomesStaleWhenGenerationMoves applies a restart plan whose application generation moved
// after review. The first refusal settles the plan as Stale, so reads stop offering it as Ready.
func TestUnappliedRestartBecomesStaleWhenGenerationMoves(t *testing.T) {
	f := newFixture(t)
	plan := f.create(t, restartRequest(f.ai, 1))
	f.repo.state.snapshot.Generation++
	_, err := f.service.Apply(t.Context(), applyRequest(f.ai, plan, 1))
	requireError(t, err, errcode.PLAN003)
	if f.repo.state.plans[plan.ID].Phase != model.PlanStale || f.acceptance() != (acceptance{}) {
		t.Fatalf("stale restart phase = %s, acceptance %+v", f.repo.state.plans[plan.ID].Phase, f.acceptance())
	}
	_, err = f.service.Apply(t.Context(), applyRequest(f.ai, plan, 2))
	requireError(t, err, errcode.PLAN003)
}

// TestUnappliedDeploymentReleasesApprovalSlotWhenStale applies an AI deployment that awaits approval after the image
// it pinned changed. The boundary refuses it during evaluation; the plan becomes Stale and frees its approval slot.
func TestUnappliedDeploymentReleasesApprovalSlotWhenStale(t *testing.T) {
	f := newFixture(t)
	publicRoute(&f.repo.state)
	request := createRequest(f.ai, target, 1, 1)
	request.Input = deploy.Request{BaseGeneration: 1, OCI: &deploy.OCIInput{Digest: "sha256:" + f.repo.state.snapshot.Desired.Image.String()}}
	plan := f.create(t, request)
	if _, pending := f.repo.state.pending[plan.ID]; plan.Phase != model.PlanAwaitingApproval || !pending {
		t.Fatalf("pinned public deployment phase = %s, pending slot %t", plan.Phase, pending)
	}
	f.repo.state.snapshot.Desired.Image[0]++
	_, err := f.service.Apply(t.Context(), applyRequest(f.ai, plan, 1))
	requireError(t, err, errcode.PLAN003)
	if _, pending := f.repo.state.pending[plan.ID]; f.repo.state.plans[plan.ID].Phase != model.PlanStale || pending {
		t.Fatalf("stale deployment phase = %s, pending slot %t", f.repo.state.plans[plan.ID].Phase, pending)
	}
}
