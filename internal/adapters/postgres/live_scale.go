package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func prepareLiveScale(ctx context.Context, tx *tenantTx, evaluation *PlanEvaluation, fence *hierarchyFingerprint,
	input hierarchyInput, replicas int32) error {
	app := evaluation.Resource.Resource.ID
	ref := evaluation.Resource.Scope
	position := rolloutPosition(ref, app)
	if err := tx.queries.LockReleaseApplication(ctx, ref.OrganizationID.String()+"/"+position.Source); err != nil {
		return lookupError(err)
	}
	placement, err := tx.queries.ReadLiveScaleBoundary(ctx, sqlgen.ReadLiveScaleBoundaryParams{
		OrgID: tx.org(), AppID: postgresID(app), PlacementID: postgresID(input.Placement),
	})
	if err != nil {
		return unknownOperation(err)
	}
	var lifecycle *dockerLifecycle
	if input.Replicas == 0 || replicas == 0 ||
		placement.Runtime == "docker" && replicas == input.Replicas && placement.Revision.Bytes == (work.ID{}) {
		lifecycle, err = tx.reviewDockerLifecycle(ctx, app, &placement, replicas, input.Replicas, fence)
		if err != nil {
			return err
		}
	} else if placement.Runtime == "docker" && replicas == input.Replicas && replicas > 0 {
		replicas, err = tx.pendingScaleDownCount(ctx, placement, replicas)
		if err != nil {
			return err
		}
		fence.Replicas = replicas
	}
	if lifecycle == nil {
		if err := validateLiveScale(placement, replicas, input.Replicas); err != nil {
			return err
		}
	}
	if err := tx.checkScaleRevision(ctx, placement, input.Replicas == 0); err != nil {
		return err
	}
	snapshot, err := tx.resolveRevisionRollout(ctx, app, placement.Revision.Bytes, []work.ID{input.Placement}, &input.Replicas)
	if err != nil {
		return err
	}
	return tx.reviewScaleSnapshot(snapshot, lifecycle, fence, evaluation)
}

func (tx *tenantTx) reviewScaleSnapshot(snapshot deploy.Snapshot, lifecycle *dockerLifecycle, fence *hierarchyFingerprint, evaluation *PlanEvaluation) error {
	if lifecycle != nil {
		if err := lifecycle.bind(&snapshot); err != nil {
			return err
		}
		tx.deploymentIntent.Lifecycle = lifecycle
	}
	review, err := deploy.Analyze(snapshot.Base, snapshot.Desired, snapshot.Steps)
	if err != nil {
		return err
	}
	fence.LiveReview, err = review.Digest()
	if err != nil {
		return err
	}
	fence.Blocked = false
	evaluation.Risk, evaluation.Irreversible = review.Risk, review.Irreversible
	tx.stagedReview = storedDeployment{Review: review, Intent: tx.deploymentIntent}
	return nil
}

func (tx *tenantTx) pendingScaleDownCount(ctx context.Context, placement sqlgen.ReadLiveScaleBoundaryRow, replicas int32) (int32, error) {
	// Active slots are positive and unique per placement. An equal count
	// is a retry only when every kept slot is present and extras remain.
	var active, kept, highest int32
	err := tx.raw.QueryRow(ctx, `
SELECT count(*), count(*) FILTER (WHERE slot <= $3), coalesce(max(slot),0)
FROM assignments WHERE (org_id,placement_id)=($1,$2) AND retired_at IS NULL`,
		tx.org(), placement.ID, replicas).Scan(&active, &kept, &highest)
	if err != nil {
		return 0, databaseError("could not check pending Docker removals", err)
	}
	if active > replicas && kept == replicas && highest <= maxInitialDockerReplicas {
		return active, nil
	}
	return replicas, nil
}

func validateLiveScale(binding sqlgen.ReadLiveScaleBoundaryRow, before, after int32) error {
	switch {
	case binding.Revision.Bytes == (work.ID{}):
		return errcode.WithDetail(errcode.REQ006, "현재 서비스 중인 리비전이 없는 배치입니다.")
	case binding.Availability != "replicated" || binding.Mounted || binding.ServerPin.Valid:
		return errcode.WithDetail(errcode.REQ006, "서버 고정이나 볼륨 연결이 없는 replicated 서비스만 실행 중에 복제 수를 변경할 수 있습니다.")
	case after <= 0 || before == after:
		return errcode.WithDetail(errcode.REQ006, "실행 중인 배치의 복제 수는 현재와 다른 양수여야 합니다.")
	}
	switch binding.Runtime {
	case "docker":
		// docs/design/rulings/docker-scale-down.md: a shrink is planned like a
		// grow. ReadyTargets is zero when any occupied host is not ready, which
		// also refuses a shrink because the retiring Drain needs that node.
		switch {
		case after > maxInitialDockerReplicas:
			return errcode.WithDetail(errcode.REQ006, "Docker 배치는 복제본을 32개까지 지원합니다.")
		case int64(after) > binding.ReadyTargets:
			return errcode.WithDetail(errcode.REQ006, "복제본마다 사용 가능한 별도 워크로드 호스트가 필요합니다.")
		}
	case "kubernetes":
		if after > work.MaxKubernetesReplicas || binding.HasSecrets || binding.ReadyTargets != 1 {
			return errcode.WithDetail(errcode.REQ006, "Kubernetes 스케일에는 복제 수 변경을 지원하는 연결된 커넥터 하나와 비밀 참조가 없는 리비전이 필요합니다.")
		}
	default:
		return errcode.RUN001
	}
	return nil
}

// Reuse the worker's image, port and placement checks before accepting a live
// change. An older revision can predate the currently supported runtime shape.
func (tx *tenantTx) checkScaleRevision(ctx context.Context, binding sqlgen.ReadLiveScaleBoundaryRow, stop bool) error {
	var supported bool
	var checks []byte
	err := tx.raw.QueryRow(ctx, `
SELECT count(*) = 1 AND coalesce(bool_and(backend.number BETWEEN 1 AND 65535), false),
       min((`+revisionReadiness+`)::text)::jsonb
FROM placements placement
JOIN services service ON (service.org_id,service.id)=(placement.org_id,placement.service_id)
JOIN revisions revision ON (revision.org_id,revision.application_id,revision.id)=(placement.org_id,placement.application_id,$3)
JOIN revision_artifacts ra ON (ra.org_id,ra.revision_id)=(revision.org_id,revision.id)
JOIN artifact_submissions artifact ON (artifact.org_id,artifact.id)=(ra.org_id,ra.artifact_id)
JOIN registry_accounts registry ON (registry.org_id,registry.id)=(artifact.org_id,artifact.registry_id)
`+revisionImageJoin+`
WHERE (placement.org_id,placement.id)=($1,$2)
  AND ((true`+matchesRevisionImage+` AND ($4::text<>'docker' OR (`+dockerReservationSupported+`))) OR
      -- Stopping a revoked PR never delivers its secrets. It must still be
      -- possible after a version is revoked or the variables grant expires.
      ($5 AND $4::text='docker' AND (`+dockerReservationShape+`) AND EXISTS (
      SELECT FROM preview_instances pr
      JOIN verified_builder_evidence build ON (build.org_id,build.id,build.operation_id) =
          (revision.org_id,revision.verified_build_ref,revision.origin_operation_id)
      JOIN operations launched ON (launched.org_id,launched.id,launched.subject_id,launched.trigger_ref) =
          (pr.org_id,build.operation_id,pr.application_id,pr.observation_id)
      WHERE (pr.org_id,pr.application_id,pr.source_id,pr.head_sha)=(placement.org_id,placement.application_id,build.source_id,build.verified_commit)
        AND pr.revoked_at IS NOT NULL AND pr.retired_at IS NULL AND build.image_digest=artifact.digest
        AND build.approved_ref='refs/pull/' || pr.number::text || '/head'
        AND launched.authority='github-trigger' AND launched.action='planAppDeploy')))`, tx.org(), binding.ID, binding.Revision, binding.Runtime,
		stop && tx.session.scope.Subject().Kind() == model.SubjectSystem).Scan(&supported, &checks)
	if err != nil {
		return databaseError("could not check the serving revision for scale", err)
	}
	if _, err := revisionHTTPReadiness(checks); err != nil || !supported {
		return errcode.WithDetail(errcode.REQ006, "현재 리비전의 이미지, 서비스 포트 또는 배치 설정으로는 복제 수를 변경할 수 없습니다.")
	}
	return nil
}

// A private bridge or database connection belongs to the service as well
// as the selected revision. Check both even when retiring an old revision.
const isolatedDockerService = `
    NOT coalesce(service.spec->'env' ?| ARRAY['CODENAME_COMPOSE_PROJECT','CODENAME_POSTGRESQL_APPLICATION'],false)
    AND NOT coalesce(revision.immutable_spec->'services'->service.name::text->'env'
                     ?| ARRAY['CODENAME_COMPOSE_PROJECT','CODENAME_POSTGRESQL_APPLICATION'],false)
    AND coalesce(revision.immutable_spec->'services'->service.name::text->>'availability','replicated')='replicated'
    AND coalesce(revision.immutable_spec->'services'->service.name::text->'volumes','[]'::jsonb)='[]'::jsonb
    AND NOT EXISTS (SELECT FROM jsonb_array_elements(revision.immutable_spec->'placements') declared
                    WHERE declared->'scheduling' ? 'serverRef')`

// Both the worker and the signer bind a live change to its applied plan. The
// accepted release fixes the revision, while the plan names the placement and
// count. A spec-only change has no release and authorizes no runtime work.
const liveScaleRuntimeApproval = `
  (o.action='planAppScale' AND p.action=o.action AND p.subject_id=o.subject_id
    AND release.id=o.id AND release.revision_id=revision.id AND release.generation - 1=p.base_generation
    AND placement.id::text=p.typed_input->>'placementRef'
    AND placement.desired_replicas::text=p.typed_input->>'replicas'
    AND service.availability='replicated' AND placement.server_pin IS NULL
    AND (placement.desired_replicas > 0 OR (
        p.typed_input->'replicas'='0'::jsonb
        AND (` + isolatedDockerService + `)
        AND EXISTS (SELECT FROM placement_groups stop_group
            WHERE (stop_group.org_id,stop_group.id)=(placement.org_id,placement.group_id) AND stop_group.runtime='docker')
        AND NOT EXISTS (SELECT FROM service_volume_mounts v WHERE (v.org_id,v.service_id)=(service.org_id,service.id))
        AND NOT EXISTS (SELECT FROM routes r WHERE (r.org_id,r.application_id)=(placement.org_id,placement.application_id))
    ))
    AND EXISTS (
        SELECT FROM release_placements approved
        WHERE (approved.org_id,approved.release_id,approved.placement_id)=(o.org_id,release.id,placement.id)
    ))`

func acceptLiveScale(ctx context.Context, tx *tenantTx, app work.ID, plan model.ChangePlan, spec []byte, digest work.Digest) error {
	intent := tx.stagedReview.Intent
	if lifecycle := intent.Lifecycle; lifecycle != nil {
		if len(intent.Placements) != 1 || lifecycle.Stop != (lifecycle.Desired == 0) ||
			lifecycle.Stop && (plan.Risk != model.RiskDestructive || !plan.Irreversible) {
			return errcode.PLAN003
		}
		if !lifecycle.Stop {
			ordinal, err := tx.store.issueRestartOrdinal(ctx, tx, app, intent.Placements[0].Bytes, lifecycle.Generation+1, lifecycle.Issued)
			if err != nil {
				return err
			}
			if ordinal != lifecycle.resumeOrdinal() {
				return errcode.PLAN003
			}
		}
	}
	if err := hierarchyWrite(tx.queries.SaveLiveScaleSpec(ctx, sqlgen.SaveLiveScaleSpecParams{
		OrgID: tx.org(), AppID: postgresID(app), Generation: signedStepGeneration(uint64(plan.BaseGeneration)), Spec: spec, SpecDigest: digest[:],
	})); err != nil {
		return err
	}
	return tx.insertRelease(ctx, plan, app, intent)
}

func (tx *tenantTx) liveScaleEffectCurrent(ctx context.Context, fence ports.LeaseFence, action string, intent deploymentIntent) (bool, error) {
	if action != string(deploy.ScaleAction) {
		return true, nil
	}
	if len(intent.Placements) != 1 {
		return false, nil
	}
	current, err := tx.queries.ApprovedLiveScaleStillCurrent(ctx, sqlgen.ApprovedLiveScaleStillCurrentParams{
		OrgID: tx.org(), OperationID: postgresID(work.ID(fence.Key.OperationID)), RevisionID: postgresID(intent.Revision),
		StepNo: signedStepNumber(uint32(fence.Key.Step)), PlacementID: intent.Placements[0],
	})
	if err != nil || !current || intent.Lifecycle == nil {
		return current, lookupError(err)
	}
	return tx.dockerLifecycleCurrent(ctx, intent)
}
