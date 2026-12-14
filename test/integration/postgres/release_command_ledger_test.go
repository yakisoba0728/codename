//go:build integration

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/releases/releasecmd"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// The ledger of the fixture's revision e8 keeps one run per run number. A
// retry of the failed idempotent run keeps its run ID, and the stored
// operation, placement and command never change (F-DEP-006, D-055 5).
func TestReleaseCommandLedgerKeepsRunIDsAcrossRetry(t *testing.T) {
	ctx, _, dsns := releasedOCIFixture(t, (work.Digest{0x75}).String())
	installation := work.ID{6: 0x40, 8: 0x80, 15: 1}
	org, project, environment := mustID(t, historyOrg), mustID(t, "00000000-0000-4000-8000-0000000000a2"),
		mustID(t, "00000000-0000-4000-8000-0000000000a3")
	app, revision := mustID(t, "00000000-0000-4000-8000-0000000000a8"), mustID(t, "00000000-0000-4000-8000-0000000000e8")
	placement, operation := mustID(t, "00000000-0000-4000-8000-0000000000e4"), mustID(t, historyOwn)
	worker, err := postgres.OpenWorker(ctx, dsns["worker"], installation, 2, time.Minute)
	require(t, err)
	defer worker.Close()
	actor, err := model.NewSubject(model.SubjectID(newFixtureID(t)), model.SubjectSystem)
	require(t, err)
	scope, err := model.NewTenantScope(actor, work.ScopeEnvironment, model.ScopeRef{InstallationID: installation,
		OrganizationID: org, ProjectID: project, EnvironmentID: environment})
	require(t, err)
	request := releasecmd.Request{Operation: operation, Placement: placement,
		Command: releasecmd.Command{Argv: []string{"/app/migrate"}, Idempotent: true}}
	decideAndRecord := func(want releasecmd.Action) releasecmd.Run {
		t.Helper()
		ledger, err := worker.ReleaseCommandLedger(ctx, scope, app, revision)
		require(t, err)
		decision, err := ledger.Decide(request)
		require(t, err)
		if decision.Action != want {
			t.Fatalf("decision %+v, want action %d", decision, want)
		}
		require(t, worker.RecordReleaseCommandRun(ctx, scope, app, revision, decision.Run))
		return decision.Run
	}
	settle := func(run releasecmd.Run, phase releasecmd.Phase) {
		t.Helper()
		run.Phase = phase
		require(t, worker.RecordReleaseCommandRun(ctx, scope, app, revision, run))
	}

	started := decideAndRecord(releasecmd.Start)
	if started.ID != work.ReleaseRunID(org, app, revision, 1) {
		t.Fatalf("first run ID %s", started.ID)
	}
	require(t, worker.RecordReleaseCommandRun(ctx, scope, app, revision, started))
	settle(started, releasecmd.Failed)
	retried := decideAndRecord(releasecmd.Retry)
	if retried.ID != started.ID {
		t.Fatalf("retry changed the run ID from %s to %s", started.ID, retried.ID)
	}
	settle(retried, releasecmd.Succeeded)
	ledger, err := worker.ReleaseCommandLedger(ctx, scope, app, revision)
	require(t, err)
	if len(ledger.Runs) != 1 || ledger.Runs[0].Phase != releasecmd.Succeeded || ledger.Runs[0].Operation != operation {
		t.Fatalf("stored ledger %+v", ledger.Runs)
	}
	decision, err := ledger.Decide(request)
	if err != nil || decision.Action != releasecmd.Skip || decision.Run.ID != started.ID {
		t.Fatalf("redeploy after success decided %+v: %v", decision, err)
	}

	moved := ledger.Runs[0]
	moved.Placement = newFixtureID(t)
	reopened := ledger.Runs[0]
	reopened.Phase = releasecmd.Pending
	for _, run := range []releasecmd.Run{moved, reopened} {
		expectCode(t, worker.RecordReleaseCommandRun(ctx, scope, app, revision, run), errcode.WORK001)
	}
	if _, err := worker.ReleaseCommandLedger(ctx, scope, work.ID{}, revision); !errors.Is(err, postgres.ErrTenantScope) {
		t.Fatalf("ledger without an application: %v", err)
	}
}
