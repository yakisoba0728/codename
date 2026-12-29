package postgres

import (
	"context"
	"math"

	"github.com/codename-dev/codename/internal/domain/inventory"
	"github.com/codename-dev/codename/internal/domain/placement"
	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// A release reselecting a serving revision keeps that target's applied instance.
// Pin it at acceptance: the last issued restart might have failed, and the target
// projection changes while the worker and signer process the release.
func (db *tenantTx) approveDockerPlacementMembers(ctx context.Context, operation pgtype.UUID, app work.ID, intent deploymentIntent) error {
	state, err := db.readRolloutSnapshot(ctx, rolloutPosition(db.session.scope.Ref(), app))
	if err != nil {
		return err
	}
	var placements, targets []pgtype.UUID
	var ordinals []int64
	for _, placement := range intent.Placements {
		for target, current := range state.Placements[placement.Bytes].Targets {
			if current.Target.Ref.Kind != work.RuntimeDocker || current.Serving.ID != intent.Revision {
				continue
			}
			if current.AppliedOrdinal > math.MaxInt64 {
				return errcode.RUN002
			}
			placements = append(placements, placement)
			targets = append(targets, postgresID(target))
			ordinals = append(ordinals, int64(current.AppliedOrdinal))
		}
	}
	// A returning slot inherits a completed placement restart, never an
	// issued-but-unapplied ordinal. Keep zero in the set so a partial restart
	// cannot supply a new slot with an ordinal only some targets applied.
	_, err = db.raw.Exec(ctx, `
WITH serving AS (
    SELECT * FROM unnest($3::uuid[], $4::uuid[], $5::bigint[]) AS member(placement_id,target_id,ordinal)
), uniform AS (
    SELECT placement_id,min(ordinal) AS ordinal FROM serving
    GROUP BY placement_id HAVING min(ordinal)=max(ordinal)
)
INSERT INTO approved_docker_placement_members (org_id,operation_id,placement_id,group_generation,target_id,target_generation,agent_id,enrollment_generation,restart_ordinal)
SELECT rp.org_id,rp.release_id,p.id,g.generation,t.id,t.generation,a.id,a.enrollment_generation,
       coalesce(serving.ordinal,nullif($6::bigint,0),uniform.ordinal,0)
FROM release_placements rp
JOIN placements p ON (p.org_id,p.id)=(rp.org_id,rp.placement_id)
JOIN placement_groups g ON (g.org_id,g.id)=(p.org_id,p.group_id)
JOIN placement_group_targets m ON (m.org_id,m.group_id)=(g.org_id,g.id)
JOIN targets t ON (t.org_id,t.id)=(m.org_id,m.target_id)
JOIN agents a ON (a.org_id,a.target_id)=(t.org_id,t.id)
JOIN operations o ON (o.org_id,o.id)=(rp.org_id,rp.release_id)
LEFT JOIN serving ON (serving.placement_id,serving.target_id)=(p.id,t.id)
LEFT JOIN uniform ON uniform.placement_id=p.id AND o.action='planAppScale'
WHERE rp.org_id=$1 AND rp.release_id=$2 AND g.runtime='docker' AND t.runtime='docker'
    AND ($6::bigint=0 OR (o.action='planAppScale' AND p.issued_restart_ordinal=$6 AND p.desired_replicas>0))
    AND a.approved_at IS NOT NULL AND a.revoked_at IS NULL AND a.trust_generation=o.trust_generation
    AND a.approved_roles=ARRAY['workload']::agent_role[]`, db.org(), operation, placements, targets, ordinals,
		signedStepGeneration(intent.Lifecycle.resumeOrdinal()))
	return databaseError("could not record approved Docker placement members", err)
}

const dockerReservationSupported = dockerReservationShape + ` AND (` + dockerReservationEnvironmentPredicate + `)`

const dockerReservationShape = `(` + dockerRevisionVolumes + `)
       AND (` + dockerRevisionNetwork + `)
       AND NOT EXISTS (
           SELECT FROM jsonb_array_elements(revision.immutable_spec->'placements') declared
           WHERE declared->>'name'=placement.name::text AND declared->'scheduling' ? 'require'
       )`

type initialDockerPlacement struct {
	id, pin   work.ID
	replicas  int32
	supported bool
	scaleUp   bool
}

// maxInitialDockerReplicas bounds one placement's first reservation. Every
// slot takes a distinct workload host, so the bound follows the group size.
const maxInitialDockerReplicas = 32

// EnsureDockerRolloutReservations reserves missing slots before loading rollout
// targets. A placement without slots reserves all of its replicas at once, one
// distinct approved workload host per slot. A scaled-up placement keeps its
// active slots and places each new slot on a host that holds none (D-012).
// Existing assignments stay put across deploy, rollback and restart.
func (s *Store) EnsureDockerRolloutReservations(ctx context.Context, scope model.TenantScope, app work.ID, operation model.OperationID) error {
	var missing []initialDockerPlacement
	err := s.InTenantTx(ctx, scope, ports.ReadOnly, func(ctx context.Context, raw ports.TenantTx) error {
		db := raw.(*tenantTx)
		var err error
		missing, err = db.missingDockerPlacements(ctx, app, operation)
		return err
	})
	if err != nil {
		return err
	}
	for _, target := range missing {
		if !target.reservable() {
			return errcode.RUN002
		}
		if err := s.reserveInitialDockerSlot(ctx, scope, operation, target); err != nil {
			return err
		}
	}
	return nil
}

func (p initialDockerPlacement) reservable() bool {
	if !p.supported || p.replicas < 1 || p.replicas > maxInitialDockerReplicas {
		return false
	}
	// A pinned placement names one host, so it cannot hold more than one slot.
	return p.replicas == 1 || p.pin == (work.ID{})
}

func (db *tenantTx) missingDockerPlacements(ctx context.Context, app work.ID, op model.OperationID) ([]initialDockerPlacement, error) {
	ref := db.session.scope.Ref()
	operation := postgresID(work.ID(op))
	row, err := db.loadScopedDeployment(ctx, sqlgen.LoadScopedHeldDeploymentParams{
		OrgID: db.org(), ID: operation, InstallationID: postgresID(ref.InstallationID),
		ProjectID: postgresID(ref.ProjectID), EnvironmentID: postgresID(ref.EnvironmentID),
	})
	if err != nil {
		return nil, requiredLookupError(err)
	}
	if !row.ReleaseID.Valid || !model.OperationPhase(row.Phase).AllowsNewEffect() {
		return nil, nil
	}
	if !row.AppliedReview || !rolloutApplicationMatches(row, app) {
		return nil, errcode.PLAN003
	}
	if rolloutHoldReason(row) != "" {
		// A run retiring its failed candidate reserves nothing new.
		exempt, err := db.discardExempt(ctx, ref, app, work.ID(op), row)
		if err != nil || exempt {
			return nil, err
		}
		return nil, errcode.PLAN003
	}
	rows, err := db.raw.Query(ctx, `
SELECT placement.id,placement.server_pin,placement.desired_replicas,
       `+dockerReservationSupported+`
       -- Extra route work has no slot, so a replicated placement allows none.
       AND (placement.desired_replicas = 1 OR NOT EXISTS (
           SELECT FROM approved_docker_route_shifts extra
           WHERE (extra.org_id,extra.operation_id,extra.placement_id)=(rp.org_id,$3,placement.id)
             AND extra.extra_step_no IS NOT NULL
       )) AS supported, `+revisionReadiness+`, application.name::text, service.name::text,
       revision.immutable_spec->'services'->service.name::text
FROM release_placements rp
JOIN releases rls ON (rls.org_id,rls.id)=(rp.org_id,rp.release_id)
JOIN revisions revision ON (revision.org_id,revision.id)=(rls.org_id,rls.revision_id)
JOIN applications application ON (application.org_id,application.id)=(revision.org_id,revision.application_id)
JOIN placements placement ON (placement.org_id,placement.id)=(rp.org_id,rp.placement_id)
JOIN placement_groups g ON (g.org_id,g.id)=(placement.org_id,placement.group_id)
JOIN services service ON (service.org_id,service.id)=(placement.org_id,placement.service_id)
WHERE rp.org_id=$1 AND rp.release_id=$2 AND g.runtime='docker'
  -- A scale-up keeps the active slots and reserves only the missing ones.
  AND (SELECT count(*) FROM assignments a WHERE (a.org_id,a.placement_id)=(placement.org_id,placement.id) AND a.retired_at IS NULL) < placement.desired_replicas
ORDER BY placement.id`, db.org(), row.ReleaseID, operation)
	if err != nil {
		return nil, databaseError("could not read unassigned Docker placements", err)
	}
	result, err := pgx.CollectRows(rows, func(record pgx.CollectableRow) (initialDockerPlacement, error) {
		item := initialDockerPlacement{scaleUp: row.Action == string(deploy.ScaleAction)}
		var p, pin pgtype.UUID
		var checks, serviceSpec []byte
		var application, service string
		err := record.Scan(&p, &pin, &item.replicas, &item.supported, &checks, &application, &service, &serviceSpec)
		stack, valid := work.DockerStackSpec(application, service, serviceSpec)
		if !valid || (stack.Networked() || stack.Database != "") && (!pin.Valid || item.replicas != 1) {
			item.supported = false
		}
		if _, checkErr := revisionHTTPReadiness(checks); checkErr != nil {
			item.supported = false
		}
		item.id, item.pin = p.Bytes, pin.Bytes
		return item, err
	})
	return result, databaseError("could not read unassigned Docker placements", err)
}

func (s *Store) reserveInitialDockerSlot(ctx context.Context, scope model.TenantScope, op model.OperationID, selected initialDockerPlacement) error {
	if selected.replicas < 1 || !selected.reservable() {
		return errcode.RUN002
	}
	replicas := uint32(selected.replicas)
	store := ReservationStore{Store: s, IDs: id.Random{}, Capacity: func(ctx context.Context, tx ports.TenantTx, group work.ID) ([]placement.Candidate, error) {
		return tx.(*tenantTx).dockerReservationCandidates(ctx, op, selected.id, group)
	}}
	_, err := store.Reserve(ctx, scope, op, selected.id, func(snapshot placement.Snapshot) (placement.Plan, error) {
		request := placement.Request{PlacementID: selected.id, Runtime: work.RuntimeDocker, Replicas: replicas,
			ServerPin: selected.pin, ScaleUp: selected.scaleUp}
		return placement.Resolve(request, snapshot)
	})
	return err
}

func (db *tenantTx) dockerReservationCandidates(ctx context.Context, op model.OperationID, placementID, group work.ID) ([]placement.Candidate, error) {
	rows, err := db.raw.Query(ctx, `
SELECT t.id, t.server_id, a.id
FROM approved_docker_placement_members approved
JOIN placement_groups g ON (g.org_id,g.id,g.generation)=(approved.org_id,$4,approved.group_generation)
JOIN placement_group_targets m ON (m.org_id,m.group_id,m.target_id)=(g.org_id,g.id,approved.target_id)
JOIN targets t ON (t.org_id,t.id,t.generation)=(m.org_id,m.target_id,approved.target_generation)
JOIN servers host ON (host.org_id,host.id)=(t.org_id,t.server_id)
JOIN operations o ON (o.org_id,o.id)=(approved.org_id,approved.operation_id)
JOIN agents a ON (a.org_id,a.id,a.target_id,a.enrollment_generation,a.trust_generation)
       =(approved.org_id,approved.agent_id,t.id,approved.enrollment_generation,o.trust_generation)
JOIN agent_progress_checkpoints c ON (c.org_id,c.agent_id,c.enrollment_generation,c.trust_generation)
       =(a.org_id,a.id,a.enrollment_generation,a.trust_generation)
WHERE approved.org_id=$1 AND approved.operation_id=$2 AND approved.placement_id=$3
  AND c.docker_workload_capable AND c.docker_workload_lease_until > statement_timestamp() AND c.active_session_id IS NOT NULL
  AND (c.docker_volume_capable OR NOT EXISTS (
      SELECT FROM placements p JOIN service_volume_mounts v ON (v.org_id,v.service_id)=(p.org_id,p.service_id)
      WHERE (p.org_id,p.id)=(approved.org_id,approved.placement_id)
  ))
  AND host.decommissioned_at IS NULL AND NOT host.isolation_degraded AND host.roles @> ARRAY['workload']::agent_role[]
  AND a.approved_at IS NOT NULL AND a.revoked_at IS NULL AND a.approved_roles=ARRAY['workload']::agent_role[]`,
		db.org(), postgresID(work.ID(op)), postgresID(placementID), postgresID(group))
	if err != nil {
		return nil, databaseError("could not read Docker reservation candidates", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (placement.Candidate, error) {
		var target, server, agent pgtype.UUID
		err := row.Scan(&target, &server, &agent)
		return placement.Candidate{
			Eligible: true, CapacityUnverified: true,
			Target: inventory.Target{NodeID: server.Bytes, Ref: work.TargetRef{Kind: work.RuntimeDocker, TargetID: target.Bytes, AgentID: agent.Bytes},
				Capabilities: runtime.CapabilitySet{Runtime: work.RuntimeDocker, Version: work.DockerRevisionCapability}},
		}, err
	})
	return result, databaseError("could not read Docker reservation candidates", err)
}

// A Git deployment already has completed builder steps when it first asks
// for a workload slot. A pending step or any non-builder work still prevents
// the "never started" classification.
const onlyCompletedBuildSteps = `NOT EXISTS (
    SELECT FROM operation_steps s
    WHERE (s.org_id,s.operation_id)=(launched.org_id,launched.id)
      AND (s.completed_at IS NULL OR launched.action<>'planAppDeploy'
        OR NOT EXISTS (
          SELECT FROM step_signing_intents intent
          WHERE (intent.org_id,intent.operation_id,intent.step_no,intent.attempt,intent.agent_id)=
                (s.org_id,s.operation_id,s.step_no,s.attempt,s.agent_id)
            AND intent.role='builder' AND intent.authorized_action IN ('RunBuild','DeliverSecret')
        ))
)`

// RejectUnplacedDockerRollout makes a placement refusal visible without
// changing an operation that has already sent runtime work.
func (s *Store) RejectUnplacedDockerRollout(ctx context.Context, scope model.TenantScope, op model.OperationID) error {
	return s.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
		db := tx.(*tenantTx)
		_, err := db.raw.Exec(ctx, `
WITH refused AS (
    UPDATE operations launched SET phase='Failed',failure_class=$3,finished_at=statement_timestamp()
    WHERE launched.org_id=$1 AND launched.id=$2 AND launched.release_id IS NOT NULL AND launched.phase IN ('Queued','Resolve','Publish')
      AND launched.finished_at IS NULL AND launched.cancel_requested_at IS NULL
      AND `+onlyCompletedBuildSteps+`
    RETURNING org_id, release_id
)
UPDATE releases r SET phase='Degraded' FROM refused
WHERE (r.org_id,r.id)=(refused.org_id,refused.release_id)`,
			db.org(), postgresID(work.ID(op)), model.FailureResourceUnavailable)
		return databaseError("could not record Docker placement refusal", err)
	})
}
