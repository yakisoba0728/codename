package postgres

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/releases"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestRolloutHistory(t *testing.T) {
	ctx, worker := openWorkFixture(t)
	_, api := openFixture(t, API)
	issue := func(id byte, role, action, phase string) ports.LeaseFence {
		t.Helper()
		n := createOperationFixture(t, ctx, api, id, false, false)
		insertFixtureStep(t, ctx, worker, n, true)
		fence, err := worker.Acquire(ctx, fixtureStepKey(n))
		requireOK(t, err)
		signFixtureStepAction(t, ctx, worker, fence, time.Now(), role, action)
		requireOK(t, worker.InTenantTx(ctx, scopeA, ports.ReadWrite, func(ctx context.Context, tx ports.TenantTx) error {
			return fixtureNodeReceipt(ctx, tx, fence, phase, []byte(phase))
		}))
		return fence
	}
	start := issue(220, "workload", "EnsureRevision", "Completed")
	route := issue(221, "edge", "ApplyRoute", "Completed")
	rejected := issue(222, "edge", "ApplyRoute", "Rejected")

	_, signer := openFixture(t, Signer)
	requireOK(t, signer.InSigningStep(ctx, scopeA.Ref().InstallationID, rejected.Key, func(tx *SigningStepTx) error {
		prior, err := tx.RejectedAttempt(ctx, uint32(rejected.Attempt))
		requireOK(t, err)
		if prior.KeyID != "fixture-signing" || prior.LeaseFence != uint64(rejected.Token) || prior.ResourceFence != 1 ||
			string(prior.Input) != "{}" || !bytes.Equal(prior.Signature, bytes.Repeat([]byte{0xde}, 64)) ||
			string(prior.ReportBytes) != "Rejected" || len(prior.ReportSig) != 64 {
			t.Fatal("rejected attempt lost signed work or receipt evidence")
		}
		_, err = tx.RejectedAttempt(ctx, uint32(rejected.Attempt)+1)
		wantError(t, err, ErrNotFound)
		return nil
	}))
	requireOK(t, signer.InSigningStep(ctx, scopeA.Ref().InstallationID, route.Key, func(tx *SigningStepTx) error {
		_, err := tx.RejectedAttempt(ctx, uint32(route.Attempt))
		wantError(t, err, ErrNotFound)
		return nil
	}))

	requireOK(t, worker.InTenantTx(ctx, scopeA, ports.ReadOnly, func(ctx context.Context, tx ports.TenantTx) error {
		db := tx.(*tenantTx)
		target := releases.Target{
			Ref:        work.TargetRef{TargetID: workID("00000000-0000-4000-8000-0000000000a5")},
			ResourceID: workID("00000000-0000-4000-8000-0000000000a8"),
		}
		revision := work.ID{7}
		events, err := db.slotEvents(ctx, target, func(input []byte, retire bool) (work.ID, uint64, bool) {
			return revision, 4, !retire && string(input) == "{}"
		})
		requireOK(t, err)
		want := releases.SlotEvent{Operation: work.ID(start.Key.OperationID), Revision: revision, Ordinal: 4}
		if !slices.Contains(events, want) {
			t.Fatal("missing completed start")
		}
		decode := func(input []byte) ([]releases.RouteEvent, bool) {
			return []releases.RouteEvent{{Revision: revision, Target: target.Ref.TargetID}}, string(input) == "{}"
		}
		operations := []releases.SlotEvent{want, {Operation: work.ID(rejected.Key.OperationID)}}
		routes, err := db.slotRoutes(ctx, operations, decode)
		requireOK(t, err)
		if len(routes) != 0 {
			t.Fatal("a rejected or unrelated route counted")
		}
		operations = append(operations, releases.SlotEvent{Operation: work.ID(route.Key.OperationID)})
		routes, err = db.slotRoutes(ctx, operations, decode)
		requireOK(t, err)
		expected := releases.RouteEvent{Operation: work.ID(route.Key.OperationID), Revision: revision, Target: target.Ref.TargetID}
		if len(routes) != 1 || routes[0] != expected {
			t.Fatalf("completed routes = %+v", routes)
		}
		return nil
	}))
}
