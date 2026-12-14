package postgres

import (
	"context"

	"github.com/codename-dev/codename/internal/domain/releases/releasecmd"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5/pgtype"
)

// ReleaseCommandLedger reads the release command runs of an application
// revision under the application's rollout lock (F-DEP-006).
func (store *Store) ReleaseCommandLedger(ctx context.Context, scope model.TenantScope, app, revision work.ID) (releasecmd.Ledger, error) {
	var ledger releasecmd.Ledger
	err := store.inReleaseCommandTx(ctx, scope, app, func(ctx context.Context, db *tenantTx) error {
		var err error
		ledger, err = db.releaseCommandLedger(ctx, app, revision)
		return err
	})
	return ledger, err
}

// RecordReleaseCommandRun stores a run that the ledger's Record accepts: a
// started run as a new row, or the phase of a stored run.
func (store *Store) RecordReleaseCommandRun(ctx context.Context, scope model.TenantScope, app, revision work.ID, run releasecmd.Run) error {
	return store.inReleaseCommandTx(ctx, scope, app, func(ctx context.Context, db *tenantTx) error {
		ledger, err := db.releaseCommandLedger(ctx, app, revision)
		if err != nil {
			return err
		}
		stored := len(ledger.Runs)
		if err := ledger.Record(run); err != nil {
			return err
		}
		if len(ledger.Runs) == stored {
			_, err = db.raw.Exec(ctx, `UPDATE release_command_runs SET phase=$5
WHERE (org_id,application_id,revision_id,run_no)=($1,$2,$3,$4)`,
				db.org(), postgresID(app), postgresID(revision), int64(run.Number), string(run.Phase))
			return databaseError("could not record the release command result", err)
		}
		ref := scope.Ref()
		_, err = db.raw.Exec(ctx, `INSERT INTO release_command_runs (org_id,project_id,environment_id,application_id,
    revision_id,placement_id,operation_id,run_no,run_id,command_digest,idempotent,phase)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			db.org(), postgresID(ref.ProjectID), postgresID(ref.EnvironmentID), postgresID(app), postgresID(revision),
			postgresID(run.Placement), postgresID(run.Operation), int64(run.Number), postgresID(run.ID), run.Digest[:],
			run.Idempotent, string(run.Phase))
		return databaseError("could not record the release command run", err)
	})
}

func (store *Store) inReleaseCommandTx(ctx context.Context, scope model.TenantScope, app work.ID,
	fn func(context.Context, *tenantTx) error) error {
	if err := store.rolloutScope(scope, app); err != nil {
		return err
	}
	return store.InTenantTx(ctx, scope, ports.ReadWrite, func(ctx context.Context, txn ports.TenantTx) error {
		db := txn.(*tenantTx)
		if err := db.lockRollout(ctx, rolloutPosition(scope.Ref(), app)); err != nil {
			return err
		}
		return fn(ctx, db)
	})
}

func (db *tenantTx) releaseCommandLedger(ctx context.Context, app, revision work.ID) (releasecmd.Ledger, error) {
	ledger := releasecmd.Ledger{Organization: work.ID(db.org().Bytes), Application: app, Revision: revision}
	if revision == (work.ID{}) {
		return ledger, errcode.RUN002
	}
	rows, err := db.raw.Query(ctx, `SELECT run_no,run_id,operation_id,placement_id,command_digest,idempotent,phase
FROM release_command_runs WHERE (org_id,application_id,revision_id)=($1,$2,$3) ORDER BY run_no`,
		db.org(), postgresID(app), postgresID(revision))
	if err != nil {
		return ledger, databaseError("could not read the release command runs", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			number                   int64
			id, operation, placement pgtype.UUID
			digest                   []byte
			run                      releasecmd.Run
			phase                    string
		)
		if err := rows.Scan(&number, &id, &operation, &placement, &digest, &run.Idempotent, &phase); err != nil {
			return ledger, databaseError("could not read a release command run", err)
		}
		if number <= 0 || len(digest) != len(run.Digest) {
			return ledger, errcode.RUN002
		}
		run.Number, run.ID, run.Operation, run.Placement = uint64(number), id.Bytes, operation.Bytes, placement.Bytes
		run.Phase = releasecmd.Phase(phase)
		copy(run.Digest[:], digest)
		ledger.Runs = append(ledger.Runs, run)
	}
	return ledger, databaseError("could not read the release command runs", rows.Err())
}
