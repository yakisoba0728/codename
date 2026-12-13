package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/plans/deploy"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestRestoredCancellationsDoNotReissueWork(t *testing.T) {
	ctx, worker := openWorkFixture(t)
	_, api := openFixture(t, API)
	admin := connectFixtureAdmin(t, ctx)
	preserveDispatchSchedule(t, ctx, admin, scopeA.Ref().OrganizationID)
	install := scopeA.Ref().InstallationID
	old := createOperationFixture(t, ctx, api, 244, false, false)
	signed := createOperationFixture(t, ctx, api, 245, false, false)
	for _, n := range []ports.DispatchNotice{old, signed} {
		insertFixtureStep(t, ctx, worker, n, true)
		lease, err := worker.Acquire(ctx, fixtureStepKey(n))
		requireOK(t, err)
		if n.OperationID == signed.OperationID {
			signFixtureStep(t, ctx, worker, lease, time.Now().Add(-2*time.Minute))
		}
		requireOK(t, api.InTenantTx(ctx, scopeA, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
			return tx.(*tenantTx).requestCancellation(ctx, work.ID(n.OperationID))
		}))
		if n.OperationID == signed.OperationID {
			requireOK(t, worker.InTenantTx(ctx, scopeA, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
				return fixtureNodeReceipt(ctx, tx, lease, "ResultUnknown", []byte("restore unknown"))
			}))
		}
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, err := admin.Exec(cleanup, "UPDATE codename.installations SET trust_generation=1,restore_locked=false WHERE id=$1", install)
		requireOK(t, err)
	})
	_, err := admin.Exec(ctx, "UPDATE codename.installations SET trust_generation=2,restore_locked=true WHERE id=$1", install)
	requireOK(t, err)
	check := func(n ports.DispatchNotice, want string, audits int) {
		t.Helper()
		var phase string
		var count int
		requireOK(t, admin.QueryRow(ctx, `SELECT phase,
			(SELECT count(*) FROM codename.audit_events WHERE (org_id,operation_id)=($1,$2) AND action='operation.cancel')
			FROM codename.operations WHERE (org_id,id)=($1,$2) AND trust_generation=1`, n.OrganizationID, work.ID(n.OperationID)).Scan(&phase, &count))
		if phase != want || count != audits {
			t.Fatalf("got %s and %d audits, want %s and %d", phase, count, want, audits)
		}
	}
	requireOK(t, worker.HoldUnacknowledged(ctx, old.OrganizationID))
	check(old, "Cancelling", 0)
	check(signed, "Cancelling", 0)
	_, err = admin.Exec(ctx, "UPDATE codename.installations SET restore_locked=false WHERE id=$1", install)
	requireOK(t, err)
	for range 2 {
		requireOK(t, worker.HoldUnacknowledged(ctx, old.OrganizationID))
		check(old, "Cancelled", 1)
		check(signed, "Held", 1)
	}
	_, err = worker.Acquire(ctx, fixtureStepKey(signed))
	wantError(t, err, errcode.AGENT003)
	requireOK(t, worker.InTenantTx(ctx, scopeA, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
		db := tx.(*tenantTx)
		_, err := db.reviewUnknownEffect(ctx, signed.OperationID, deploy.Retry)
		wantError(t, err, errcode.REQ006)
		hold := deploymentHold{Parent: signed.OperationID, RestoredFrom: 1, Reason: model.ReasonResultUnknown}
		key := fixtureStepKey(signed)
		_, err = db.lockHeldStop(ctx, key, hold)
		wantError(t, err, errcode.PLAN003)
		key.TrustGeneration = 3
		_, err = db.lockHeldStop(ctx, key, hold)
		wantError(t, err, errcode.PLAN003)
		key.TrustGeneration = 2
		other := key
		other.OperationID = old.OperationID
		_, err = db.lockHeldStop(ctx, other, hold)
		wantError(t, err, errcode.PLAN003)
		state, err := db.lockHeldStop(ctx, key, hold)
		if err == nil && (!state.CancelRequestedAt.Valid || state.Reason.String != "result-unknown") {
			t.Fatal("unexpected restored parent")
		}
		return err
	}))
}
