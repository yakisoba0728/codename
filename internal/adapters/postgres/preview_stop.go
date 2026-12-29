package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/codename-dev/codename/internal/domain/plans"
	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/domain/policy"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// The deployed revision, its verified build, the immutable PR observation
// and the last healthy placement must all identify the same instance.
// A failed stop can be reviewed again. A Held operation remains an incident.
const nextPreviewStop = `
SELECT pr.project_id, pr.environment_id, pr.application_id, pr.observation_id,
       placement.id, revision.id, app.generation::bigint, i.trust_generation::bigint,
       greatest(org.policy_generation,env.policy_generation)::bigint
FROM preview_instances pr
JOIN organizations org ON org.id=pr.org_id
JOIN installations i ON i.id=org.installation_id
JOIN environments env ON (env.org_id,env.project_id,env.id)=(pr.org_id,pr.project_id,pr.environment_id)
JOIN applications app ON (app.org_id,app.project_id,app.environment_id,app.id,app.source_id)=
                         (pr.org_id,pr.project_id,pr.environment_id,pr.application_id,pr.source_id)
JOIN operations original ON (original.org_id,original.subject_id,original.trigger_ref)=(pr.org_id,pr.application_id,pr.observation_id)
JOIN placements placement ON (placement.org_id,placement.application_id)=(pr.org_id,pr.application_id) AND placement.archived_at IS NULL
JOIN release_placement_states serving ON (serving.org_id,serving.placement_id)=(pr.org_id,placement.id)
JOIN revisions revision ON (revision.org_id,revision.application_id,revision.id,revision.origin_operation_id,revision.source_sha)=
                           (pr.org_id,pr.application_id,serving.last_healthy_revision_id,original.id,pr.head_sha)
JOIN verified_builder_evidence build ON (build.org_id,build.id,build.operation_id,build.source_id,build.verified_commit)=
                                       (pr.org_id,revision.verified_build_ref,original.id,pr.source_id,pr.head_sha)
LEFT JOIN operations previous ON (previous.org_id,previous.id,previous.subject_id)=(pr.org_id,pr.stop_operation_id,pr.application_id)
WHERE pr.org_id=$1 AND i.id=$2 AND pr.revoked_at IS NOT NULL AND pr.retired_at IS NULL AND pr.retire_after<=statement_timestamp()
  AND NOT (i.issuance_locked OR i.restore_locked OR i.upgrade_failed_locked)
  AND original.authority='github-trigger' AND original.action='planAppDeploy' AND original.finished_at IS NOT NULL
  AND original.release_id IS NOT NULL AND build.approved_ref='refs/pull/' || pr.number::text || '/head'
  AND app.archived_at IS NULL AND env.protected
  AND (pr.stop_operation_id IS NULL OR (previous.authority='preview-retire' AND previous.phase IN ('Failed','Cancelled','PartiallyApplied')))
  AND NOT EXISTS (SELECT FROM operations o WHERE (o.org_id,o.environment_id)=(pr.org_id,pr.environment_id) AND o.finished_at IS NULL)
  AND EXISTS (SELECT FROM assignments s WHERE (s.org_id,s.application_id)=(pr.org_id,pr.application_id) AND s.retired_at IS NULL)
ORDER BY pr.retire_after,pr.application_id LIMIT 1 FOR UPDATE OF pr,app SKIP LOCKED`

type previewStop struct {
	project, environment, app, observation pgtype.UUID
	placement, revision                    pgtype.UUID
	generation, trust, policy              int64
}

// Roll back an incomplete plan, its outbox notice and all desired-state
// writes together. A missing agent must not block other preview retirements.
func (db *tenantTx) startPreviewStops(ctx context.Context) error {
	for range 4 {
		var stop previewStop
		err := db.raw.QueryRow(ctx, nextPreviewStop, db.org(), postgresID(db.session.scope.Ref().InstallationID)).Scan(
			&stop.project, &stop.environment, &stop.app, &stop.observation, &stop.placement, &stop.revision,
			&stop.generation, &stop.trust, &stop.policy)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return databaseError("could not claim a preview to stop", err)
		}
		err = pgx.BeginFunc(ctx, db.raw, func(tx pgx.Tx) error {
			child := *db
			child.raw, child.queries = tx, sqlgen.New(tx)
			return child.stopPreview(ctx, stop, id.Random{})
		})
		if err != nil {
			code := "unavailable"
			switch {
			case errors.Is(err, errcode.RUN002):
				code = "capacity"
			case errors.Is(err, errcode.REQ006), errors.Is(err, errcode.PLAN003), errors.Is(err, errcode.AUTH002):
				code = "blocked"
			}
			if _, err := db.raw.Exec(ctx, `UPDATE preview_instances SET retire_after=clock_timestamp()+interval '1 minute',retire_failure=$3
 WHERE org_id=$1 AND application_id=$2`, db.org(), stop.app, code); err != nil {
				return databaseError("could not defer preview retirement", err)
			}
		}
	}
	return nil
}

func (db *tenantTx) stopPreview(ctx context.Context, stop previewStop, ids ports.IDSource) error {
	ref := db.scopeFor(stop.project, stop.environment)
	scope, err := model.NewTenantScope(db.session.scope.Subject(), work.ScopeEnvironment, ref)
	if err != nil {
		return err
	}
	db.session.scope = scope
	rows := &planRows{tenantTx: db}
	plan, err := rows.previewStopPlan(ctx, stop, ids)
	if err != nil {
		return err
	}
	operation, err := ids.New()
	if err != nil {
		return err
	}
	if err := db.acceptPreviewStop(ctx, stop, plan, operation); err != nil {
		return err
	}
	outbox, err := ids.New()
	if err != nil {
		return err
	}
	if err := db.InsertNotice(ctx, ports.DispatchNotice{
		DispatchRef: ports.DispatchRef{OrganizationID: ref.OrganizationID, OutboxID: outbox},
		OperationID: model.OperationID(operation), Step: 1, TrustGeneration: work.Generation(stop.trust),
	}); err != nil {
		return err
	}
	return rows.RecordAcceptance(ctx, model.OperationID(operation))
}

func (r *planRows) previewStopPlan(ctx context.Context, stop previewStop, ids ports.IDSource) (model.ChangePlan, error) {
	var empty model.ChangePlan
	input, err := plans.CanonicalInput(map[string]any{"baseGeneration": stop.generation, "placementRef": work.ID(stop.placement.Bytes), "replicas": 0})
	if err != nil {
		return empty, err
	}
	resource := ports.ScopedResource{Scope: r.session.scope.Ref(), Resource: work.ResourceRef{ID: stop.app.Bytes}}
	eval, err := (HierarchyActions{}).Evaluate(ctx, r.tenantTx, deploy.ScaleAction, resource, input)
	if err != nil {
		return empty, err
	}
	intent := r.stagedReview.Intent
	if intent.Lifecycle == nil || !intent.Lifecycle.Stop || intent.Revision != stop.revision.Bytes ||
		eval.Risk != model.RiskDestructive || !eval.Irreversible || eval.Resource.Resource.Generation != work.Generation(stop.generation) {
		return empty, errcode.PLAN003
	}
	planID, err := ids.New()
	if err != nil {
		return empty, err
	}
	plan := model.ChangePlan{ID: model.PlanID(planID), Scope: resource.Scope, Action: deploy.ScaleAction,
		Subject: r.session.PrincipalID(), Phase: model.PlanApplied, BaseGeneration: eval.Resource.Resource.Generation,
		Risk: eval.Risk, Irreversible: true, ExpiresAt: time.Now().Add(15 * time.Minute)}
	approved, err := json.Marshal(struct {
		Authority                  string
		Plan                       model.ChangePlan
		App, Observation, Revision work.ID
		Input                      json.RawMessage
		Difference                 work.Digest
		Trust, Policy              int64
	}{"preview-retire", plan, stop.app.Bytes, stop.observation.Bytes, stop.revision.Bytes, input, eval.DiffDigest, stop.trust, stop.policy})
	if err != nil {
		return empty, err
	}
	plan.Digest = sha256.Sum256(approved)
	if err := r.Insert(ctx, plan); err != nil {
		return empty, err
	}
	err = r.InsertMetadata(ctx, plan.ID, plans.Metadata{
		SubjectName: eval.SubjectName, SubjectKind: model.SubjectSystem, Credential: policy.System, Resource: eval.Resource,
		PolicyGeneration: work.Generation(stop.policy), TrustGeneration: work.Generation(stop.trust),
		ChangeCount: 1, Input: input, DiffDigest: eval.DiffDigest,
	})
	return plan, err
}

const acceptPreviewRetirement = `
WITH op AS (
    INSERT INTO operations(org_id,id,project_id,environment_id,plan_id,plan_digest,actor_id,subject_kind,subject_id,action,
        scope_kind,authority,authority_ref,confirmed_revision_ref,trust_generation,policy_generation)
    SELECT p.org_id,$3,p.project_id,p.environment_id,p.id,p.plan_digest,p.actor_id,p.subject_kind,p.subject_id,p.action,
           'environment','preview-retire',$4,$4,p.trust_generation,p.base_policy_generation
    FROM change_plans p
    JOIN preview_instances pr ON (pr.org_id,pr.project_id,pr.environment_id,pr.application_id)=(p.org_id,p.project_id,p.environment_id,p.subject_id)
    WHERE p.org_id=$1 AND p.id=$2 AND pr.observation_id=$5 AND pr.revoked_at IS NOT NULL AND pr.retired_at IS NULL
      AND p.actor_kind='system' AND p.action='planAppScale' AND p.phase='Applied' AND p.typed_input->'replicas'='0'::jsonb
    RETURNING org_id,id,subject_id,actor_id,policy_generation,plan_digest,authority
), authorized AS (
    INSERT INTO operation_authorizations(org_id,operation_id,policy_generation,subject_id,authorized_by,plan_digest,authority)
    SELECT org_id,id,policy_generation,subject_id,actor_id,plan_digest,authority FROM op
)
INSERT INTO operation_index(id,org_id) SELECT id,org_id FROM op`

func (db *tenantTx) acceptPreviewStop(ctx context.Context, stop previewStop, plan model.ChangePlan, operation work.ID) error {
	op := postgresID(operation)
	if err := db.queries.BindObjectIndex(ctx, op); err != nil {
		return err
	}
	tag, err := db.raw.Exec(ctx, acceptPreviewRetirement, db.org(), postgresID(work.ID(plan.ID)), op, stop.revision, stop.observation)
	if err := affected("could not accept preview retirement", tag.RowsAffected(), err); err != nil {
		return err
	}
	if err := applyHierarchy(ctx, db, plan); err != nil {
		return err
	}
	tag, err = db.raw.Exec(ctx, `UPDATE preview_instances SET stop_operation_id=$3,retire_failure=NULL,
 retire_after=clock_timestamp()+interval '1 minute' WHERE org_id=$1 AND application_id=$2 AND revoked_at IS NOT NULL AND retired_at IS NULL`,
		db.org(), stop.app, op)
	return affected("could not bind preview retirement", tag.RowsAffected(), err)
}
