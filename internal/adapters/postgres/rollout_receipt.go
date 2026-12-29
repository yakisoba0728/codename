package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/jackc/pgx/v5"
)

type rolloutReceipt struct {
	app      work.ID
	position sqlgen.ReadRolloutCheckpointParams
	state    releases.State
	child    bool
}

// ConfigureRolloutContinuation installs the transactional queue publisher before the worker starts.
func (store *Store) ConfigureRolloutContinuation(publish func(context.Context, pgx.Tx, ports.DispatchNotice) error) {
	store.rolloutEnqueue = publish
}

func (store *Store) BindRolloutReceipt(ctx context.Context, scope model.TenantScope, app work.ID,
	expected releases.Command, binding releases.ReceiptBinding) error {
	if binding.Digest == (work.Digest{}) || binding.ResourceID == (work.ID{}) || binding.Generation == 0 {
		return errcode.WORK001
	}
	return store.UpdateRollout(ctx, scope, app, func(state *releases.State) error {
		if state.Run == nil || state.Run.Current == nil || state.Run.Current.Token != expected.Token {
			return errcode.WORK001
		}
		cmd := state.Run.Current
		if binding.RestartOrdinal != cmd.Ordinal || cmd.RouteShiftIndex != expected.RouteShiftIndex {
			return errcode.WORK001
		}
		if cmd.Receipt != nil && *cmd.Receipt != binding {
			first, _, pull := work.DockerPullStep(cmd.Receipt.Step)
			replacement, delivery, next := work.DockerPullStep(binding.Step)
			if !pull || !next || delivery || first != replacement || work.DockerPullRetry(cmd.Receipt.Step) ||
				!work.DockerPullRetry(binding.Step) || binding.ResourceID != cmd.Receipt.ResourceID ||
				binding.Generation != cmd.Receipt.Generation {
				return errcode.WORK001
			}
		}
		cmd.Receipt = &binding
		return nil
	})
}

func (tx *tenantTx) lockRolloutReceipt(ctx context.Context, key ports.StepKey) (*rolloutReceipt, error) {
	if _, delivery, pull := work.DockerPullStep(key.Step); pull && delivery || isDockerSecretDelivery(key.Step) {
		return nil, nil
	}
	return tx.lockOperationRollout(ctx, key, tx.session.Scope().Ref().InstallationID)
}

func (tx *tenantTx) lockOperationRollout(ctx context.Context, key ports.StepKey, installation work.ID) (*rolloutReceipt, error) {
	ref := model.ScopeRef{InstallationID: installation, OrganizationID: key.OrganizationID}
	row, err := tx.queries.ReadProductRolloutApplication(ctx, sqlgen.ReadProductRolloutApplicationParams{
		OrgID: postgresID(key.OrganizationID), ID: postgresID(work.ID(key.OperationID)), InstallationID: postgresID(installation),
		TrustGeneration: signedStepGeneration(uint64(key.TrustGeneration)),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, databaseError("could not match a receipt to its rollout", err)
	}

	// Acquire the application lock before the operation lock, as in UpdateRollout.
	ref.ProjectID, ref.EnvironmentID = row.ProjectID.Bytes, row.EnvironmentID.Bytes
	receipt := &rolloutReceipt{app: row.SubjectID.Bytes, position: rolloutPosition(ref, row.SubjectID.Bytes)}
	receipt.state, err = tx.readRollout(ctx, receipt.position)
	if err != nil || receipt.state.Run == nil {
		return nil, err
	}
	if receipt.state.Run.Plan.OperationID != work.ID(key.OperationID) {
		if err := tx.matchChangedShiftReceipt(ctx, key, receipt); err != nil || !receipt.child {
			return nil, err
		}
	}
	return receipt, nil
}

func (tx *tenantTx) matchChangedShiftReceipt(ctx context.Context, key ports.StepKey, receipt *rolloutReceipt) error {
	cmd := receipt.state.Run.Current
	if cmd == nil || cmd.Receipt == nil || cmd.Receipt.Operation != work.ID(key.OperationID) {
		return nil
	}
	err := tx.raw.QueryRow(ctx, `SELECT EXISTS (
    SELECT FROM operations child JOIN change_plans p ON (p.org_id,p.id,p.plan_digest)=(child.org_id,child.plan_id,child.plan_digest)
    JOIN operations parent ON (parent.org_id,parent.id,parent.scope_key,parent.release_id,parent.trust_generation)=
        (child.org_id,child.subject_id,child.scope_key,child.release_id,child.trust_generation)
    WHERE (child.org_id,child.id,parent.id)=($1,$2,$3)
      AND child.subject_kind='Operation' AND child.action='planResolveHeldOperation'
      AND p.phase='Applied' AND p.actor_kind='human' AND p.typed_input->>'resolution'='retry'
)`, tx.org(), postgresID(work.ID(key.OperationID)), postgresID(receipt.state.Run.Plan.OperationID)).Scan(&receipt.child)
	return databaseError("could not match the resolution receipt", err)
}

func (release *rolloutReceipt) finish(ctx context.Context, tx *tenantTx, fence ports.LeaseFence,
	receipt ports.StepReceipt, target, agent work.ID) error {
	result, err := release.result(fence, receipt, target, agent, time.Now().UTC())
	if err != nil {
		return err
	}
	cmd := *release.state.Run.Current
	if logical, delivery, pull := work.DockerPullStep(fence.Key.Step); pull && !delivery &&
		!work.DockerPullRetry(fence.Key.Step) && receipt.Result.Outcome == runtime.OutcomeRejected &&
		receipt.Result.Code == string(errcode.RUN002) {
		release.state.Run.Current.Receipt = nil
		if err := tx.finishVerifiedStep(ctx, fence, true); err != nil {
			return err
		}
		if err := enqueueRolloutStep(ctx, tx, &release.state, fence.Key, logical); err != nil {
			return err
		}
		state, err := json.Marshal(release.state)
		if err != nil {
			return err
		}
		return tx.writeRollout(ctx, release.position, release.app, release.state, state)
	}
	next, err := release.advance(ctx, tx, fence.Key, cmd, result)
	if err != nil {
		return err
	}
	// A first rejected discard stays open: the same step is issued once more.
	reissue := !cmd.Reissued && release.state.Reissuing(cmd.Token)
	if err := tx.finishVerifiedStep(ctx, fence, result.Effect != releases.Unknown && !reissue); err != nil {
		return err
	}
	if release.child {
		return release.finishChangedShift(ctx, tx, fence.Key, cmd, result.Effect)
	}
	if cmd.Restart {
		scoped, err := release.restartReceiptScope(tx)
		if err != nil {
			return err
		}
		tx = &scoped
	}
	if err := enqueueRolloutStep(ctx, tx, &release.state, fence.Key, next); err != nil {
		return err
	}
	state, err := json.Marshal(release.state)
	if err != nil {
		return err
	}
	return tx.writeRollout(ctx, release.position, release.app, release.state, state)
}

// recordStopped records the success a receipt confirmed after its operation's
// cancellation was requested, such as a selector that already moved to the
// new revision. The cancellation then settles the run, so no stage follows
// and nothing is enqueued. A receipt the run does not await, or one that
// confirmed no success, leaves the run for the cancellation to settle as
// before. A restart keeps that settlement too: its operation projection
// refuses a cancelling operation, as in finishStoppedRollout.
func (release *rolloutReceipt) recordStopped(ctx context.Context, tx *tenantTx, fence ports.LeaseFence,
	receipt ports.StepReceipt, target, agent work.ID) error {
	if release.child || release.state.Run.Plan.Restart {
		return nil
	}
	result, err := release.result(fence, receipt, target, agent, time.Now().UTC())
	if errors.Is(err, errcode.AGENT003) || err == nil && result.Effect != releases.Succeeded {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := release.advance(ctx, tx, fence.Key, *release.state.Run.Current, result); err != nil {
		return err
	}
	payload, err := json.Marshal(release.state)
	if err != nil {
		return err
	}
	return tx.writeRollout(ctx, release.position, release.app, release.state, payload)
}

func (release *rolloutReceipt) finishChangedShift(ctx context.Context, tx *tenantTx, child ports.StepKey,
	cmd releases.Command, effect releases.Effect) error {
	parent := child
	parent.OperationID, parent.Step = model.OperationID(cmd.Token.OperationID), cmd.Token.Sequence-1
	phase := sqlgen.OperationPhaseSucceeded
	switch {
	case effect == releases.Unknown:
		if err := settleStep(ctx, tx.queries, child, sqlgen.OperationPhaseHeld, string(model.ReasonResultUnknown)); err != nil {
			return err
		}
	case release.state.Run.Current != nil:
		if err := tx.store.publishRolloutStep(ctx, tx.raw, child, 1); err != nil {
			return err
		}
	default:
		if effect == releases.Failed {
			phase = sqlgen.OperationPhaseFailed
		}
		if err := settleStep(ctx, tx.queries, child, phase, ""); err != nil {
			return err
		}
		status, err := tx.store.lockOperation(ctx, tx.queries, parent)
		if err != nil || status.Phase != sqlgen.OperationPhaseHeld || status.Reason.String != string(model.ReasonRiskEscalated) {
			return errcode.New(errcode.WORK002, err)
		}
		if err := settleStep(ctx, tx.queries, parent, sqlgen.OperationPhaseShift, ""); err != nil {
			return err
		}
		if err := enqueueNextRollout(ctx, tx, &release.state, parent); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(release.state)
	if err != nil {
		return err
	}
	return tx.writeRollout(ctx, release.position, release.app, release.state, payload)
}

func (release *rolloutReceipt) advance(ctx context.Context, tx *tenantTx, key ports.StepKey,
	cmd releases.Command, result releases.Result,
) (work.StepNumber, error) {
	logical, _, _ := work.DockerPullStep(key.Step)
	if cmd.Token.Target.Kind == work.RuntimeDocker && cmd.Token.Phase == releases.Shift && result.Effect == releases.Succeeded {
		var more bool
		var err error
		logical, more, err = tx.recordDockerRouteShift(ctx, key, cmd)
		if err != nil {
			return 0, err
		}
		if more {
			release.state.Run.Current.Receipt = nil
			release.state.Run.Current.RouteShiftIndex++
			return logical, nil
		}
	}
	if err := release.state.Record(result); err != nil {
		return 0, err
	}
	if cmd.Remove && result.Effect == releases.Succeeded {
		if err := tx.retireRemovedSlot(ctx, cmd); err != nil {
			return 0, err
		}
	}
	return logical + 1, nil
}

// retireRemovedSlot closes the assignment of a slot whose Drain the node
// completed, and releases its reservation, so the host can take a new slot. The
// slot must lie above the placement's replica count: a scale-down never retires
// a kept slot.
func (tx *tenantTx) retireRemovedSlot(ctx context.Context, cmd releases.Command) error {
	tag, err := tx.raw.Exec(ctx, `
WITH retired AS (
    UPDATE assignments a SET retired_at=statement_timestamp()
    FROM placements p
    WHERE (a.org_id,a.id,a.placement_id,a.target_id)=($1,$2,$3,$4) AND a.retired_at IS NULL
      AND (p.org_id,p.id)=(a.org_id,a.placement_id) AND a.slot > p.desired_replicas
    RETURNING a.org_id,a.target_id,a.reservation_id
)
UPDATE runtime_reservations r SET released_at=statement_timestamp()
FROM retired a WHERE (a.org_id,a.target_id,a.reservation_id)=(r.org_id,r.target_id,r.id) AND r.released_at IS NULL`,
		tx.org(), postgresID(cmd.Token.Resource.ID), postgresID(cmd.PlacementID), postgresID(cmd.Token.Target.TargetID))
	if err != nil {
		return databaseError("could not retire the removed Docker slot", err)
	}
	// Exactly one reservation must be released: any other count means the
	// slot was already retired or is not removable, which must not pass silently.
	return requireWrite(tag.RowsAffected(), nil)
}

func (release *rolloutReceipt) restartReceiptScope(tx *tenantTx) (tenantTx, error) {
	scope := tx.session.scope
	ref := scope.Ref()
	ref.ProjectID, ref.EnvironmentID = release.position.ProjectID.Bytes, release.position.EnvironmentID.Bytes
	target, err := model.NewTenantScope(scope.Subject(), work.ScopeEnvironment, ref)
	scoped := *tx
	scoped.session.scope = target
	return scoped, err
}

func enqueueNextRollout(ctx context.Context, tx *tenantTx, state *releases.State, completed ports.StepKey) error {
	return enqueueRolloutStep(ctx, tx, state, completed, completed.Step+1)
}

// enqueueRolloutStep queues the notice of the next command. A command out of
// the sequence of steps (a discard skipping the unissued ones, a reclaim in its
// own band, the Prepare that follows one) is driven by the step just before its
// own number.
func enqueueRolloutStep(ctx context.Context, tx *tenantTx, state *releases.State, completed ports.StepKey, step work.StepNumber) error {
	publish := tx.store.rolloutEnqueue
	if publish == nil || state.Run.Status != releases.Pending {
		return nil
	}
	if completed.Step >= math.MaxInt32 || step > math.MaxInt32 {
		return errcode.WORK001
	}
	cmd, pending, err := state.Next(work.ID(completed.OperationID))
	if err != nil || !pending {
		return err
	}
	if _, _, reclaimed := work.ParseDockerReclaimStep(completed.Step); cmd.Remove || cmd.Discard || cmd.Reclaim || reclaimed {
		step = cmd.Token.Sequence - 1
	}
	return tx.store.publishRolloutStep(ctx, tx.raw, completed, step)
}

func (store *Store) publishRolloutStep(ctx context.Context, tx pgx.Tx, completed ports.StepKey, step work.StepNumber) error {
	if store.rolloutEnqueue == nil {
		return nil
	}
	notice, err := (id.Random{}).New()
	if err != nil {
		return err
	}
	return databaseError("could not enqueue the next rollout stage", store.rolloutEnqueue(ctx, tx, ports.DispatchNotice{
		DispatchRef: ports.DispatchRef{OrganizationID: completed.OrganizationID, OutboxID: notice},
		OperationID: completed.OperationID, Step: step, TrustGeneration: completed.TrustGeneration,
	}))
}

func (release *rolloutReceipt) result(fence ports.LeaseFence, receipt ports.StepReceipt,
	target, agent work.ID, committedAt time.Time) (releases.Result, error) {
	cmd := release.state.Run.Current
	if cmd == nil || !release.matchesOperation(*cmd, fence.Key.OperationID) ||
		!matchesReceiptTarget(*cmd, target, agent) || !release.matches(*cmd, fence, receipt) {
		return releases.Result{}, errcode.AGENT003
	}
	var effect releases.Effect
	switch receipt.Result.Outcome {
	case runtime.OutcomeObserved:
		effect = releases.Succeeded
		if receipt.Result.Code != "" {
			effect = releases.Failed
		}
	case runtime.OutcomeRejected:
		effect = releases.Failed
	case runtime.OutcomeUnknown:
		effect = releases.Unknown
	default:
		return releases.Result{}, errcode.AGENT003
	}
	if cmd.Token.Phase == releases.Shift && cmd.RouteShiftIndex != 0 && effect == releases.Failed {
		// A rejected later route does not undo routes that already switched.
		effect = releases.Unknown
	}
	completed := receipt.Result.Outcome == runtime.OutcomeObserved && effect == releases.Failed
	return releases.Result{Token: cmd.Token, Effect: effect, ObservedAt: committedAt, Completed: completed}, nil
}

func (release *rolloutReceipt) matchesOperation(cmd releases.Command, operation model.OperationID) bool {
	if release.child {
		return cmd.Receipt != nil && cmd.Receipt.Operation == work.ID(operation)
	}
	return cmd.Token.OperationID == work.ID(operation) && (cmd.Receipt == nil || cmd.Receipt.Operation == (work.ID{}))
}

func (release *rolloutReceipt) matches(cmd releases.Command, fence ports.LeaseFence, receipt ports.StepReceipt) bool {
	if receipt.WorkDigest == (work.Digest{}) || receipt.WorkDigest != fence.WorkDigest {
		return false
	}
	if binding := cmd.Receipt; binding != nil {
		return fence.Key.Step == binding.Step && receipt.WorkDigest == binding.Digest && binding.RestartOrdinal == cmd.Ordinal &&
			receipt.Result.Resource.ID == binding.ResourceID &&
			(receipt.Result.Outcome != runtime.OutcomeObserved || receipt.Result.Resource.Generation == binding.Generation)
	}
	// Existing first-step intents may have been issued before the checkpoint recorded the binding.
	return !cmd.Restart && cmd.Token.Target.Kind == work.RuntimeDocker && cmd.Token.Sequence == 1 &&
		cmd.Token.Phase == releases.Prepare && fence.Key.Step == 0 && receipt.Result.Resource.ID == release.app
}

func matchesReceiptTarget(cmd releases.Command, target, agent work.ID) bool {
	if cmd.Token.Phase == releases.Shift && cmd.Receipt != nil {
		return cmd.Receipt.Target == target && cmd.Receipt.Agent == agent
	}
	return cmd.Token.Target.TargetID == target && cmd.Token.Target.AgentID == agent
}

func (tx *tenantTx) recordDockerRouteShift(ctx context.Context, key ports.StepKey, cmd releases.Command) (work.StepNumber, bool, error) {
	if cmd.Receipt == nil {
		return 0, false, errcode.AGENT003
	}
	logical := cmd.Token.Sequence - 1
	var more bool
	err := tx.raw.QueryRow(ctx, `
UPDATE routes r SET observed_generation=r.route_generation,last_probe_at=statement_timestamp()
FROM approved_docker_route_shifts approved
WHERE (approved.org_id,approved.operation_id,approved.placement_id,approved.route_id,approved.route_generation)=($1,$2,$3,$4,$5)
  AND (r.org_id,r.id,r.route_generation)=(approved.org_id,approved.route_id,approved.route_generation)
  AND approved.route_ordinal=$6 AND coalesce(approved.extra_step_no,$8::integer)=$7
RETURNING EXISTS (
    SELECT FROM approved_docker_route_shifts following
    WHERE (following.org_id,following.operation_id,following.placement_id)=(approved.org_id,approved.operation_id,approved.placement_id)
      AND following.route_ordinal=approved.route_ordinal+1
)`, tx.org(), postgresID(work.ID(key.OperationID)), postgresID(cmd.PlacementID), postgresID(cmd.Receipt.ResourceID),
		signedStepGeneration(uint64(cmd.Receipt.Generation)), signedStepNumber(cmd.RouteShiftIndex), signedStepNumber(uint32(key.Step)), signedStepNumber(uint32(logical))).
		Scan(&more)
	return logical, more, requiredLookupError(err)
}
