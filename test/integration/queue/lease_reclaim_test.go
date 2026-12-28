//go:build integration

package queue_test

import (
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

// TestLeaseReclaim pins what happens to a step whose lease holder stopped
// renewing (crash, disconnect or stall): the lease is reclaimed on the
// database clock, and the former holder's fence can no longer commit.
func TestLeaseReclaim(t *testing.T) {
	t.Parallel()
	f := setup(t, "reference")
	t.Run("expired local lease is reclaimed and the stale fence is dead", f.reclaimLocal)
	t.Run("expired lease with an issued effect holds and the stale fence is dead", f.reclaimIssued)
}

// leaseExpired waits until the database clock passes the step's lease expiry.
func (f *fixture) leaseExpired(t *testing.T, n ports.DispatchNotice) {
	t.Helper()
	waitUntil(t, 2*leaseTTL+3*time.Second, func() bool {
		var expired bool
		must(t, f.admin.QueryRow(f.ctx, `SELECT coalesce(lease_expires_at <= clock_timestamp(), false)
			FROM operation_steps WHERE org_id=$1 AND operation_id=$2`,
			n.OrganizationID.String(), ports.ID(n.OperationID).String()).Scan(&expired))
		return expired
	})
}

func (f *fixture) reclaimLocal(t *testing.T) {
	n := f.newOperation(t, 21, 1, false)
	stale, err := f.worker.Acquire(f.ctx, key(n, holderA))
	must(t, err)
	if stale.Token != 1 || stale.Attempt != 1 {
		t.Fatalf("first lease = fence %d attempt %d", stale.Token, stale.Attempt)
	}
	// A live lease is not reclaimable by another holder.
	_, err = f.worker.Acquire(f.ctx, key(n, holderB))
	expect(t, err, postgres.ErrLeaseBusy)

	f.leaseExpired(t, n)
	// The lapsed holder can neither renew nor commit, even before anyone reclaims.
	_, err = f.worker.Renew(f.ctx, stale)
	expect(t, err, postgres.ErrFenceLost)
	expect(t, f.worker.Complete(f.ctx, stale, result(stale, runtime.OutcomeObserved)), postgres.ErrFenceLost)

	reclaimed, err := f.worker.Acquire(f.ctx, key(n, holderB))
	must(t, err)
	if reclaimed.Token != stale.Token+1 || reclaimed.Attempt != stale.Attempt+1 || reclaimed.Key.HolderID != holderB {
		t.Fatalf("reclaimed lease = holder %v fence %d attempt %d", reclaimed.Key.HolderID, reclaimed.Token, reclaimed.Attempt)
	}

	// After the reclaim the former holder stays fenced out of every write.
	_, err = f.worker.Renew(f.ctx, stale)
	expect(t, err, postgres.ErrFenceLost)
	expect(t, f.worker.Complete(f.ctx, stale, result(stale, runtime.OutcomeObserved)), postgres.ErrFenceLost)
	expect(t, f.worker.Complete(f.ctx, stale, result(stale, runtime.OutcomeUnknown)), postgres.ErrFenceLost)
	if completed, phase := f.state(t, n); completed || phase == "Held" || f.fence(t, n) != 2 {
		t.Fatalf("stale holder changed the step: completed=%v phase=%s fence=%d", completed, phase, f.fence(t, n))
	}

	// The new holder, and only the new holder, commits.
	must(t, f.worker.Complete(f.ctx, reclaimed, result(reclaimed, runtime.OutcomeObserved)))
	if completed, _ := f.state(t, n); !completed {
		t.Fatal("reclaiming holder could not commit")
	}
	// Once the step is committed the stale holder learns it is done, not that it may retry.
	expect(t, f.worker.Complete(f.ctx, stale, result(stale, runtime.OutcomeObserved)), postgres.ErrAlreadyDone)
}

func (f *fixture) reclaimIssued(t *testing.T) {
	n := f.newOperation(t, 22, 1, true)
	stale, err := f.worker.Acquire(f.ctx, key(n, holderA))
	must(t, err)
	f.signedIntent(t, stale)

	f.leaseExpired(t, n)
	// The envelope may have caused an effect, so the step is never leased again:
	// the operation settles Held(result-unknown) and the fence does not advance.
	for range 2 {
		_, err = f.worker.Acquire(f.ctx, key(n, holderB))
		expect(t, err, errcode.WORK002)
	}
	if completed, phase := f.state(t, n); completed || phase != "Held" || f.fence(t, n) != 1 {
		t.Fatalf("issued effect was not held: completed=%v phase=%s fence=%d", completed, phase, f.fence(t, n))
	}
	var reason string
	must(t, f.admin.QueryRow(f.ctx, "SELECT coalesce(reason,'') FROM operations WHERE org_id=$1 AND id=$2",
		n.OrganizationID.String(), ports.ID(n.OperationID).String()).Scan(&reason))
	if reason != "result-unknown" {
		t.Fatalf("held reason = %q, want result-unknown", reason)
	}

	// The disconnected holder cannot renew or settle the held step.
	_, err = f.worker.Renew(f.ctx, stale)
	if err == nil {
		t.Fatal("stale fence renewed a held step")
	}
	for _, outcome := range []runtime.Outcome{runtime.OutcomeObserved, runtime.OutcomeRejected} {
		if err := f.worker.Complete(f.ctx, stale, result(stale, outcome)); err == nil {
			t.Fatalf("stale fence committed %v on a held step", outcome)
		}
	}
	if completed, phase := f.state(t, n); completed || phase != "Held" || f.fence(t, n) != 1 {
		t.Fatalf("stale fence changed the held step: completed=%v phase=%s fence=%d", completed, phase, f.fence(t, n))
	}
}
