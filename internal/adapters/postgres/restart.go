package postgres

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// IssueRestartOrdinal reserves the next reviewed ordinal in the acceptance transaction.
func (s *Store) IssueRestartOrdinal(ctx context.Context, transaction ports.TenantTx, app, placement work.ID, generation work.Generation, issued uint64) (uint64, error) {
	tx, _, err := s.restartTransaction(transaction, API)
	if err != nil {
		return 0, err
	}
	if _, err := tx.lockApplicationGeneration(ctx, app); err != nil {
		return 0, err
	}
	if err := tx.checkApplicationIdle(ctx, app, true); err != nil {
		return 0, err
	}
	return s.issueRestartOrdinal(ctx, transaction, app, placement, generation, issued)
}

func (s *Store) issueRestartOrdinal(ctx context.Context, transaction ports.TenantTx, app, placement work.ID,
	generation work.Generation, issued uint64) (uint64, error) {
	tx, scope, err := s.restartTransaction(transaction, API)
	if err != nil {
		return 0, err
	}
	if app == (work.ID{}) || placement == (work.ID{}) || generation == 0 || generation > math.MaxInt64 || issued >= math.MaxInt64 {
		return 0, errcode.REQ006
	}
	ordinal, err := tx.queries.IssueRestartOrdinal(ctx, sqlgen.IssueRestartOrdinalParams{
		OrgID: tx.org(), ProjectID: postgresID(scope.ProjectID), EnvironmentID: postgresID(scope.EnvironmentID),
		ApplicationID: postgresID(app), PlacementID: postgresID(placement),
		Generation: signedStepGeneration(uint64(generation)), PreviousOrdinal: signedStepGeneration(issued),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errcode.PLAN003
	}
	return unsignedCounter(ordinal), databaseError("could not issue restart ordinal", err)
}

type RestartObservation struct {
	Application, Placement, Release, Target, Revision work.ID
	Generation                                        work.Generation
	Previous, Ordinal                                 uint64
	ObservedAt                                        time.Time
}

// RecordRestartOrdinal records the new instance only after successful, verified work.
func (s *Store) RecordRestartOrdinal(ctx context.Context, transaction ports.TenantTx, observed RestartObservation) error {
	tx, scope, err := s.restartTransaction(transaction, Worker)
	if err != nil {
		return err
	}
	if observed.Application == (work.ID{}) || observed.Placement == (work.ID{}) || observed.Release == (work.ID{}) ||
		observed.Target == (work.ID{}) || observed.Revision == (work.ID{}) || observed.Generation == 0 ||
		observed.Generation > math.MaxInt64 || observed.Ordinal <= observed.Previous || observed.Ordinal > math.MaxInt64 || observed.ObservedAt.IsZero() {
		return errcode.REQ006
	}
	return requireWrite(tx.queries.RecordRestartOrdinal(ctx, sqlgen.RecordRestartOrdinalParams{
		OrgID: tx.org(), ProjectID: postgresID(scope.ProjectID), EnvironmentID: postgresID(scope.EnvironmentID),
		ApplicationID: postgresID(observed.Application), PlacementID: postgresID(observed.Placement),
		ReleaseID: postgresID(observed.Release), TargetID: postgresID(observed.Target), RevisionID: postgresID(observed.Revision),
		Generation: signedStepGeneration(uint64(observed.Generation)), RestartOrdinal: signedStepGeneration(observed.Ordinal),
		PreviousOrdinal: signedStepGeneration(observed.Previous),
		ObservedAt:      timestamp(observed.ObservedAt),
	}))
}

func (s *Store) restartTransaction(transaction ports.TenantTx, role Role) (*tenantTx, model.ScopeRef, error) {
	tx, ok := transaction.(*tenantTx)
	if !ok || tx.store != s || s.role != role || tx.session.scope.Kind() != work.ScopeEnvironment {
		return nil, model.ScopeRef{}, ErrTenantScope
	}
	return tx, tx.session.scope.Ref(), nil
}

var _ deploy.RestartRows = DeploymentStore{}

func (DeploymentStore) ResolveRestart(ctx context.Context, transaction ports.TenantTx, resource ports.ScopedResource,
	request deploy.RestartRequest) ([]deploy.RestartTarget, error) {
	tx, err := deployTx(transaction, resource.Scope)
	if err != nil {
		return nil, err
	}
	ref, app := resource.Scope, postgresID(resource.Resource.ID)
	row, err := tx.queries.LockDeployApplication(ctx, sqlgen.LockDeployApplicationParams{
		OrgID: tx.org(), ProjectID: postgresID(ref.ProjectID), EnvironmentID: postgresID(ref.EnvironmentID), ID: app,
	})
	if err != nil {
		return nil, lookupError(err)
	}
	if work.Generation(unsignedCounter(row.Generation)) != request.BaseGeneration {
		return nil, errcode.PLAN003
	}
	var placement pgtype.UUID
	if request.PlacementRef != nil {
		placement = postgresID(*request.PlacementRef)
	}
	targets, err := tx.queries.ReadRestartTargets(ctx, sqlgen.ReadRestartTargetsParams{
		OrgID: tx.org(), ProjectID: postgresID(ref.ProjectID), EnvironmentID: postgresID(ref.EnvironmentID),
		ApplicationID: app, PlacementID: placement, ServiceName: request.Service,
	})
	if err != nil {
		return nil, databaseError("could not resolve serving restart targets", err)
	}
	targets, err = tx.servingRestartTargets(ctx, resource.Resource.ID, targets)
	if err != nil {
		return nil, err
	}
	result := make([]deploy.RestartTarget, 0, len(targets))
	tx.restartGenerations = make(map[work.ID]work.Generation, len(targets))
	for _, target := range targets {
		kind := work.RuntimeDocker
		switch target.GRuntime {
		case "docker":
		case "kubernetes":
			kind = work.RuntimeKubernetes
		default:
			return nil, errcode.RUN001
		}
		if target.DesiredReplicas < 0 || target.PGeneration <= 0 || target.PIssuedRestartOrdinal < 0 || target.StAppliedRestartOrdinal < 0 {
			return nil, errcode.PLATFORM001
		}
		result = append(result, deploy.RestartTarget{
			Placement: target.PlacementID.Bytes, Target: target.TargetID.Bytes, Revision: target.ServingRevisionID.Bytes,
			Service: target.ServiceName, Replicas: uint32(target.DesiredReplicas), Runtime: kind, Availability: target.Availability,
			IssuedOrdinal: uint64(target.PIssuedRestartOrdinal), AppliedOrdinal: uint64(target.StAppliedRestartOrdinal),
			FixedPort: target.FixedPort, SingleWriter: target.HasVolume, SupportsRestart: target.RestartCapable,
		})
		tx.restartGenerations[target.PlacementID.Bytes] = work.Generation(target.PGeneration)
	}
	tx.restartReview, err = deploy.AnalyzeRestart(request, result)
	if err != nil {
		return nil, err
	}
	if err := tx.checkRestartPull(ctx, resource.Resource.ID, tx.restartReview); err != nil {
		return nil, err
	}
	if err := tx.checkRestartReplicas(ctx, app, placement, request.Service, tx.restartReview); err != nil {
		return nil, err
	}
	return result, nil
}

// A Docker placement reduced to one replica can still have historical
// Ready rows for removed hosts. Use the same current targets as the worker,
// preserving older single-host deployments without a rollout checkpoint.
func (tx *tenantTx) servingRestartTargets(ctx context.Context, app work.ID, targets []sqlgen.ReadRestartTargetsRow) ([]sqlgen.ReadRestartTargetsRow, error) {
	single := func(t sqlgen.ReadRestartTargetsRow) bool {
		return t.GRuntime == "docker" && t.Availability == "replicated" && t.DesiredReplicas == 1
	}
	if !slices.ContainsFunc(targets, single) {
		return targets, nil
	}
	state, err := tx.readRolloutSnapshot(ctx, rolloutPosition(tx.session.scope.Ref(), app))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(targets, func(t sqlgen.ReadRestartTargetsRow) bool {
		active := state.Placements[t.PlacementID.Bytes].Targets
		_, present := active[t.TargetID.Bytes]
		return single(t) && len(active) != 0 && !present
	}), nil
}

func (DeploymentStore) AcceptRestart(ctx context.Context, transaction ports.TenantTx, plan model.ChangePlan,
	resource ports.ScopedResource, review deploy.RestartReview) error {
	tx, err := deployTx(transaction, resource.Scope)
	if err != nil || len(review.Changes) == 0 || len(review.Changes) > 500 {
		return errcode.PLAN003
	}
	if err := tx.checkApplicationPlanIdle(ctx, resource.Resource.ID, plan.ID, true); err != nil {
		return err
	}
	issued := make(map[work.ID]uint64)
	for _, change := range review.Changes {
		if change.After <= change.Before || change.After > math.MaxInt64 {
			return errcode.RUN002
		}
		if previous, found := issued[change.Placement]; found {
			if previous != change.After {
				return errcode.PLAN003
			}
			continue
		}
		ordinal, err := tx.store.issueRestartOrdinal(ctx, transaction, resource.Resource.ID, change.Placement,
			tx.restartGenerations[change.Placement], change.After-1)
		if err != nil {
			return err
		}
		issued[change.Placement] = ordinal
	}
	var step int32
	for _, change := range review.Changes {
		_, err := tx.raw.Exec(ctx, `
INSERT INTO approved_restart_steps (org_id, plan_id, plan_digest, step_no, placement_id, target_id, revision_id,
    previous_ordinal, issued_ordinal, interrupts) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			tx.org(), postgresID(work.ID(plan.ID)), plan.Digest[:], step,
			postgresID(change.Placement), postgresID(change.Target), postgresID(change.Revision),
			signedStepGeneration(change.Before), signedStepGeneration(change.After), change.Interruption != "")
		if err != nil {
			return databaseError("could not record approved restart stage", err)
		}
		step++
	}
	op, err := tx.queries.ReadReleaseForOperation(ctx, sqlgen.ReadReleaseForOperationParams{OrgID: tx.org(), PlanID: postgresID(work.ID(plan.ID))})
	if err != nil {
		return rowError("could not load restart operation", err)
	}
	// The route query selects each placement once with ANY. Reserve extra
	// route step numbers beyond every target, including repeated placements.
	placements := make([]pgtype.UUID, 0, len(review.Changes))
	for _, change := range review.Changes {
		placements = append(placements, postgresID(change.Placement))
	}
	return tx.approveDockerRouteShift(ctx, postgresID(resource.Resource.ID), op.ID, placements)
}

// A placement with no ready targets disappears from ReadRestartTargets.
// Include it in the completeness check before issuing any ordinal.
func (tx *tenantTx) checkRestartReplicas(ctx context.Context, app, selected pgtype.UUID, service string, review deploy.RestartReview) error {
	changes := make(map[work.ID]deploy.RestartChange)
	for _, change := range review.Changes {
		if change.Replicas > 1 {
			changes[change.Placement] = change
		}
	}
	var count int
	if err := tx.raw.QueryRow(ctx, `SELECT count(*) FROM placements p
		JOIN services s ON (s.org_id,s.id)=(p.org_id,p.service_id)
		WHERE (p.org_id,p.application_id)=($1,$2) AND p.desired_replicas>1
		  AND ($3::uuid IS NULL OR p.id=$3) AND ($4::text='' OR s.name=$4)`, tx.org(), app, selected, service).Scan(&count); err != nil {
		return databaseError("could not count replicated restart placements", err)
	}
	if count != len(changes) {
		return errcode.RES002
	}
	for placement, change := range changes {
		if err := tx.checkRestartBinding(ctx, app, placement, change); err != nil {
			return err
		}
	}
	return nil
}
func (tx *tenantTx) checkRestartBinding(ctx context.Context, app pgtype.UUID, placement work.ID, change deploy.RestartChange) error {
	binding, err := tx.queries.ReadLiveScaleBoundary(ctx, sqlgen.ReadLiveScaleBoundaryParams{
		OrgID: tx.org(), AppID: app, PlacementID: postgresID(placement),
	})
	if err != nil {
		return unknownOperation(err)
	}
	if binding.Revision.Bytes != change.Revision || binding.Mounted || binding.ServerPin.Valid || binding.Availability != "replicated" {
		return errcode.RES002
	}
	switch binding.Runtime {
	case "docker":
		if change.Replicas > maxInitialDockerReplicas || binding.ReadyTargets < int64(change.Replicas) {
			return errcode.RUN001
		}
		return tx.requireReplicableRoutes(ctx, placement)
	case "kubernetes":
		if binding.ReadyTargets != 1 || binding.HasSecrets {
			return errcode.RUN001
		}
	default:
		return errcode.RUN001
	}
	return nil
}
