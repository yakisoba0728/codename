package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/recovery"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

func TestBackupInterruptedArchiveCannotBePublished(t *testing.T) {
	f := openBackupScheduleFixture(t)
	policy, _ := f.policy(25 * time.Hour)
	operation, _ := f.admitted(f.api, policy)
	job := f.job(operation)
	fence, _, err := f.worker.StartBackupJob(f.ctx, job)
	requireOK(t, err)
	wrong := fence
	wrong.WorkDigest[0] ^= 1
	if err := f.worker.HoldUnknownBackupJob(f.ctx, job, wrong); !errors.Is(err, ErrFenceLost) {
		t.Fatalf("unrelated lease changed the backup: %v", err)
	}
	requireOK(t, f.worker.HoldUnknownBackupJob(f.ctx, job, fence))
	if err := f.worker.FinishBackupJob(f.ctx, job, fence, ports.BackupArchiveResult{}, nil); !errors.Is(err, errcode.WORK002) {
		t.Fatalf("late finish after unknown result: %v", err)
	}
	var closed bool
	requireOK(t, f.admin.QueryRow(f.ctx, `SELECT b.phase='Failed' AND b.completed_at IS NOT NULL
		AND b.object_key IS NULL AND b.encrypted_manifest_digest IS NULL AND b.encrypted_artifact_digest IS NULL
		AND s.lease_holder IS NULL AND s.lease_expires_at IS NULL AND s.completed_at IS NULL
		FROM codename.backups b JOIN codename.operation_steps s USING (org_id,operation_id)
		WHERE (b.org_id,b.operation_id)=($1,$2) AND s.step_no=1`, f.ref.OrganizationID, operation).Scan(&closed))
	if !closed {
		t.Fatal("held backup retained a lease or a usable archive")
	}
}

func TestImportedBackupSettlementIsLockedAndIdempotent(t *testing.T) {
	f := openBackupScheduleFixture(t)
	policy, _ := f.policy(25 * time.Hour)
	operation, _ := f.admitted(f.api, policy)
	job := f.job(operation)
	fence, _, err := f.worker.StartBackupJob(f.ctx, job)
	requireOK(t, err)
	state := recovery.State{Installation: f.ref.InstallationID, Generation: fence.Key.TrustGeneration}
	tx, err := f.admin.Begin(f.ctx)
	requireOK(t, err)
	defer func() { _ = tx.Rollback(f.ctx) }()
	check := func(phase, operationPhase string, count int) {
		t.Helper()
		var ok bool
		requireOK(t, tx.QueryRow(f.ctx, `SELECT b.phase=$3 AND o.phase=$4::codename.operation_phase
			AND (s.lease_holder IS NULL)=(b.phase='Failed')
			AND (SELECT count(*) FROM codename.audit_events a WHERE (a.org_id,a.operation_id)=($1,$2)
				AND a.safe_fields->>'stage'='restore')=$5
			FROM codename.backups b JOIN codename.operations o ON (o.org_id,o.id)=(b.org_id,b.operation_id)
			JOIN codename.operation_steps s ON (s.org_id,s.operation_id)=(o.org_id,o.id)
			WHERE (b.org_id,b.operation_id)=($1,$2) AND s.step_no=1`, f.ref.OrganizationID, operation, phase, operationPhase, count).Scan(&ok))
		if !ok {
			t.Fatalf("wanted %s/%s with %d restore audit rows", phase, operationPhase, count)
		}
	}
	settle := func() {
		t.Helper()
		requireOK(t, useLoginRecoveryRole(f.ctx, tx, state.Installation))
		requireOK(t, settleImportedBackups(f.ctx, tx, state))
		_, err := tx.Exec(f.ctx, "RESET ROLE")
		requireOK(t, err)
	}
	settle()
	check("Running", "Publish", 0)
	_, err = tx.Exec(f.ctx, "UPDATE codename.installations SET restore_locked=true WHERE id=$1", state.Installation)
	requireOK(t, err)
	settle()
	settle()
	check("Failed", "Held", 1)
	requireOK(t, tx.Rollback(f.ctx))
	requireOK(t, f.worker.HoldUnknownBackupJob(f.ctx, job, fence))
}
