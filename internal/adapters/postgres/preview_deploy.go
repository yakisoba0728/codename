package postgres

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/codename-dev/codename/internal/domain/supply/preview"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/id"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type previewCandidate struct {
	workID, group, source, project, placement, registry, variables pgtype.UUID
	keys                                                           []string
	bindings                                                       []ports.PreviewSecretRef
	number                                                         int32
	generation, trust                                              int64
	head, name, base                                               string
	expires                                                        pgtype.Timestamptz
	spec                                                           []byte
}

const nextPreviewDeployment = `
SELECT w.id,g.id,g.source_id,g.project_id,g.placement_group_id,a.registry_id,
       w.number,w.candidate_generation,i.trust_generation::bigint,w.head_sha,a.name::text,s.approved_branch,p.expires_at,a.spec,g.variables_environment_id,g.runtime_keys
FROM preview_work w
JOIN preview_groups g ON (g.org_id,g.id)=(w.org_id,w.group_id)
JOIN preview_pulls p ON (p.org_id,p.group_id,p.number,p.candidate_generation,p.head_sha)=
                         (w.org_id,w.group_id,w.number,w.candidate_generation,w.head_sha)
JOIN applications a ON (a.org_id,a.project_id,a.id,a.source_id)=(g.org_id,g.project_id,g.application_id,g.source_id)
JOIN placement_group_grants grant_row ON (grant_row.org_id,grant_row.project_id,grant_row.environment_id,grant_row.group_id)
    =(a.org_id,a.project_id,a.environment_id,g.placement_group_id)
JOIN source_connections s ON (s.org_id,s.id)=(g.org_id,g.source_id)
JOIN organizations o ON o.id=w.org_id
JOIN installations i ON i.id=o.installation_id
WHERE w.org_id=$1 AND i.id=$2 AND w.consumed_at IS NULL AND w.effect='deploy' AND w.dispatch_after<=statement_timestamp()
    AND g.enabled AND g.auto_deploy AND p.phase='active' AND p.expires_at>clock_timestamp() AND a.archived_at IS NULL
    AND NOT (i.issuance_locked OR i.restore_locked OR i.upgrade_failed_locked)
    AND NOT EXISTS (SELECT FROM preview_instances prior
        WHERE (prior.org_id,prior.group_id,prior.number)=(w.org_id,w.group_id,w.number) AND prior.retired_at IS NULL)
ORDER BY w.dispatch_after,w.id LIMIT 1
FOR UPDATE OF w,g,p SKIP LOCKED`

// DispatchPreviewCandidates runs in the API role. The worker can execute a
// normal signed job, but cannot create or admit preview candidates.
func (s *Store) DispatchPreviewCandidates(ctx context.Context, installation work.ID, principal ports.SubjectID) error {
	actor, err := model.NewSubject(principal, model.SubjectSystem)
	if err != nil || s.role != API || installation == (work.ID{}) {
		return ErrTenantScope
	}
	return s.visitPreviewOrganizations(ctx, installation, func(org pgtype.UUID) error {
		scope, err := model.NewTenantScope(actor, work.ScopeOrganization, model.ScopeRef{InstallationID: installation, OrganizationID: org.Bytes})
		if err != nil {
			return err
		}
		for range 8 {
			var found bool
			err := s.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
				var inner error
				found, inner = tx.(*tenantTx).dispatchPreview(ctx)
				return inner
			})
			if err != nil || !found {
				return err
			}
		}
		return nil
	})
}

func (db *tenantTx) dispatchPreview(ctx context.Context) (bool, error) {
	if err := db.lockBuildIntakeTrust(ctx); err != nil {
		return false, err
	}
	var p previewCandidate
	err := db.raw.QueryRow(ctx, nextPreviewDeployment, db.org(), postgresID(db.session.scope.Ref().InstallationID)).Scan(
		&p.workID, &p.group, &p.source, &p.project, &p.placement, &p.registry, &p.number, &p.generation, &p.trust, &p.head, &p.name, &p.base, &p.expires, &p.spec, &p.variables, &p.keys)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, databaseError("could not claim preview work", err)
	}
	// Never leave a half-populated environment behind when capacity, secrets
	// or an eligible builder are unavailable. Back off this one PR only.
	err = pgx.BeginFunc(ctx, db.raw, func(tx pgx.Tx) error {
		sub := *db
		sub.raw, sub.queries = tx, sqlgen.New(tx)
		return sub.admitPreview(ctx, p, id.Random{})
	})
	if err == nil {
		return true, nil
	}
	code := "unavailable"
	switch {
	case errors.Is(err, errcode.RUN002):
		code = "capacity"
	case errors.Is(err, errcode.REQ006), errors.Is(err, errcode.RES001):
		code = "configuration"
	case errors.Is(err, errcode.RES002), errors.Is(err, errcode.AUTH002):
		code = "blocked"
	}
	_, retryErr := db.raw.Exec(ctx, `UPDATE preview_work SET failure_code=$3,dispatch_after=clock_timestamp()+interval '1 minute'
 WHERE org_id=$1 AND id=$2 AND consumed_at IS NULL`, db.org(), p.workID, code)
	if retryErr != nil {
		return false, databaseError("could not defer preview work", retryErr)
	}
	return true, nil
}

func (db *tenantTx) admitPreview(ctx context.Context, p previewCandidate, ids ports.IDSource) error {
	// Re-read after taking the group lock. An expired, replaced or closed
	// pull still occupies a slot until its last workload has been retired.
	var available bool
	err := db.raw.QueryRow(ctx, `SELECT count(pr.application_id)<g.max_active
 AND count(*) FILTER (WHERE pr.number=$3)=0
 FROM preview_groups g LEFT JOIN preview_instances pr
 ON (pr.org_id,pr.group_id)=(g.org_id,g.id) AND pr.retired_at IS NULL
 WHERE (g.org_id,g.id)=($1,$2) GROUP BY g.max_active`, db.org(), p.group, p.number).Scan(&available)
	if err != nil {
		return databaseError("could not check preview capacity", err)
	}
	if !available {
		return errcode.RUN002
	}
	if len(p.keys) != 0 {
		bindings, missing, err := db.resolvePreviewSecrets(ctx, p.group.Bytes, p.keys)
		if err != nil {
			return err
		}
		if len(missing) != 0 || len(bindings) != len(p.keys) || !ports.ValidPreviewRuntimeKeys(p.keys) {
			return errcode.REQ006
		}
		p.bindings = bindings
	}
	doc, err := p.render()
	if err != nil {
		return err
	}
	env, err := ids.New()
	if err != nil {
		return err
	}
	app, err := ids.New()
	if err != nil {
		return err
	}
	observation, err := ids.New()
	if err != nil {
		return err
	}
	scope := db.session.scope.Ref()
	scope.ProjectID, scope.EnvironmentID = p.project.Bytes, env
	tenant, err := model.NewTenantScope(db.session.scope.Subject(), work.ScopeEnvironment, scope)
	if err != nil {
		return err
	}
	db.session.scope = tenant
	if err := db.provisionPreviewEnvironment(ctx, p, env); err != nil {
		return err
	}
	if err := writeSpecApplication(ctx, db, specChange{document: doc, change: "add"}, app); err != nil {
		return err
	}
	head := ports.GitHubHeadObservation{Organization: scope.OrganizationID, Revision: ports.SourceRevision{
		Source: ports.SourceConnectionRef(p.source.Bytes), Ref: ports.ApprovedGitRef("refs/pull/" + strconv.Itoa(int(p.number)) + "/head"), Commit: p.head,
	}}
	if err := db.bindPreview(ctx, p, app, observation, head.Revision); err != nil {
		return err
	}
	row := sqlgen.ReadTriggeredAppsRow{ID: postgresID(app), ProjectID: p.project, EnvironmentID: postgresID(env), Generation: 1, TrustGeneration: p.trust}
	err = db.raw.QueryRow(ctx, `SELECT greatest(o.policy_generation,e.policy_generation)::bigint
    FROM organizations o JOIN environments e ON e.org_id=o.id WHERE o.id=$1 AND e.id=$2`, db.org(), row.EnvironmentID).Scan(&row.PolicyGeneration)
	if err != nil {
		return err
	}
	if err := db.insertTriggeredBuild(ctx, ids, head, observation, row, true); err != nil {
		return err
	}
	tag, err := db.raw.Exec(ctx, `UPDATE preview_work w SET consumed_at=clock_timestamp(),operation_id=o.id,failure_code=NULL
 FROM operations o WHERE w.org_id=$1 AND w.id=$2 AND (o.org_id,o.subject_id,o.trigger_ref)=($1,$3,$4)
 AND w.consumed_at IS NULL AND o.authority='github-trigger' AND o.action='planAppDeploy'`, db.org(), p.workID, row.ID, postgresID(observation))
	return configurationWrite(tag.RowsAffected(), err)
}

func (db *tenantTx) provisionPreviewEnvironment(ctx context.Context, p previewCandidate, env work.ID) error {
	name, err := preview.EnvironmentName(int(p.number))
	if err != nil {
		return errcode.REQ006
	}
	if err := db.queries.InsertHierarchyEnvironment(ctx, sqlgen.InsertHierarchyEnvironmentParams{
		OrgID: db.org(), ProjectID: p.project, ID: postgresID(env), Name: name + "-" + env.String(), Protected: true,
	}); err != nil {
		return err
	}
	return db.queries.GrantSpecPlacementGroup(ctx, sqlgen.GrantSpecPlacementGroupParams{
		OrgID: db.org(), ProjectID: p.project, EnvironmentID: postgresID(env), GroupID: p.placement,
	})
}

func (db *tenantTx) bindPreview(ctx context.Context, p previewCandidate, app, observation work.ID, revision ports.SourceRevision) error {
	// A PR observation never moves the approved branch head.
	_, err := db.raw.Exec(ctx, `INSERT INTO trigger_observations(org_id,id,source_id,source_ref,transition_no,observed_sha,observed_at)
 SELECT $1,$2,$3,$4,coalesce(max(transition_no),0)+1,$5,clock_timestamp()
 FROM trigger_observations WHERE org_id=$1 AND source_id=$3 AND source_ref=$4`,
		db.org(), postgresID(observation), p.source, string(revision.Ref), p.head)
	if err != nil {
		return err
	}
	versions := make(map[string]work.ID, len(p.bindings))
	for _, ref := range p.bindings {
		versions[ref.Key] = ref.Binding.VersionID
	}
	_, err = db.raw.Exec(ctx, `INSERT INTO preview_instances (org_id,project_id,environment_id,application_id,group_id,number,
 candidate_generation,source_id,observation_id,base_branch,head_sha,expires_at,variables_environment_id,runtime_versions)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb)`, db.org(), p.project, postgresID(db.session.scope.Ref().EnvironmentID),
		postgresID(app), p.group, p.number, p.generation, p.source, postgresID(observation), strings.TrimPrefix(p.base, "refs/heads/"), p.head, p.expires, p.variables, versions)
	return err
}
