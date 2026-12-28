package postgres

import (
	"context"
	"testing"
	"time"

	sqlgen "github.com/codename-dev/codename/internal/gen/sql"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/jackc/pgx/v5"
)

// TestLateFinalReportAfterLeaseExpiryConverges (data review 5): a final
// report of the current attempt that arrives after its lease expired, before
// the deadline holds the step, settles the operation as the hold and the
// report would. The agent resends it after it reconnects, and every delivery
// converges on the same state.
func TestLateFinalReportAfterLeaseExpiryConverges(t *testing.T) {
	for index, report := range []struct {
		Phase, Want   string
		Confirmations int
		Acquire       error
	}{
		{"Rejected", "Failed", 1, errcode.WORK003},
		{"ResultUnknown", "Held", 0, errcode.WORK002},
		{"Completed", "Queued", 1, ErrAlreadyDone},
	} {
		t.Run(report.Phase, func(t *testing.T) {
			ctx, worker := openWorkFixture(t)
			_, api := openFixture(t, API)
			admin := connectFixtureAdmin(t, ctx)
			// No notice: the dispatch tests that follow expect none left.
			n := createOperationFixture(t, ctx, api, 60+byte(index), false, false)
			insertFixtureStep(t, ctx, worker, n, true)
			fence, err := worker.Acquire(ctx, fixtureStepKey(n))
			requireOK(t, err)
			signFixtureStep(t, ctx, worker, fence, time.Now().Add(-2*time.Minute))
			expireFixtureLease(t, ctx, worker, fence.Key)
			reconnected := reconnectFixtureAgent(t, ctx, admin)
			deliver := func(phase string) {
				t.Helper()
				requireOK(t, worker.InTenantTx(ctx, scopeA, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
					return fixtureSessionReceipt(ctx, tx, fence, reconnected, phase, []byte("late "+phase))
				}))
			}
			scope := fixtureOrganizationScope(t, n.OrganizationID)
			for range 2 {
				deliver(report.Phase)
				requireOK(t, worker.HoldUnacknowledged(ctx, n.OrganizationID))
				requireOK(t, worker.ReconcileHeldReceipts(ctx, scope))
				assertHeldReconciliation(t, ctx, admin, n.OperationID, report.Want, report.Confirmations, 1)
				assertFixtureReceipts(t, ctx, admin, n.OperationID, 1)
				_, err = worker.Acquire(ctx, fence.Key)
				wantError(t, err, report.Acquire)
			}
			if report.Phase != "ResultUnknown" {
				return
			}
			// The completion of the held attempt still confirms it.
			for range 2 {
				deliver("Completed")
				assertHeldReconciliation(t, ctx, admin, n.OperationID, "Prepare", 1, 1)
				assertFixtureReceipts(t, ctx, admin, n.OperationID, 2)
				_, err = worker.Acquire(ctx, fence.Key)
				wantError(t, err, ErrAlreadyDone)
			}
		})
	}
}

// TestStoredUnsettledReportReachesItsHold (data review 5): a final report
// stored while issuance was locked did not settle its step. Once the lease
// expires, the deadline holds the step and the stored report settles it.
func TestStoredUnsettledReportReachesItsHold(t *testing.T) {
	for index, report := range []struct{ Phase, Expected string }{{"Rejected", "Failed"}, {"Completed", "Prepare"}} {
		t.Run(report.Phase, func(t *testing.T) {
			ctx, worker := openWorkFixture(t)
			_, api := openFixture(t, API)
			admin := connectFixtureAdmin(t, ctx)
			n := createOperationFixture(t, ctx, api, 63+byte(index), false, false)
			insertFixtureStep(t, ctx, worker, n, true)
			fence, err := worker.Acquire(ctx, fixtureStepKey(n))
			requireOK(t, err)
			signFixtureStep(t, ctx, worker, fence, time.Now().Add(-2*time.Minute))
			installation := scopeA.Ref().InstallationID
			defer clearFixtureHistoryLock(ctx, admin, installation)
			_, err = admin.Exec(ctx, "UPDATE codename.installations SET issuance_locked=true,issuance_lock_reason='cp-history-regressed' WHERE id=$1", installation)
			requireOK(t, err)
			requireOK(t, worker.InTenantTx(ctx, scopeA, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
				return fixtureNodeReceipt(ctx, tx, fence, report.Phase, []byte("report stored during history lock"))
			}))
			clearFixtureHistoryLock(ctx, admin, installation)
			// The live lease still waits for the attempt.
			requireOK(t, worker.HoldUnacknowledged(ctx, n.OrganizationID))
			assertHeldReconciliation(t, ctx, admin, n.OperationID, "Queued", 0, 1)
			expireFixtureLease(t, ctx, worker, fence.Key)
			requireOK(t, worker.HoldUnacknowledged(ctx, n.OrganizationID))
			assertHeldReconciliation(t, ctx, admin, n.OperationID, "Held", 0, 1)
			scope := fixtureOrganizationScope(t, n.OrganizationID)
			for range 2 {
				requireOK(t, worker.ReconcileHeldReceipts(ctx, scope))
				assertHeldReconciliation(t, ctx, admin, n.OperationID, report.Expected, 1, 1)
			}
		})
	}
}

// TestExpiredAcknowledgementsSkipOtherGenerations (data review 8): attempts
// of operations from a previous trust generation never settle, so they do not
// take the batch of due attempts from operations of the current generation.
func TestExpiredAcknowledgementsSkipOtherGenerations(t *testing.T) {
	checkExpiredGenerationBatch(t, 70, false)
}

func TestExpiredEdgeStepsSkipOtherGenerations(t *testing.T) {
	checkExpiredGenerationBatch(t, 90, true)
}

func checkExpiredGenerationBatch(t *testing.T, first byte, edge bool) {
	t.Helper()
	ctx, worker := openWorkFixture(t)
	_, api := openFixture(t, API)
	admin := connectFixtureAdmin(t, ctx)
	prepare := func(id byte, generation work.Generation) ports.DispatchNotice {
		t.Helper()
		n := createOperationFixtureAt(t, ctx, api, id, generation, false, false)
		insertFixtureStep(t, ctx, worker, n, true)
		fence, err := worker.Acquire(ctx, fixtureStepKey(n))
		requireOK(t, err)
		if edge {
			// An unsigned intent isolates the edge expiry query. The generic
			// acknowledgement scan only sees issued envelopes.
			_, err = admin.Exec(ctx, "UPDATE codename.operations SET action='planRouteSet' WHERE org_id=$1 AND id=$2",
				n.OrganizationID, work.ID(n.OperationID))
			requireOK(t, err)
			insertFixtureSigningIntent(t, ctx, worker, fence, time.Now().Add(-2*time.Minute), 30*time.Second, "edge", "ApplyRoute", workID(defaultWorkResource))
			expireFixtureLease(t, ctx, worker, fence.Key)
		} else {
			signFixtureStep(t, ctx, worker, fence, time.Now().Add(-2*time.Minute))
		}
		return n
	}
	var previous []ports.DispatchNotice
	for id := range byte(16) {
		previous = append(previous, prepare(first+id, 1))
	}
	installation := scopeA.Ref().InstallationID
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, err := admin.Exec(cleanup, "UPDATE codename.installations SET trust_generation=1 WHERE id=$1", installation)
		requireOK(t, err)
		// Hold the previous generation's attempts, so they do not take the
		// batch from the operations of the tests that follow.
		for range 2 {
			requireOK(t, worker.HoldUnacknowledged(cleanup, scopeA.Ref().OrganizationID))
		}
	})
	_, err := admin.Exec(ctx, "UPDATE codename.installations SET trust_generation=2 WHERE id=$1", installation)
	requireOK(t, err)
	current := prepare(first+16, 2)
	requireOK(t, worker.HoldUnacknowledged(ctx, current.OrganizationID))
	assertHeldReconciliation(t, ctx, admin, current.OperationID, "Held", 0, 1)
	for _, n := range previous {
		assertHeldReconciliation(t, ctx, admin, n.OperationID, "Queued", 0, 1)
	}
}

func connectFixtureAdmin(t *testing.T, ctx context.Context) *pgx.Conn {
	t.Helper()
	admin, err := pgx.Connect(ctx, fixtureDSN(t, "test_admin"))
	requireOK(t, err)
	t.Cleanup(func() { _ = admin.Close(context.WithoutCancel(ctx)) })
	return admin
}

func fixtureOrganizationScope(t *testing.T, org work.ID) model.TenantScope {
	t.Helper()
	installation := scopeA.Ref().InstallationID
	principal, err := model.NewSubject(model.SubjectID(installation), model.SubjectSystem)
	requireOK(t, err)
	scope, err := model.NewTenantScope(principal, work.ScopeOrganization, model.ScopeRef{InstallationID: installation, OrganizationID: org})
	requireOK(t, err)
	return scope
}

// expireFixtureLease ends the attempt's lease as its deadline would.
func expireFixtureLease(t *testing.T, ctx context.Context, worker *Store, key ports.StepKey) {
	t.Helper()
	requireOK(t, worker.inWorkerTx(ctx, key.OrganizationID, func(tx pgx.Tx, _ *sqlgen.Queries) error {
		_, err := tx.Exec(ctx, `UPDATE operation_steps SET lease_expires_at = clock_timestamp() - interval '1 second'
			WHERE (org_id,operation_id,step_no)=($1,$2,$3)`, postgresID(key.OrganizationID), postgresID(work.ID(key.OperationID)), int32(key.Step))
		return err
	}))
}

// reconnectFixtureAgent replaces the fixture agent's session as a reconnect
// does, and restores the fixture session after the test.
func reconnectFixtureAgent(t *testing.T, ctx context.Context, admin *pgx.Conn) work.ID {
	t.Helper()
	agent := workID("00000000-0000-4000-8000-0000000000a6")
	original, reconnected := workID("00000000-0000-4000-8000-0000000000c2"), workID("00000000-0000-4000-8000-0000000000c3")
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanup, "UPDATE codename.agent_progress_checkpoints SET active_session_id=$2 WHERE agent_id=$1",
			postgresID(agent), postgresID(original))
	})
	_, err := admin.Exec(ctx, "UPDATE codename.agent_progress_checkpoints SET active_session_id=$2 WHERE agent_id=$1",
		postgresID(agent), postgresID(reconnected))
	requireOK(t, err)
	return reconnected
}

func assertFixtureReceipts(t *testing.T, ctx context.Context, admin *pgx.Conn, operation model.OperationID, want int) {
	t.Helper()
	var receipts int
	requireOK(t, admin.QueryRow(ctx, "SELECT count(*) FROM codename.work_receipts WHERE operation_id=$1",
		postgresID(work.ID(operation))).Scan(&receipts))
	if receipts != want {
		t.Fatalf("the operation stored %d receipts, want %d", receipts, want)
	}
}
