package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/releases"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ProductRolloutApplication resolves a release-backed deployment notice inside the worker tenant.
func (s *Store) ProductRolloutApplication(ctx context.Context, notice ports.DispatchNotice) (model.ScopeRef, work.ID, error) {
	var scope model.ScopeRef
	var app work.ID
	err := s.inWorkerTx(ctx, notice.OrganizationID, func(_ pgx.Tx, q *sqlgen.Queries) error {
		row, err := q.ReadProductRolloutApplication(ctx, sqlgen.ReadProductRolloutApplicationParams{
			OrgID: postgresID(notice.OrganizationID), ID: postgresID(work.ID(notice.OperationID)),
			InstallationID: postgresID(s.installation), TrustGeneration: signedStepGeneration(uint64(notice.TrustGeneration)),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return databaseError("could not resolve release-backed deployment", err)
		}
		scope = model.ScopeRef{InstallationID: s.installation, OrganizationID: notice.OrganizationID,
			ProjectID: row.ProjectID.Bytes, EnvironmentID: row.EnvironmentID.Bytes}
		app = row.SubjectID.Bytes
		return nil
	})
	return scope, app, err
}

func (s *Store) ApprovedRollout(ctx context.Context, scope model.TenantScope, app work.ID, op model.OperationID) (releases.Plan, error) {
	ref := scope.Ref()
	if s.role != Worker || scope.Kind() != work.ScopeEnvironment || scope.Subject().Kind() != model.SubjectSystem ||
		ref.InstallationID != s.installation || app == (work.ID{}) || op == (model.OperationID{}) {
		return releases.Plan{}, ErrTenantScope
	}
	var plan releases.Plan
	var held bool
	err := s.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
		result, err := tx.(*tenantTx).approvedRollout(ctx, ref, app, op)
		plan = result
		if errors.Is(err, errcode.WORK002) {
			held = true
			return nil
		}
		return err
	})
	if err == nil && held {
		err = errcode.WORK002
	}
	return plan, err
}

func (db *tenantTx) approvedRollout(ctx context.Context, ref model.ScopeRef, app work.ID, op model.OperationID) (releases.Plan, error) {
	params := sqlgen.LoadScopedHeldDeploymentParams{
		OrgID: db.org(), ID: postgresID(work.ID(op)), InstallationID: postgresID(ref.InstallationID),
		ProjectID: postgresID(ref.ProjectID), EnvironmentID: postgresID(ref.EnvironmentID),
	}
	row, err := db.loadScopedDeployment(ctx, params)
	if err != nil {
		return releases.Plan{}, lookupError(err)
	}
	if !row.AppliedReview || !rolloutApplicationMatches(row, app) || !model.OperationPhase(row.Phase).AllowsNewEffect() {
		return releases.Plan{}, errcode.PLAN003
	}
	if err := db.checkStageAuthority(ctx, ref, app, params, row); err != nil {
		return releases.Plan{}, err
	}
	if row.Action == string(deploy.RestartAction) {
		return db.approvedRestartRollout(ctx, ref, app, work.ID(op))
	}
	if !row.ReleaseID.Valid {
		return releases.Plan{}, errcode.PLAN003
	}
	accepted, err := db.queries.ReadReleases(ctx, sqlgen.ReadReleasesParams{
		OrgID: params.OrgID, ProjectID: params.ProjectID, EnvironmentID: params.EnvironmentID, ApplicationID: postgresID(app),
		RowID: row.ReleaseID, AsOf: timestamp(time.Now()), PageLimit: 1,
	})
	if err != nil {
		return releases.Plan{}, databaseError("could not read accepted release", err)
	}
	if len(accepted) != 1 || accepted[0].Generation <= 0 || !accepted[0].RevisionID.Valid {
		return releases.Plan{}, errcode.RES001
	}
	release := accepted[0]
	var revision deploy.Vector
	scale := row.Action == string(deploy.ScaleAction)
	retiring := scale && row.ActorKind == "system"
	if _, err := db.readRevisionVector(ctx, params.OrgID, postgresID(app), release.RevisionID, &revision, retiring); err != nil {
		return releases.Plan{}, err
	}
	selected := releases.Revision{ID: release.RevisionID.Bytes, Digest: revision.Image}
	lifecycle, err := db.approvedScaleLifecycle(ctx, row, app, selected)
	if err != nil {
		return releases.Plan{}, err
	}
	if retiring && (lifecycle == nil || !lifecycle.Stop) {
		return releases.Plan{}, errcode.PLAN003
	}
	deployments, err := db.approvedRolloutPlacements(ctx, params.OrgID, postgresID(app), row.ReleaseID, selected, scale, lifecycle)
	if err != nil {
		return releases.Plan{}, err
	}
	return releases.Plan{OperationID: work.ID(op), Generation: work.Generation(unsignedCounter(release.Generation)), Fence: work.ResourceFence(unsignedCounter(release.Generation)),
		Stop: lifecycle != nil && lifecycle.Stop, Resume: lifecycle != nil && !lifecycle.Stop,
		Rollback: row.Action == string(RollbackAction) || row.Action == string(deploy.ResolveHeldAction), Deployments: deployments}, nil
}

func (db *tenantTx) approvedScaleLifecycle(ctx context.Context, row sqlgen.LoadScopedHeldDeploymentRow, app work.ID, selected releases.Revision) (*dockerLifecycle, error) {
	if row.Action != string(deploy.ScaleAction) {
		return nil, nil
	}
	intent, err := decodeScaleLifecycle(row, selected)
	if err != nil {
		return nil, err
	}
	if intent.Lifecycle != nil {
		if err := db.checkDockerLifecycle(ctx, app, intent); err != nil {
			return nil, err
		}
	}
	return intent.Lifecycle, nil
}

func (s *Store) CheckProductRolloutStart(ctx context.Context, scope model.TenantScope, app work.ID, notice ports.DispatchNotice) error {
	ref := scope.Ref()
	if s.role != Worker || scope.Kind() != work.ScopeEnvironment || scope.Subject().Kind() != model.SubjectSystem ||
		ref.InstallationID != s.installation || notice.OrganizationID != ref.OrganizationID {
		return ErrTenantScope
	}
	var denied error
	err := s.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, raw ports.TenantTx) error {
		db := raw.(*tenantTx)
		key := ports.StepKey{OrganizationID: notice.OrganizationID, OperationID: notice.OperationID, TrustGeneration: notice.TrustGeneration}
		state, err := s.lockOperation(ctx, db.queries, key)
		if err != nil {
			return err
		}
		if err := runnableOperation(state); err != nil {
			return err
		}
		params := sqlgen.LoadScopedHeldDeploymentParams{
			OrgID: db.org(), ID: postgresID(work.ID(notice.OperationID)), InstallationID: postgresID(ref.InstallationID),
			ProjectID: postgresID(ref.ProjectID), EnvironmentID: postgresID(ref.EnvironmentID),
		}
		row, err := db.loadScopedDeployment(ctx, params)
		if err != nil {
			return lookupError(err)
		}
		if !row.AppliedReview || !rolloutApplicationMatches(row, app) {
			return errcode.PLAN003
		}
		err = db.checkStageAuthority(ctx, ref, app, params, row)
		if errors.Is(err, errcode.WORK002) {
			denied = err
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	return denied
}

// checkStageAuthority re-evaluates the authority a rollout stage starts with.
func (db *tenantTx) checkStageAuthority(ctx context.Context, ref model.ScopeRef, app work.ID,
	params sqlgen.LoadScopedHeldDeploymentParams, row sqlgen.LoadScopedHeldDeploymentRow) error {
	exempt, err := db.discardExempt(ctx, ref, app, params.ID.Bytes, row)
	if err != nil || exempt {
		return err
	}
	return db.checkRolloutAuthority(ctx, params, row)
}

// discardExempt reports that a stage-start hold does not apply because the run
// retires its own failed candidate. That retirement is a system compensation
// back to the last healthy state, so a revoked principal or disabled AI writes
// do not hold it (D-012, E2E-09 ruling); its signature rests on the original
// approval and the signer's discard evidence. A changed policy does not hold
// it either: the signer signs the retirement with the generation of the node's
// session (failed-candidate follow-up ruling R-1). The reclaim of an instance
// an earlier run left goes past the holds the same way (R-4). A regressed control-plane
// history and an unknown result still stop it, outside these holds.
func (db *tenantTx) discardExempt(ctx context.Context, ref model.ScopeRef, app, operation work.ID,
	row sqlgen.LoadScopedHeldDeploymentRow) (bool, error) {
	if !discardMaySkipHold(row) {
		return false, nil
	}
	state, err := db.readRolloutSnapshot(ctx, rolloutPosition(ref, app))
	return err == nil && discardingRun(state, operation), err
}

// discardMaySkipHold reports a stage-start hold a discarding run goes past:
// every authority hold, a changed policy included.
func discardMaySkipHold(row sqlgen.LoadScopedHeldDeploymentRow) bool {
	return rolloutHoldReason(row) != ""
}

// discardingRun reports that the operation's run is retiring its own failed
// candidate, or an instance an earlier run left, on a Docker target and waits
// on nothing else. The signer signs only a Docker retirement without the
// current authority, so a Kubernetes one stays held like any other stage.
func discardingRun(state releases.State, operation work.ID) bool {
	run := state.Run
	if run == nil || run.Plan.OperationID != operation || run.Status != releases.Pending ||
		run.CurrentTargetKind() != work.RuntimeDocker {
		return false
	}
	return run.Discarding || state.Reclaiming()
}

func (db *tenantTx) checkRolloutAuthority(ctx context.Context, params sqlgen.LoadScopedHeldDeploymentParams,
	row sqlgen.LoadScopedHeldDeploymentRow) error {
	reason := rolloutHoldReason(row)
	if reason == "" {
		return nil
	}
	effects, err := db.queries.HeldStepEffects(ctx, sqlgen.HeldStepEffectsParams{OrgID: params.OrgID, OperationID: params.ID})
	if err != nil {
		return databaseError("could not check unresolved rollout effects", err)
	}
	if effects.Unconfirmed {
		reason = model.ReasonResultUnknown
	}
	if err := holdRevokedRollout(ctx, db.queries, params, reason); err != nil {
		return err
	}
	return errcode.WORK002
}

func rolloutApplicationMatches(row sqlgen.LoadScopedHeldDeploymentRow, app work.ID) bool {
	if row.Action != string(deploy.ResolveHeldAction) {
		return row.SubjectID.Bytes == app
	}
	if !approvedHeldResolution(row, deploy.Rollback) || !row.ReleaseID.Valid {
		return false
	}
	var holds []deploymentHold
	return json.Unmarshal(row.SanitizedDiff, &holds) == nil && len(holds) == 1 &&
		holds[0].Rollback != nil && holds[0].Rollback.Application == app
}

func holdRevokedRollout(ctx context.Context, queries *sqlgen.Queries, params sqlgen.LoadScopedHeldDeploymentParams, reason model.OperationReason) error {
	err := queries.HoldRevokedRollout(ctx, sqlgen.HoldRevokedRolloutParams{
		OrgID: params.OrgID, ID: params.ID, Reason: pgtype.Text{String: string(reason), Valid: true},
	})
	return databaseError("could not hold unauthorized rollout", err)
}

func rolloutHoldReason(row sqlgen.LoadScopedHeldDeploymentRow) model.OperationReason {
	switch {
	case row.ActorKind == "ai" && row.AiWriteDisabled:
		return model.ReasonAIDisabled
	case row.PrincipalRevoked:
		return model.ReasonPrincipalRevoked
	case row.AcceptedPolicy != row.CurrentPolicy:
		return model.ReasonPolicyChanged
	default:
		return ""
	}
}

func (db *tenantTx) approvedRolloutPlacements(ctx context.Context, org, app, release pgtype.UUID,
	revision releases.Revision, scale bool, lifecycle *dockerLifecycle) ([]releases.Deployment, error) {
	selected, err := db.queries.ReadReleasePlacements(ctx, sqlgen.ReadReleasePlacementsParams{OrgID: org, ReleaseID: release})
	if err != nil {
		return nil, databaseError("could not find accepted release placements", err)
	}
	if len(selected) == 0 || scale && len(selected) != 1 {
		return nil, errcode.PLAN003
	}
	ids := make([]pgtype.UUID, len(selected))
	for i, p := range selected {
		ids[i] = p.PlacementID
	}
	placements, err := db.queries.ReadDeployPlacements(ctx, sqlgen.ReadDeployPlacementsParams{OrgID: org, ApplicationID: app, Ids: ids})
	if err != nil {
		return nil, databaseError("could not read accepted release placements", err)
	}
	if len(placements) != len(ids) {
		return nil, errcode.PLAN003
	}
	deployments := make([]releases.Deployment, len(placements))
	for i, p := range placements {
		targets, err := db.approvedRolloutTargets(ctx, org, release, p, scale, lifecycle)
		if err != nil {
			return nil, err
		}
		deployments[i] = releases.Deployment{PlacementID: p.ID.Bytes, Revision: revision, Targets: targets}
		if lifecycle != nil {
			deployments[i].RestartOrdinal = lifecycle.resumeOrdinal()
		} else if scale && p.GRuntime == "docker" {
			// New slots have no TargetState yet. Read their ordinal from the
			// same immutable approval as the worker and signer.
			var ordinal int64
			err := db.raw.QueryRow(ctx, `
SELECT CASE WHEN min(restart_ordinal)=max(restart_ordinal) THEN min(restart_ordinal) ELSE 0 END
FROM approved_docker_placement_members WHERE (org_id,operation_id,placement_id)=($1,$2,$3)`,
				org, release, p.ID).Scan(&ordinal)
			if err != nil {
				return nil, databaseError("could not read the approved Docker scale ordinal", err)
			}
			deployments[i].RestartOrdinal = unsignedCounter(ordinal)
		}
	}
	return deployments, nil
}

func (db *tenantTx) approvedRolloutTargets(ctx context.Context, org, release pgtype.UUID, p sqlgen.ReadDeployPlacementsRow,
	scale bool, lifecycle *dockerLifecycle) ([]releases.Target, error) {
	if lifecycle != nil && (!scale || p.GRuntime != "docker" || p.DesiredReplicas != lifecycle.Desired || p.ServerPin.Valid ||
		p.Availability != "replicated" || p.PGeneration != int64(lifecycle.Generation+1)) {
		return nil, errcode.PLAN003
	}
	kind := work.RuntimeDocker
	switch p.GRuntime {
	case "docker":
	case "kubernetes":
		kind = work.RuntimeKubernetes
	default:
		return nil, errcode.RUN001
	}
	agents, err := db.queries.ReadDeployTargetVersions(ctx, sqlgen.ReadDeployTargetVersionsParams{OrgID: org, Groups: []pgtype.UUID{p.GroupID}})
	if err != nil {
		return nil, databaseError("could not find eligible release agents", err)
	}
	active := make(map[work.ID]work.ID, len(agents))
	for _, a := range agents {
		if active[a.ID.Bytes] != (work.ID{}) {
			return nil, errcode.RES002
		}
		active[a.ID.Bytes] = a.AgentID.Bytes
	}
	if kind == work.RuntimeKubernetes {
		// A cluster placement has no host assignment. Its one connector is the target.
		if p.DesiredReplicas < 1 || p.DesiredReplicas > work.MaxKubernetesReplicas || len(agents) != 1 {
			return nil, errcode.PLAN003
		}
		return []releases.Target{{ResourceID: p.ID.Bytes, Exclusive: p.Availability != "replicated",
			Ref: work.TargetRef{Kind: kind, TargetID: agents[0].ID.Bytes, AgentID: agents[0].AgentID.Bytes}}}, nil
	}
	return db.approvedDockerTargets(ctx, org, release, p, scale, lifecycle, active)
}

func (db *tenantTx) approvedDockerTargets(ctx context.Context, org, release pgtype.UUID, p sqlgen.ReadDeployPlacementsRow,
	scale bool, lifecycle *dockerLifecycle, active map[work.ID]work.ID) ([]releases.Target, error) {
	slots, err := db.queries.ReadAssignmentReservations(ctx, sqlgen.ReadAssignmentReservationsParams{OrgID: org, PlacementID: p.ID})
	if err != nil {
		return nil, databaseError("could not find release reservations", err)
	}
	if p.DesiredReplicas == 0 && (lifecycle == nil || !lifecycle.Stop) ||
		!removedSlotsAllowed(len(slots), int(p.DesiredReplicas), scale, p.Availability) {
		return nil, errcode.PLAN003
	}
	if !validScaleSlots(slots, p.DesiredReplicas) {
		return nil, errcode.PLAN003
	}
	result, err := rolloutDockerSlots(slots, active, p)
	if err != nil {
		return nil, err
	}
	if lifecycle != nil {
		members, err := db.approvedLifecycleMembers(ctx, release, p.ID)
		if err != nil {
			return nil, err
		}
		if err := lifecycle.checkApprovedSlots(slots, result, members); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func rolloutDockerSlots(slots []sqlgen.ReadAssignmentReservationsRow, active map[work.ID]work.ID, p sqlgen.ReadDeployPlacementsRow) ([]releases.Target, error) {
	var previous int32
	result := make([]releases.Target, len(slots))
	for i, slot := range slots {
		agent := active[slot.TargetID.Bytes]
		if agent == (work.ID{}) || !slot.ID.Valid {
			return nil, errcode.PLAN003
		}
		result[i] = releases.Target{ResourceID: slot.ID.Bytes, HostID: slot.ServerID.Bytes,
			RemovalGap: work.StepNumber(unsignedStepNumber(slot.Slot - previous - 1)),
			Exclusive:  p.Availability != "replicated", Removed: i >= int(p.DesiredReplicas),
			Ref: work.TargetRef{Kind: work.RuntimeDocker, TargetID: slot.TargetID.Bytes, AgentID: agent}}
		previous = slot.Slot
	}
	return result, nil
}

// removedSlotsAllowed accepts one active slot per replica. A scale plan of a
// replicated placement may also name active slots above its replica count: the
// rollout retires them after the kept slots shift (docker-scale-down ruling).
// Slots arrive in slot order, so the removed ones are the highest.
func removedSlotsAllowed(active, desired int, scale bool, availability string) bool {
	return active > 0 && desired >= 0 && (active == desired || scale && availability == "replicated" && active > desired)
}

// The kept slots must be 1..desired. A retry can have gaps above them
// where an earlier operation already retired a slot.
func validScaleSlots(slots []sqlgen.ReadAssignmentReservationsRow, desired int32) bool {
	if len(slots) == 0 || desired < 0 {
		return false
	}
	var previous int32
	for i, slot := range slots {
		if slot.Slot <= previous || slot.Slot > maxInitialDockerReplicas || (i < int(desired) && int(slot.Slot) != i+1) {
			return false
		}
		previous = slot.Slot
	}
	return len(slots) >= int(desired)
}
