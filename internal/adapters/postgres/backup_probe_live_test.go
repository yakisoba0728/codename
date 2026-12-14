package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/codename-dev/codename/internal/ports"
)

func TestBackupProbeLocksInstallationBeforeOrganizationAndRetriesAfterCancel(t *testing.T) {
	f := openBackupScheduleFixture(t)
	policy, _ := f.policy(0)
	probe := ports.BackupProbe{
		Organization: f.ref.OrganizationID, Destination: f.record(policy).DestinationID.Bytes,
		Subject: scopeA.Subject().ID(), Request: ports.RequestID(newScheduleID(t)), Generation: 1,
	}

	// Revocation holds only the organization lock. Once the probe queues behind
	// it, the probe must already exclude shared installation locks.
	err := f.api.InTenantTx(f.ctx, scopeA, ports.Revocation, func(ctx context.Context, tenant ports.TenantTx) error {
		wait, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			_, err := f.worker.ProbeBackupDestination(wait, probe, func(context.Context, BackupProbeGrant) error {
				t.Error("verification started while the organization was locked")
				return nil
			})
			done <- err
		}()
		tx := tenant.(*tenantTx).raw
		waitForBackupProbeLock(t, ctx, tx, done)
		var available bool
		requireOK(t, tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock_shared(
			hashtextextended('codename.trust:' || $1::uuid::text, 0))`, postgresID(f.ref.InstallationID)).Scan(&available))
		if available {
			t.Error("probe waited for the organization without first locking the installation")
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled lock wait returned %v", err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return nil
	})
	requireOK(t, err)

	// Cancellation after verification must roll back both the observation and
	// audit, even when the verifier returned success.
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	result, err := f.worker.ProbeBackupDestination(ctx, probe, func(context.Context, BackupProbeGrant) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || result != (ports.BackupProbeResult{}) {
		t.Fatalf("canceled verification returned %+v, %v", result, err)
	}
	var unchanged bool
	requireOK(t, f.admin.QueryRow(f.ctx, `SELECT checked_at IS NULL AND NOT EXISTS (
		SELECT FROM codename.audit_events WHERE org_id=$1 AND request_id=$3)
		FROM codename.backup_destinations WHERE org_id=$1 AND id=$2`,
		probe.Organization, probe.Destination, ports.ID(probe.Request)).Scan(&unchanged))
	if !unchanged {
		t.Fatal("canceled probe left an observation or audit event")
	}

	result, err = f.worker.ProbeBackupDestination(f.ctx, probe, func(context.Context, BackupProbeGrant) error { return nil })
	requireOK(t, err)
	if !result.Reachable || result.CheckedAt.IsZero() {
		t.Fatalf("retry did not record a successful probe: %+v", result)
	}
}

func waitForBackupProbeLock(t *testing.T, ctx context.Context, tx pgx.Tx, done <-chan error) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		requireOK(t, tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks
			WHERE locktype='advisory' AND NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))`).Scan(&waiting))
		if waiting {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("probe finished before waiting for the organization: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
}
