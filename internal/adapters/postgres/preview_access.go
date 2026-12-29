package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/codename-dev/codename/internal/domain/supply/preview"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var _ ports.PreviewDirectory = (*IdentityStore)(nil)

func (s *IdentityStore) validPreviewScope(q ports.PreviewAccessQuery) bool {
	ref := q.Scope.Ref()
	return s.store.role == API && q.Scope.Valid() && q.Scope.Kind() == work.ScopeOrganization &&
		q.Scope.Subject().Kind() == model.SubjectHuman && q.Edge.Valid() && q.Project != (work.ID{}) &&
		ref.InstallationID == s.installation && q.Edge.Installation == s.installation && ref.OrganizationID == q.Edge.Organization
}

// Both readers and admins must belong to the project that owns the template.
// Never treat an unrelated grant elsewhere in the organization as authority.
func (tx *tenantTx) previewAuthority(ctx context.Context, q ports.PreviewAccessQuery) (bool, error) {
	var admin bool
	err := tx.raw.QueryRow(ctx, `
SELECT m.role='admin'
FROM memberships m JOIN preview_groups g ON g.org_id=m.org_id
WHERE (m.org_id,m.user_id,g.project_id,g.id)=($1,$2,$3,$4) AND m.revoked_at IS NULL
  AND (m.role='admin' OR (m.role='member' AND EXISTS (
      SELECT FROM project_grants pg WHERE (pg.org_id,pg.user_id,pg.project_id)=(m.org_id,m.user_id,g.project_id)
        AND pg.revoked_at IS NULL)))`, tx.org(), postgresID(work.ID(tx.session.PrincipalID())), postgresID(q.Project), postgresID(q.Edge.Group)).Scan(&admin)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, errcode.AUTH002
	}
	return admin, databaseError("could not read preview membership", err)
}

const currentPreviews = `
SELECT pr.project_id,pr.environment_id,pr.application_id,pr.number,pr.candidate_generation,pr.head_sha,
       template.name::text,pr.expires_at
FROM preview_instances pr
JOIN preview_groups g ON (g.org_id,g.id,g.project_id,g.source_id)=(pr.org_id,pr.group_id,pr.project_id,pr.source_id)
JOIN applications template ON (template.org_id,template.id,template.project_id,template.source_id)=
                              (g.org_id,g.application_id,g.project_id,g.source_id)
JOIN preview_pulls p ON (p.org_id,p.group_id,p.number,p.candidate_generation,p.head_sha,p.expires_at)=
                    (pr.org_id,pr.group_id,pr.number,pr.candidate_generation,pr.head_sha,pr.expires_at)
JOIN environments env ON (env.org_id,env.project_id,env.id)=(pr.org_id,pr.project_id,pr.environment_id)
JOIN applications app ON (app.org_id,app.project_id,app.environment_id,app.id,app.source_id)=
                         (pr.org_id,pr.project_id,pr.environment_id,pr.application_id,pr.source_id)
WHERE pr.org_id=$1 AND pr.group_id=$2 AND pr.project_id=$3
  AND g.enabled AND g.auto_deploy AND p.phase='active' AND pr.expires_at>statement_timestamp()
  AND pr.revoked_at IS NULL AND pr.retired_at IS NULL AND pr.stop_operation_id IS NULL
  AND template.archived_at IS NULL AND app.archived_at IS NULL AND env.protected
  AND EXISTS (SELECT FROM operations op
    WHERE (op.org_id,op.project_id,op.environment_id,op.subject_id,op.trigger_ref)=
          (pr.org_id,pr.project_id,pr.environment_id,pr.application_id,pr.observation_id)
    AND op.action='planAppDeploy' AND op.authority='github-trigger' AND op.phase='Succeeded'
    AND op.release_id IS NOT NULL)
`

func scanPreview(row pgx.Row, zone string) (previewaccess.Candidate, error) {
	var c previewaccess.Candidate
	var project, env, app pgtype.UUID
	var name string
	var expires time.Time
	err := row.Scan(&project, &env, &app, &c.Number, &c.Generation, &c.Head, &name, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, errcode.RES001
	}
	if err != nil {
		return c, databaseError("could not read preview generation", err)
	}
	c.Project, c.Environment, c.Application, c.Expires = project.Bytes, env.Bytes, app.Bytes, expires.UnixMicro()
	c.Host, err = preview.Hostname(c.Number, name, zone)
	if err != nil || !c.Valid(zone) {
		return c, errcode.RES002
	}
	return c, nil
}

func (s *IdentityStore) PreviewAccess(ctx context.Context, q ports.PreviewAccessQuery) (out ports.PreviewAccessStatus, err error) {
	if !s.validPreviewScope(q) {
		return out, errcode.AUTH002
	}
	err = s.memberRead(ctx, q.Scope, false, func(tx *tenantTx) error {
		admin, err := tx.previewAuthority(ctx, q)
		if err != nil {
			return err
		}
		out.CanShare = admin
		rows, err := tx.raw.Query(ctx, currentPreviews+" ORDER BY pr.number LIMIT 101", tx.org(), postgresID(q.Edge.Group), postgresID(q.Project))
		if err != nil {
			return databaseError("could not list preview generations", err)
		}
		out.Targets, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (ports.PreviewAccessTarget, error) {
			c, err := scanPreview(row, q.Edge.Zone)
			return ports.PreviewAccessTarget{Candidate: c}, err
		})
		if err != nil {
			return err
		}
		if len(out.Targets) > previewaccess.MaxRoutes {
			return errcode.RES002
		}
		if !admin || len(out.Targets) == 0 {
			return nil
		}
		return tx.previewLinks(ctx, q, out.Targets)
	})
	return out, err
}

const previewLinkLimit = 100

func (tx *tenantTx) previewLinks(ctx context.Context, q ports.PreviewAccessQuery, targets []ports.PreviewAccessTarget) error {
	rows, err := tx.raw.Query(ctx, `
SELECT i.environment_id,i.id,i.expires_at FROM preview_access_issuances i
JOIN installations local ON local.id=$4 AND i.trust_generation=local.trust_generation
WHERE (i.org_id,i.group_id,i.project_id,i.agent_id,i.enrollment_generation)=($1,$2,$3,$5,$6)
  AND i.kind='share' AND i.revoked_at IS NULL AND i.expires_at>statement_timestamp()
ORDER BY i.expires_at,i.id`, tx.org(), postgresID(q.Edge.Group), postgresID(q.Project), postgresID(q.Edge.Installation), postgresID(q.Edge.Agent), q.Edge.Enrollment)
	if err != nil {
		return databaseError("could not read preview links", err)
	}
	defer rows.Close()
	byEnv := make(map[work.ID]*ports.PreviewAccessTarget, len(targets))
	for i := range targets {
		byEnv[targets[i].Candidate.Environment] = &targets[i]
	}
	for rows.Next() {
		var env, id pgtype.UUID
		var expires time.Time
		if err := rows.Scan(&env, &id, &expires); err != nil {
			return databaseError("could not read link metadata", err)
		}
		if target := byEnv[env.Bytes]; target != nil {
			if len(target.Links) >= previewLinkLimit {
				return errcode.RES002
			}
			target.Links = append(target.Links, ports.PreviewLink{ID: id.Bytes, Expires: expires})
		}
	}
	return databaseError("could not read preview link metadata", rows.Err())
}
