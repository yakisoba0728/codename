package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// A replaced head is a retirement too, even if the new head arrived without
// an intervening close. Always act on the immutable generation's operation.
const cancelRevokedBuilds = `
WITH pending AS (
    SELECT o.org_id,o.id FROM preview_instances pr
    JOIN operations o ON (o.org_id,o.project_id,o.environment_id,o.subject_id,o.trigger_ref)=
        (pr.org_id,pr.project_id,pr.environment_id,pr.application_id,pr.observation_id)
    WHERE pr.org_id=$1 AND pr.revoked_at IS NOT NULL AND pr.retired_at IS NULL
      AND o.authority='github-trigger' AND o.action='planAppDeploy'
      AND o.finished_at IS NULL AND o.cancel_requested_at IS NULL AND o.phase NOT IN ('Held','Cancelling')
    ORDER BY pr.revoked_at,pr.application_id LIMIT 64 FOR UPDATE OF o SKIP LOCKED
)
UPDATE operations o SET cancel_requested_at=clock_timestamp()
FROM pending WHERE (o.org_id,o.id)=(pending.org_id,pending.id)`

// A cancelled build or a release refused before any runtime work may be
// archived without sending a stop. After deployment, require
// the worker's successful stop (which checks every retirement receipt and
// release of capacity). A Held or uncertain operation never counts as stopped.
const archiveStoppedPreviews = `
WITH eligible AS (
    SELECT pr.org_id,pr.application_id FROM preview_instances pr
    JOIN applications app ON (app.org_id,app.project_id,app.environment_id,app.id)=
        (pr.org_id,pr.project_id,pr.environment_id,pr.application_id)
    JOIN operations launched ON (launched.org_id,launched.subject_id,launched.trigger_ref)=
        (pr.org_id,pr.application_id,pr.observation_id)
    WHERE pr.org_id=$1 AND pr.revoked_at IS NOT NULL AND pr.retired_at IS NULL AND app.archived_at IS NULL
      AND launched.authority='github-trigger' AND launched.action='planAppDeploy' AND launched.finished_at IS NOT NULL
      AND NOT EXISTS (SELECT FROM operations o WHERE (o.org_id,o.environment_id)=(pr.org_id,pr.environment_id) AND o.finished_at IS NULL)
      AND NOT EXISTS (SELECT FROM routes r WHERE (r.org_id,r.application_id)=(pr.org_id,pr.application_id))
      AND NOT EXISTS (SELECT FROM assignments s WHERE (s.org_id,s.application_id)=(pr.org_id,pr.application_id) AND s.retired_at IS NULL)
      AND ((launched.release_id IS NULL AND pr.stop_operation_id IS NULL
            AND NOT EXISTS (SELECT FROM releases r WHERE (r.org_id,r.application_id)=(pr.org_id,pr.application_id)))
        OR (pr.stop_operation_id IS NULL AND launched.phase IN ('Failed','Cancelled','PartiallyApplied')
            AND launched.release_id IS NOT NULL AND ` + onlyCompletedBuildSteps + `
            AND EXISTS (SELECT FROM releases r
                        WHERE (r.org_id,r.application_id,r.id)=(pr.org_id,pr.application_id,launched.release_id)
                          AND r.active_revision_id IS NULL AND r.phase IN ('Pending','Degraded'))
            AND NOT EXISTS (SELECT FROM releases r WHERE (r.org_id,r.application_id)=(pr.org_id,pr.application_id) AND r.id<>launched.release_id))
        OR EXISTS (SELECT FROM operations stopped
                   WHERE (stopped.org_id,stopped.environment_id,stopped.subject_id,stopped.id)=
                         (pr.org_id,pr.environment_id,pr.application_id,pr.stop_operation_id)
                     AND stopped.action='planAppScale' AND stopped.authority='preview-retire' AND stopped.phase='Succeeded'
                     AND NOT EXISTS (SELECT FROM placements p WHERE (p.org_id,p.application_id)=(pr.org_id,pr.application_id)
                                     AND p.archived_at IS NULL AND p.desired_replicas<>0)))
    ORDER BY pr.revoked_at,pr.application_id LIMIT 64 FOR UPDATE OF pr,app SKIP LOCKED
), archived AS (
    UPDATE applications app SET archived_at=clock_timestamp(),updated_at=clock_timestamp(),
        generation=app.generation+1,resource_version=app.resource_version+1
    FROM eligible WHERE (app.org_id,app.id)=(eligible.org_id,eligible.application_id)
    RETURNING app.org_id,app.id,app.archived_at
)
UPDATE preview_instances pr SET retired_at=archived.archived_at
FROM archived WHERE (pr.org_id,pr.application_id)=(archived.org_id,archived.id)`

// Expired work without an instance needs no host action. Mark a retirement
// consumed only after all covered generations have actually been retired.
const finishObsoletePreviewWork = `
WITH done AS (
    SELECT w.org_id,w.id FROM preview_work w
    JOIN preview_pulls p ON (p.org_id,p.group_id,p.number)=(w.org_id,w.group_id,w.number)
    WHERE w.org_id=$1 AND w.consumed_at IS NULL AND w.operation_id IS NULL
      AND (p.phase='retired' OR p.candidate_generation>w.candidate_generation)
      AND (w.effect='deploy' OR NOT EXISTS (
          SELECT FROM preview_instances pr WHERE (pr.org_id,pr.group_id,pr.number)=(w.org_id,w.group_id,w.number)
            AND pr.candidate_generation<=w.candidate_generation AND pr.retired_at IS NULL))
    ORDER BY w.created_at,w.id LIMIT 256 FOR UPDATE OF w SKIP LOCKED
)
UPDATE preview_work w SET consumed_at=clock_timestamp(), failure_code=NULL
FROM done WHERE (w.org_id,w.id)=(done.org_id,done.id)`

// ReconcilePreviewRetirements remains available with GitHub intake disabled.
// It uses the installation's own system actor, never a customer credential.
func (s *Store) ReconcilePreviewRetirements(ctx context.Context, installation work.ID) error {
	actor, err := model.NewSubject(model.SubjectID(installation), model.SubjectSystem)
	if err != nil || s.role != API || installation == (work.ID{}) {
		return ErrTenantScope
	}
	return s.visitPreviewOrganizations(ctx, installation, func(org pgtype.UUID) error {
		scope, err := model.NewTenantScope(actor, work.ScopeOrganization, model.ScopeRef{InstallationID: installation, OrganizationID: org.Bytes})
		if err != nil {
			return err
		}
		return s.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
			return tx.(*tenantTx).reconcileRetirements(ctx)
		})
	})
}

func (db *tenantTx) reconcileRetirements(ctx context.Context) error {
	if err := db.lockBuildIntakeTrust(ctx); err != nil {
		return err
	}
	var pending bool
	err := db.raw.QueryRow(ctx, `SELECT EXISTS (
    SELECT FROM organizations o JOIN installations i ON i.id=o.installation_id
    WHERE o.id=$1 AND i.id=$2 AND NOT (i.issuance_locked OR i.restore_locked OR i.upgrade_failed_locked)
      AND (EXISTS (SELECT FROM preview_instances WHERE org_id=$1 AND revoked_at IS NOT NULL AND retired_at IS NULL)
        OR EXISTS (SELECT FROM preview_work WHERE org_id=$1 AND consumed_at IS NULL))
)`, db.org(), postgresID(db.session.scope.Ref().InstallationID)).Scan(&pending)
	if err != nil || !pending {
		return databaseError("could not check pending preview retirements", err)
	}
	tag, err := db.raw.Exec(ctx, cancelRevokedBuilds, db.org())
	if err != nil {
		return databaseError("could not cancel a revoked preview build", err)
	}
	if tag.RowsAffected() > 0 {
		if err := db.queries.ScheduleDispatchOrg(ctx, db.org()); err != nil {
			return databaseError("could not schedule preview cancellations", err)
		}
	}
	if _, err := db.raw.Exec(ctx, archiveStoppedPreviews, db.org()); err != nil {
		return databaseError("could not archive stopped preview applications", err)
	}
	if err := db.startPreviewStops(ctx); err != nil {
		return err
	}
	_, err = db.raw.Exec(ctx, finishObsoletePreviewWork, db.org())
	return databaseError("could not settle outdated preview work", err)
}
