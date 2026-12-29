//go:build integration

package postgres_test

import (
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/ports"
)

func TestPreviewBlockedCleanup(t *testing.T) {
	b, _ := newImageBinding(t)
	f := b.setupLivePreview(t)
	pull := ports.PullRequestObservation{Number: 71, Open: true, BaseRepositoryID: 34, HeadRepositoryID: 34, BaseBranch: "stable", Head: strings.Repeat("a", 40)}
	if !f.observe(t, pull).Admitted {
		t.Fatal("initial pull was not admitted")
	}
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, f.actor.ID()))
	current := b.previewCandidate(t)
	if current.OperationRef == nil || current.RetirementBlockerRef != nil {
		t.Fatal("unexpected blocker on a live deployment")
	}
	b.exec(t, "UPDATE codename.operations SET phase='Held',reason='result-unknown' WHERE org_id=$1 AND id=$2", b.org, *current.OperationRef)
	pull.Open = false
	if !f.observe(t, pull).Admitted {
		t.Fatal("close was not admitted")
	}
	require(t, b.store.ReconcilePreviewRetirements(b.ctx, b.installation))
	verify := func(row server.PreviewCandidate) {
		t.Helper()
		if row.Number != 71 || row.RetirementBlockerRef == nil || *row.RetirementBlockerRef != *current.OperationRef ||
			row.RetirementBlockerPhase == nil || *row.RetirementBlockerPhase != "Held" || row.RetiredAt != nil ||
			row.RetirementOperationRef != nil || row.RetirementGeneration == nil || *row.RetirementGeneration != current.Generation {
			t.Fatal("retirement did not identify the held deployment, or reported an unsafe stop")
		}
	}
	verify(b.previewCandidate(t))
	// Additional PRs closed before dispatch may consume the history budget,
	// never the space reserved for workloads still occupying capacity.
	for number := 72; number <= 77; number++ {
		other := pull
		other.Number, other.Open = number, true
		if !f.observe(t, other).Admitted {
			t.Fatal("could not open history fixture")
		}
		other.Open = false
		if !f.observe(t, other).Admitted {
			t.Fatal("could not close history fixture")
		}
	}
	app, _ := b.application(t, "built")
	rows := func() []server.PreviewCandidate {
		t.Helper()
		var detail server.Application
		b.call(t, false, "GET", b.env+"/applications/"+app.String(), b.bearer, nil, 200, &detail)
		if detail.Status.PreviewGroup == nil || len(detail.Status.PreviewGroup.Candidates) != 6 {
			t.Fatal("expected one pending workload and the five most recent other PRs")
		}
		return detail.Status.PreviewGroup.Candidates
	}
	history := rows()
	verify(history[5])
	if history[0].Number != 77 || history[4].Number != 73 {
		t.Fatal("wrong retired PR history")
	}
	pull.Open, pull.Head = true, strings.Repeat("b", 40)
	if !f.observe(t, pull).Admitted {
		t.Fatal("could not reopen the pull")
	}
	require(t, b.store.DispatchPreviewCandidates(b.ctx, b.installation, f.actor.ID()))
	latest := rows()[0]
	verify(latest)
	if latest.OperationRef != nil || latest.ApplicationRef != nil || latest.Generation <= current.Generation {
		t.Fatal("replacement leaked or reused the blocked generation")
	}
}
