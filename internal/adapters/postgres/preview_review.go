package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type previewReview struct {
	tx         pgx.Tx
	q          *sqlgen.Queries
	edge       AgentIdentityRow
	now        time.Time
	state      previewaccess.State
	verify     VerifyPreviewBackend
	requested  work.ID
	ticket     previewaccess.Ticket
	candidates map[work.ID]previewaccess.Candidate
	active     map[work.ID][]work.ID
}

// The request contains an opaque reference only. The signer reconstructs
// both the grant and all serving authority in one database snapshot. The
// lease starts at that snapshot, not after potentially slow verification.
func (s *Store) ReviewPreviewAccess(ctx context.Context, scope previewaccess.Scope, id work.ID, verify VerifyPreviewBackend) (previewaccess.State, previewaccess.Ticket, error) {
	if s.role != Signer || !scope.Valid() || verify == nil {
		return previewaccess.State{}, previewaccess.Ticket{}, errcode.AUTH002
	}
	review := previewReview{state: previewaccess.State{Scope: scope}, requested: id, verify: verify,
		candidates: make(map[work.ID]previewaccess.Candidate), active: make(map[work.ID][]work.ID)}
	err := s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		review.tx, review.q = tx, sqlgen.New(tx.Conn()).WithTx(tx)
		if err := review.boundary(ctx); err != nil {
			return err
		}
		if err := review.revocations(ctx); err != nil {
			return err
		}
		return review.routes(ctx)
	})
	if err != nil {
		return previewaccess.State{}, previewaccess.Ticket{}, err
	}
	if _, ok := review.state.Allows(review.ticket, review.now); !ok {
		review.ticket = previewaccess.Ticket{}
	}
	return review.state, review.ticket, nil
}

func (s *previewReview) boundary(ctx context.Context) error {
	scope := s.state.Scope
	if err := s.q.BindIdentityInstallation(ctx, postgresID(scope.Installation)); err != nil {
		return databaseError("could not bind preview installation", err)
	}
	if err := s.q.BindIdentityOrganization(ctx, postgresID(scope.Organization)); err != nil {
		return databaseError("could not bind preview organization", err)
	}
	edge, err := (&AgentTx{tx: s.tx, scope: AgentScope{Installation: scope.Installation, Org: scope.Organization, Agent: scope.Agent}}).Identity(ctx)
	if err != nil {
		return err
	}
	err = s.tx.QueryRow(ctx, `
SELECT transaction_timestamp(),trust_generation::bigint,(SELECT coalesce(max(sequence),0)::bigint FROM revocations WHERE org_id=$2)
FROM installations WHERE id=$1 AND bootstrapped_at IS NOT NULL
 AND NOT (issuance_locked OR restore_locked OR upgrade_failed_locked)
 AND NOT EXISTS(SELECT FROM recovery_states WHERE stage<>'unlocked')`, postgresID(scope.Installation), postgresID(scope.Organization)).
		Scan(&s.now, &s.state.Trust, &s.state.Sequence)
	if err != nil {
		return requiredLookupError(err)
	}
	if !slices.Equal(edge.RoleNames, []string{"edge"}) || edge.Enrollment != unsignedCounter(scope.Enrollment) ||
		edge.Trust != unsignedCounter(s.state.Trust) || !edge.ExpiresAt.After(s.now) {
		return errcode.AUTH002
	}
	s.edge = edge
	s.state.Issued = s.now.UnixMicro()
	return nil
}

// Keep the set stable at a given organization sequence. Expired entries can
// be compacted only at the next recorded withdrawal, never on a timer.
func (s *previewReview) revocations(ctx context.Context) error {
	rows, err := s.tx.Query(ctx, `
SELECT id FROM preview_access_issuances
WHERE org_id=$1 AND trust_generation=$2 AND revoked_at IS NOT NULL
 AND expires_at>(SELECT max(revoked_at) FROM preview_access_issuances
    WHERE org_id=$1 AND trust_generation=$2 AND revoked_at IS NOT NULL)
ORDER BY id`, postgresID(s.state.Scope.Organization), s.state.Trust)
	if err != nil {
		return databaseError("could not read preview withdrawals", err)
	}
	s.state.Revoked, err = pgx.CollectRows(rows, previewID)
	return databaseError("could not read withdrawn preview IDs", err)
}

func previewID(row pgx.CollectableRow) (work.ID, error) {
	var id pgtype.UUID
	err := row.Scan(&id)
	return id.Bytes, err
}

func (s *previewReview) routes(ctx context.Context) error {
	scope := s.state.Scope
	var project pgtype.UUID
	err := s.tx.QueryRow(ctx, `SELECT project_id FROM preview_groups WHERE org_id=$1 AND id=$2`, postgresID(scope.Organization), postgresID(scope.Group)).Scan(&project)
	if err != nil {
		return requiredLookupError(err)
	}
	rows, err := s.tx.Query(ctx, currentPreviews+` ORDER BY pr.number LIMIT 101`, postgresID(scope.Organization), postgresID(scope.Group), project)
	if err != nil {
		return databaseError("could not read live preview generations", err)
	}
	targets, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (previewaccess.Candidate, error) { return scanPreview(row, scope.Zone) })
	if err != nil {
		return err
	}
	if len(targets) > previewaccess.MaxRoutes {
		return errcode.RES002
	}
	if len(targets) == 0 {
		return nil
	}
	for _, c := range targets {
		s.candidates[c.Environment] = c
	}
	if err := s.readSubjects(ctx); err != nil {
		return err
	}
	for _, c := range targets {
		ids := s.active[c.Environment]
		// Publish only a locked exchange page for a verified deployment
		// without active grants. First-time opens must not race creation
		// of the HTTPS router. The empty allowlist never admits a request.
		route, err := s.route(ctx, c)
		if errors.Is(err, errcode.RUN002) || errors.Is(err, ErrNotFound) || errors.Is(err, errcode.AGENT003) {
			continue
		}
		if err != nil {
			return err
		}
		slices.SortFunc(ids, func(a, b work.ID) int { return slices.Compare(a[:], b[:]) })
		route.Active = ids
		s.state.Routes = append(s.state.Routes, route)
	}
	return nil
}

func (s *previewReview) readSubjects(ctx context.Context) error {
	scope := s.state.Scope
	rows, err := s.tx.Query(ctx, `
SELECT DISTINCT subject_id FROM preview_access_issuances
WHERE (org_id,group_id,trust_generation,agent_id,enrollment_generation)=($1,$2,$3,$4,$5)
  AND revoked_at IS NULL AND expires_at>transaction_timestamp()
ORDER BY subject_id LIMIT 1025`, postgresID(scope.Organization), postgresID(scope.Group), s.state.Trust, postgresID(scope.Agent), scope.Enrollment)
	if err != nil {
		return databaseError("could not read preview subjects", err)
	}
	subjects, err := pgx.CollectRows(rows, previewID)
	if err != nil {
		return databaseError("could not read preview subject IDs", err)
	}
	if len(subjects) > 1024 {
		return errcode.RES002
	}
	for _, subject := range subjects {
		if err := s.q.BindIdentitySubject(ctx, postgresID(subject)); err != nil {
			return databaseError("could not bind preview subject", err)
		}
		if err := s.grants(ctx, subject); err != nil {
			return err
		}
	}
	return nil
}

// Member codes require a live originating login for their full lifetime.
// A share may outlive the issuer's login, but not withdrawal of its issuer's
// administrative authority, credential generation, or the original preview.
const reviewGrants = `
SELECT i.id,i.project_id,i.environment_id,i.number,i.candidate_generation::bigint,i.head_sha,i.host::text,
       i.kind,i.issued_at,i.exchange_before,i.expires_at
FROM preview_access_issuances i
JOIN memberships m ON (m.org_id,m.user_id)=(i.org_id,i.subject_id)
JOIN users u ON (u.id,u.credential_generation)=(i.subject_id,i.credential_generation)
JOIN human_sessions h ON (h.id,h.user_id,h.credential_generation,h.trust_generation)=
 (i.session_id,i.subject_id,i.credential_generation,i.trust_generation)
WHERE (i.org_id,i.group_id,i.trust_generation,i.agent_id,i.enrollment_generation,i.subject_id)=($1,$2,$3,$4,$5,$6)
 AND u.installation_id=$7 AND i.revoked_at IS NULL AND u.disabled_at IS NULL AND m.revoked_at IS NULL
 AND i.expires_at>transaction_timestamp() AND i.issued_at<=transaction_timestamp()
 AND (m.role='admin' OR (m.role='member' AND i.kind='member' AND EXISTS(
    SELECT FROM project_grants g WHERE (g.org_id,g.project_id,g.user_id)=(i.org_id,i.project_id,i.subject_id)
      AND g.revoked_at IS NULL)))
 AND (i.kind<>'member' OR i.expires_at<=h.expires_at)
 AND ((i.kind='share' AND i.id<>$8) OR (h.revoked_at IS NULL AND h.expires_at>transaction_timestamp()))
`

func (s *previewReview) grants(ctx context.Context, subject work.ID) error {
	scope := s.state.Scope
	rows, err := s.tx.Query(ctx, reviewGrants, postgresID(scope.Organization), postgresID(scope.Group), s.state.Trust, postgresID(scope.Agent),
		scope.Enrollment, postgresID(subject), postgresID(scope.Installation), pgtype.UUID{Bytes: s.requested, Valid: true})
	if err != nil {
		return databaseError("could not validate preview grants", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, project, env pgtype.UUID
		var c previewaccess.Candidate
		var kind string
		var issued, before, until time.Time
		if err := rows.Scan(&id, &project, &env, &c.Number, &c.Generation, &c.Head, &c.Host, &kind, &issued, &before, &until); err != nil {
			return databaseError("could not verify preview grant", err)
		}
		active, ok := s.candidates[env.Bytes]
		c.Project, c.Environment, c.Application, c.Expires = project.Bytes, env.Bytes, active.Application, active.Expires
		if !ok || active != c {
			continue
		}
		ticket := previewaccess.Ticket{Scope: scope, Candidate: c, Trust: s.state.Trust, ID: id.Bytes, Subject: subject, Kind: kind,
			Issued: issued.UnixMicro(), ExchangeBefore: before.UnixMicro(), Expires: until.UnixMicro()}
		if kind == previewaccess.Share {
			ticket.Subject = work.ID{}
		}
		if !ticket.Valid() {
			continue
		}
		s.active[c.Environment] = append(s.active[c.Environment], ticket.ID)
		if ticket.ID == s.requested && before.After(s.now) && issued.Add(previewaccess.ExchangeTTL).After(s.now) {
			s.ticket = ticket
		}
	}
	return databaseError("could not complete preview review", rows.Err())
}
