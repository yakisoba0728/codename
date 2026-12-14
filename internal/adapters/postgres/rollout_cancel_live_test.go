package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
)

// cancelFixture accepts more releases of the fixture application and starts
// or cancels them as the worker and an operator do.
type cancelFixture struct {
	t                 *testing.T
	ctx, workerCtx    context.Context
	api, worker       *Store
	scope             ports.TenantScope
	system            model.TenantScope
	app               work.ID
	session           ports.HumanSession
	key               secretvalue.Value
	backend           *IdentityStore
	accepted          []model.OperationID
	revision          byte
	generation        work.Generation
	revisionByRelease map[model.OperationID]work.ID
}

func newCancelFixture(t *testing.T, ctx, workerCtx context.Context, api, worker *Store, scope ports.TenantScope, app work.ID,
	session ports.HumanSession, key secretvalue.Value, backend *IdentityStore, revision byte) *cancelFixture {
	t.Helper()
	actor, err := model.NewSubject(model.SubjectID{29}, model.SubjectSystem)
	requireOK(t, err)
	system, err := model.NewTenantScope(actor, work.ScopeEnvironment, scope.Ref())
	requireOK(t, err)
	return &cancelFixture{t: t, ctx: ctx, workerCtx: workerCtx, api: api, worker: worker, scope: scope, system: system, app: app,
		session: session, key: key, backend: backend, revision: revision, revisionByRelease: map[model.OperationID]work.ID{}}
}

func (f *cancelFixture) accept() model.OperationID {
	f.t.Helper()
	var base int64
	requirePlanSQL(f.t, f.api.InTenantTx(f.ctx, f.scope, ports.ReadOnly, func(ctx context.Context, tx ports.TenantTx) error {
		return tx.(*tenantTx).raw.QueryRow(ctx, `SELECT generation FROM applications WHERE (org_id,id)=($1,$2)`,
			postgresID(f.scope.Ref().OrganizationID), postgresID(f.app)).Scan(&base)
	}))
	f.revision++
	revision := work.ID{f.revision}
	operation := acceptFixtureReplacement(f.t, f.ctx, f.api, f.scope, f.app, f.session, f.key, f.backend, revision, work.Generation(base)).Operation.ID
	f.accepted = append(f.accepted, operation)
	f.revisionByRelease[operation] = revision
	f.generation = work.Generation(base + 1)
	return operation
}

func (f *cancelFixture) plan(operation model.OperationID) releases.Plan {
	target := releases.Target{Ref: work.TargetRef{
		Kind: work.RuntimeDocker, AgentID: workID("00000000-0000-4000-8000-0000000000a6"),
		TargetID: workID("00000000-0000-4000-8000-0000000000a5"),
	}, ResourceID: work.ID{30}, HostID: workID("00000000-0000-4000-8000-0000000000a4")}
	return releases.Plan{OperationID: work.ID(operation), Generation: f.generation, Fence: work.ResourceFence(f.generation),
		Deployments: []releases.Deployment{{PlacementID: work.ID{26}, Targets: []releases.Target{target},
			Revision: releases.Revision{ID: f.revisionByRelease[operation], Digest: work.Digest{1}},
		}},
	}
}

func (f *cancelFixture) cancel(operation model.OperationID) {
	f.t.Helper()
	requirePlanSQL(f.t, f.api.InTenantTx(f.ctx, f.scope, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
		return tx.(*tenantTx).requestCancellation(ctx, work.ID(operation))
	}))
}

func (f *cancelFixture) phase(operation model.OperationID) string {
	f.t.Helper()
	var phase string
	requirePlanSQL(f.t, f.api.InTenantTx(f.ctx, f.scope, ports.ReadOnly, func(ctx context.Context, tx ports.TenantTx) error {
		return tx.(*tenantTx).raw.QueryRow(ctx, `SELECT phase::text FROM operations WHERE (org_id,id)=($1,$2)`,
			postgresID(f.scope.Ref().OrganizationID), postgresID(work.ID(operation))).Scan(&phase)
	}))
	return phase
}

// running reports the operation of the application's rollout checkpoint
// while its run is still in progress.
func (f *cancelFixture) running() work.ID {
	f.t.Helper()
	var operation work.ID
	readOnly := errors.New("fixture reads the checkpoint only")
	wantError(f.t, f.worker.UpdateRollout(f.workerCtx, f.system, f.app, func(state *releases.State) error {
		if state.Run != nil && (state.Run.Status == releases.Pending || state.Run.Status == releases.EffectUnknown) {
			operation = state.Run.Plan.OperationID
		}
		return readOnly
	}), readOnly)
	return operation
}

// verifyCancelledReleases (followup reverify H6, E2E-15): a release whose
// cancellation settles leaves no rollout in progress that refuses the
// application's next release with E-RES-002.
func verifyCancelledReleases(t *testing.T, ctx, workerCtx context.Context, api, worker *Store, scope ports.TenantScope,
	app work.ID, session ports.HumanSession, key secretvalue.Value, backend *IdentityStore) []model.OperationID {
	t.Helper()
	f := newCancelFixture(t, ctx, workerCtx, api, worker, scope, app, session, key, backend, 31)

	// The worker has read the release's operation and approval, and its
	// cancellation settles before the rollout start commits: the settlement
	// found no rollout of the operation to close, so the start refuses it.
	before := f.accept()
	f.cancel(before)
	requirePlanSQL(t, worker.HoldUnacknowledged(workerCtx, scope.Ref().OrganizationID))
	if phase := f.phase(before); phase != string(model.OperationCancelled) {
		t.Fatalf("release cancelled before its start settled as %s", phase)
	}
	wantError(t, worker.StartAdoptableRollout(workerCtx, f.system, app, f.plan(before)), errcode.WORK003)
	if running := f.running(); running != (work.ID{}) {
		t.Fatalf("the release cancelled before its start left rollout %s in progress", running)
	}
	t.Log("실제 PostgreSQL: 승인 조회 뒤 취소가 정산된 릴리스는 롤아웃을 시작하지 않음")

	// The worker started the rollout for a node that is not connected, and
	// the cancellation came before any step started: the database settles it
	// at once (settle_unstarted_cancellation), without the settlement that
	// closes the rollout. The next release still starts.
	started := f.accept()
	requirePlanSQL(t, worker.StartAdoptableRollout(workerCtx, f.system, app, f.plan(started)))
	f.cancel(started)
	if phase := f.phase(started); phase != string(model.OperationCancelled) {
		t.Fatalf("release cancelled before any step settled as %s", phase)
	}
	if running := f.running(); running != work.ID(started) {
		t.Fatalf("the started release's rollout is %s, want %s in progress", running, work.ID(started))
	}
	next := f.accept()
	requirePlanSQL(t, worker.StartAdoptableRollout(workerCtx, f.system, app, f.plan(next)))
	if running := f.running(); running != work.ID(next) {
		t.Fatalf("the next release's rollout is %s, want %s in progress", running, work.ID(next))
	}
	// Leave the application idle for the checks after this one.
	f.cancel(next)
	t.Log("실제 PostgreSQL: 단계 시작 전 즉시 취소된 릴리스의 롤아웃이 다음 릴리스 시작을 막지 않음")
	return f.accepted
}

// state reads the application's rollout checkpoint without changing it.
func (f *cancelFixture) state() releases.State {
	f.t.Helper()
	var read releases.State
	readOnly := errors.New("fixture reads the checkpoint only")
	wantError(f.t, f.worker.UpdateRollout(f.workerCtx, f.system, f.app, func(state *releases.State) error {
		payload, err := json.Marshal(state)
		if err == nil {
			err = json.Unmarshal(payload, &read)
		}
		if err != nil {
			return err
		}
		return readOnly
	}), readOnly)
	return read
}

// advanceTo records each stage of the operation's rollout as succeeded until
// it issues the given phase, and returns that stage's command. Without a phase
// it runs the rollout to its end.
func (f *cancelFixture) advanceTo(operation model.OperationID, until releases.Phase) releases.Command {
	f.t.Helper()
	for {
		var cmd releases.Command
		var found bool
		requirePlanSQL(f.t, f.worker.UpdateRollout(f.workerCtx, f.system, f.app, func(state *releases.State) error {
			var err error
			cmd, found, err = state.Next(work.ID(operation))
			return err
		}))
		if !found || until != 0 && cmd.Token.Phase == until {
			return cmd
		}
		requirePlanSQL(f.t, f.worker.UpdateRollout(f.workerCtx, f.system, f.app, func(state *releases.State) error {
			return state.Record(releases.Result{Token: cmd.Token, Effect: releases.Succeeded, ObservedAt: time.Now()})
		}))
	}
}

// verifyCancelledShift (runtime review L3): a cancellation requested while a
// Shift runs keeps the revision the node confirmed it moved its selector to.
// No stage follows the confirmation, and the next release starts from it.
func verifyCancelledShift(t *testing.T, ctx, workerCtx context.Context, api, worker *Store, scope ports.TenantScope,
	app work.ID, session ports.HumanSession, key secretvalue.Value, backend *IdentityStore) []model.OperationID {
	t.Helper()
	f := newCancelFixture(t, ctx, workerCtx, api, worker, scope, app, session, key, backend, 60)
	ref := scope.Ref()
	placement := work.ID{27}
	requirePlanSQL(t, api.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
		_, err := tx.(*tenantTx).raw.Exec(ctx, `INSERT INTO placements
			(org_id,project_id,environment_id,application_id,id,service_id,group_id,name,desired_replicas)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'cancel-shift',1)`,
			postgresID(ref.OrganizationID), postgresID(ref.ProjectID), postgresID(ref.EnvironmentID), postgresID(app),
			postgresID(placement), postgresID(work.ID{24}), postgresID(work.ID{25}))
		return err
	}))
	agent, target, resource := workID("00000000-0000-4000-8000-0000000000a6"), workID("00000000-0000-4000-8000-0000000000a5"),
		workID("00000000-0000-4000-8000-0000000000a8")
	plan := func(operation model.OperationID) releases.Plan {
		return releases.Plan{OperationID: work.ID(operation), Generation: f.generation, Fence: work.ResourceFence(f.generation),
			Deployments: []releases.Deployment{{PlacementID: placement, Targets: []releases.Target{{Ref: work.TargetRef{
				Kind: work.RuntimeKubernetes, AgentID: agent, TargetID: target}, ResourceID: work.ID{40}}},
				Revision: releases.Revision{ID: f.revisionByRelease[operation], Digest: work.Digest{1}},
			}},
		}
	}
	serving := func(state releases.State) work.ID {
		return state.Placements[placement].Targets[target].Serving.ID
	}

	served := f.accept()
	requirePlanSQL(t, worker.StartAdoptableRollout(workerCtx, f.system, app, plan(served)))
	f.advanceTo(served, 0)
	if state := f.state(); state.Run.Status != releases.Successful || serving(state) != f.revisionByRelease[served] {
		t.Fatalf("the serving release finished as %v serving %s", state.Run.Status, serving(state))
	}

	// The node moved the selector to the new revision, and the release was
	// cancelled before the node's confirmation arrived.
	cancelled := f.accept()
	requirePlanSQL(t, worker.StartAdoptableRollout(workerCtx, f.system, app, plan(cancelled)))
	shift := f.advanceTo(cancelled, releases.Shift)
	if shift.Token.Phase != releases.Shift || shift.Previous.ID != f.revisionByRelease[served] {
		t.Fatalf("the cancelled release issued %+v", shift)
	}
	step := ports.StepKey{OrganizationID: ref.OrganizationID, OperationID: cancelled, Step: shift.Token.Sequence - 1,
		TrustGeneration: 1, HolderID: ports.ID{6: 0x40, 8: 0x80, 15: 0xf1}}
	requireOK(t, worker.EnsureStep(workerCtx, step, sha256.Sum256([]byte("cancelled shift")), target, agent))
	fence, err := worker.Acquire(workerCtx, step)
	requireOK(t, err)
	signFixtureStep(t, workerCtx, worker, fence, time.Now())
	requirePlanSQL(t, worker.BindRolloutReceipt(workerCtx, f.system, app, shift, releases.ReceiptBinding{
		Target: target, Agent: agent, Step: step.Step, Digest: fence.WorkDigest, ResourceID: resource, Generation: 1}))
	f.cancel(cancelled)
	if phase := f.phase(cancelled); phase != string(model.OperationCancelling) {
		t.Fatalf("the release cancelled during its shift is %s", phase)
	}
	var enqueued int
	worker.ConfigureRolloutContinuation(func(context.Context, pgx.Tx, ports.DispatchNotice) error {
		enqueued++
		return nil
	})
	defer worker.ConfigureRolloutContinuation(nil)
	confirm := func() {
		t.Helper()
		requireOK(t, worker.InTenantTx(workerCtx, scopeA, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
			return fixtureNodeReceipt(ctx, tx, fence, "Completed", []byte("selector moved before the cancellation"))
		}))
	}
	confirm()
	state := f.state()
	if state.Run.Status != releases.Pending || state.Run.Current != nil || serving(state) != f.revisionByRelease[cancelled] {
		t.Fatalf("the confirmed shift left status %v, current %+v, serving %s", state.Run.Status, state.Run.Current, serving(state))
	}
	if phase := f.phase(cancelled); enqueued != 0 || phase != string(model.OperationCancelling) {
		t.Fatalf("the confirmation enqueued %d stages and left the operation %s", enqueued, phase)
	}
	recorded, err := json.Marshal(state)
	requireOK(t, err)
	confirm()
	if replayed, err := json.Marshal(f.state()); err != nil || string(replayed) != string(recorded) {
		t.Fatalf("the confirmation delivered again changed the checkpoint (%v)", err)
	}

	requirePlanSQL(t, worker.HoldUnacknowledged(workerCtx, ref.OrganizationID))
	state = f.state()
	if phase := f.phase(cancelled); phase != string(model.OperationPartiallyApplied) ||
		state.Run.Status != releases.PartiallyApplied || serving(state) != f.revisionByRelease[cancelled] {
		t.Fatalf("the settled cancellation is %s with status %v serving %s", phase, state.Run.Status, serving(state))
	}
	recorded, err = json.Marshal(state)
	requireOK(t, err)
	confirm()
	if replayed, err := json.Marshal(f.state()); err != nil || string(replayed) != string(recorded) || enqueued != 0 {
		t.Fatalf("the confirmation delivered after the settlement changed the checkpoint (%v) or enqueued %d", err, enqueued)
	}
	// The application's other placement serves another revision, so only
	// the placement reports the revision it serves.
	var active work.ID
	requirePlanSQL(t, api.InTenantTx(ctx, scope, ports.ReadOnly, func(ctx context.Context, tx ports.TenantTx) error {
		return tx.(*tenantTx).raw.QueryRow(ctx, `SELECT active_revision_id FROM release_placement_states
			WHERE (org_id,placement_id)=($1,$2)`, postgresID(ref.OrganizationID), postgresID(placement)).Scan(&active)
	}))
	if active != f.revisionByRelease[cancelled] {
		t.Fatalf("the placement reports %s active after the cancellation, want %s", active, f.revisionByRelease[cancelled])
	}

	// The next release replaces the revision the cancelled release left serving.
	next := f.accept()
	requirePlanSQL(t, worker.StartAdoptableRollout(workerCtx, f.system, app, plan(next)))
	prepare := f.advanceTo(next, releases.Prepare)
	shift = f.advanceTo(next, releases.Shift)
	if prepare.Previous.ID != f.revisionByRelease[cancelled] || shift.Previous.ID != f.revisionByRelease[cancelled] {
		t.Fatalf("the next release prepared from %s and shifts from %s, want %s",
			prepare.Previous.ID, shift.Previous.ID, f.revisionByRelease[cancelled])
	}
	f.cancel(next)
	requirePlanSQL(t, worker.HoldUnacknowledged(workerCtx, ref.OrganizationID))
	if running := f.running(); running != (work.ID{}) {
		t.Fatalf("the cancelled next release left rollout %s in progress", running)
	}
	t.Log("실제 PostgreSQL: 전환 확인 뒤 정산된 취소가 실제 서비스 리비전을 유지하고 후속 단계를 내지 않음")
	return f.accepted
}
