package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/codename-dev/codename/internal/domain/recovery"
	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
)

// The signed dump includes its own Running row, possibly alongside other creates.
// The manifest does not identify a creating operation. None of these rows can
// be published as a successful archive on the strength of the import.
//
// Only the DBA login rotation transaction calls this, after evidence checks and
// the restore lock, before publishing new logins. The recovery role has no
// catalog write grant. Use the worker's tenant policy for the installation owner.
func settleImportedBackups(ctx context.Context, tx pgx.Tx, state recovery.State) error {
	installation := postgresID(state.Installation)
	q := sqlgen.New(tx)
	org, err := q.OwnerOrganization(ctx, installation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return databaseError("could not resolve restored backup owner", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE codename_worker"); err != nil {
		return databaseError("could not assume the backup worker role", err)
	}
	if err := q.BindWorkerScope(ctx, sqlgen.BindWorkerScopeParams{OrgID: org, InstallationID: installation}); err != nil {
		return databaseError("could not bind restored backup owner", err)
	}
	_, err = tx.Exec(ctx, `WITH interrupted AS (
		UPDATE backups b SET phase='Failed', completed_at=clock_timestamp(),
			encrypted_artifact_digest=NULL, encrypted_manifest_digest=NULL, object_key=NULL, verified_at=NULL
		FROM operations o, installations i
		WHERE b.org_id=$1 AND b.installation_id=$2 AND b.phase='Running'
			AND i.id=b.installation_id AND i.restore_locked AND i.trust_generation=$3
			AND (o.org_id,o.id)=(b.org_id,b.operation_id) AND o.trust_generation<=i.trust_generation
			AND o.action='planBackupCreate' AND o.subject_id=b.policy_id
		RETURNING b.org_id,b.operation_id
	), held AS (
		UPDATE operations o SET phase='Held', reason='result-unknown', retry_at=NULL
		FROM interrupted b WHERE (o.org_id,o.id)=(b.org_id,b.operation_id)
			AND o.finished_at IS NULL AND o.phase<>'Held'
		RETURNING o.org_id,o.id,o.actor_id,o.action
	), released AS (
		UPDATE operation_steps s SET lease_holder=NULL, lease_expires_at=NULL
		FROM interrupted b WHERE (s.org_id,s.operation_id)=(b.org_id,b.operation_id)
			AND s.step_no=1 AND s.completed_at IS NULL AND s.lease_holder IS NOT NULL
	)
	INSERT INTO audit_events(org_id,public_id,subject_actor,operation_id,request_id,action,result,safe_fields)
	SELECT org_id,gen_random_uuid(),actor_id,id,id,action,'denied',
		'{"reason":"result-unknown","stage":"restore"}'::jsonb FROM held`, org, installation, state.Generation)
	if err != nil {
		return databaseError("could not settle interrupted restored backups", err)
	}
	return useLoginRecoveryRole(ctx, tx, state.Installation)
}
