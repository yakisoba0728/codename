package postgres

import (
	"context"
	"errors"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ExpirePreviewCandidates uses the same installation dispatch index as GitHub
// intake. RLS restricts the index to the local installation. Every tenant is
// visited in its own short transaction, even when a different tenant fails.
func (s *Store) ExpirePreviewCandidates(ctx context.Context, installation work.ID) error {
	if s.role != API || installation == (work.ID{}) {
		return ErrTenantScope
	}
	return s.visitPreviewOrganizations(ctx, installation, func(org pgtype.UUID) error { return s.expirePreviews(ctx, installation, org) })
}

func (s *Store) visitPreviewOrganizations(ctx context.Context, installation work.ID, visit func(pgtype.UUID) error) error {
	var after pgtype.UUID
	var first error
	for ctx.Err() == nil {
		orgs, err := s.previewOrganizations(ctx, installation, after)
		if err != nil {
			return errors.Join(first, err)
		}
		for _, org := range orgs {
			if err := visit(org); err != nil && first == nil {
				first = err
			}
			after = org
		}
		if len(orgs) < 100 {
			break
		}
	}
	return errors.Join(first, ctx.Err())
}

func (s *Store) previewOrganizations(ctx context.Context, installation work.ID, after pgtype.UUID) ([]pgtype.UUID, error) {
	var orgs []pgtype.UUID
	err := s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := sqlgen.New(tx).BindInstallation(ctx, postgresID(installation)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT org_id FROM dispatch_organizations
 WHERE ($1::uuid IS NULL OR org_id > $1) ORDER BY org_id LIMIT 100`, after)
		if err != nil {
			return err
		}
		orgs, err = pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
		return err
	})
	return orgs, err
}

// The expiry and the retirement intent are atomic. An observation already
// updating this PR wins the row lock. A later observation retains its lookup
// fence and may reopen only a new generation. Never clear a live lookup here.
const retireExpiredPreviews = `
WITH due AS (
 SELECT p.org_id, p.group_id, p.number, p.candidate_generation
 FROM preview_pulls p
 JOIN organizations org ON org.id=p.org_id AND org.installation_id=$2
 JOIN installations i ON i.id=org.installation_id
 WHERE p.org_id=$1 AND p.phase='active' AND p.expires_at <= statement_timestamp()
   AND NOT i.restore_locked AND NOT i.upgrade_failed_locked AND NOT i.issuance_locked
 ORDER BY p.expires_at, p.group_id, p.number
 LIMIT 100 FOR UPDATE OF p SKIP LOCKED
), retired AS (
 UPDATE preview_pulls p SET phase='retired', reason='expired', expires_at=NULL
 FROM due
 WHERE (p.org_id,p.group_id,p.number,p.candidate_generation) =
       (due.org_id,due.group_id,due.number,due.candidate_generation)
   AND p.phase='active' AND p.expires_at <= statement_timestamp()
 RETURNING p.org_id,p.group_id,p.number,p.candidate_generation,p.observed_fence_no
)
INSERT INTO preview_work(org_id,group_id,number,effect,candidate_generation,reason,observed_fence_no)
SELECT org_id,group_id,number,'retire',candidate_generation,'expired',observed_fence_no FROM retired`

func (s *Store) expirePreviews(ctx context.Context, installation work.ID, org pgtype.UUID) error {
	return s.inTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		scope := sqlgen.BindWorkerScopeParams{OrgID: org, InstallationID: postgresID(installation)}
		if err := sqlgen.New(tx).BindWorkerScope(ctx, scope); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, retireExpiredPreviews, org, scope.InstallationID)
		return databaseError("could not queue retirement for expired preview candidates", err)
	})
}
