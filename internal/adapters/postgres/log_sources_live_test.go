package postgres

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

func TestWorkloadLogSourcesLive(t *testing.T) {
	ctx, worker := openWorkFixture(t)
	org := scopeA.Ref().OrganizationID
	unplaced := ports.LogSession{Installation: scopeA.Ref().InstallationID, Organization: org, Session: ports.AgentSessionRef{
		AgentID: workID("00000000-0000-4000-8000-0000000000a6"), SessionID: workID("00000000-0000-4000-8000-0000000007a1"),
		TrustGeneration: 1, EnrollmentGeneration: 1}}
	sources, err := worker.PlacedLogSources(ctx, unplaced)
	if err != nil || len(sources) != 0 {
		t.Fatalf("an agent without placements opened log sources: %v, %v", sources, err)
	}
	if _, err := worker.LogSessionAuthority(ctx, unplaced); !errors.Is(err, errcode.AGENT003) {
		t.Fatalf("a session without a checkpoint was trusted for logs: %v", err)
	}
	foreign := unplaced
	foreign.Installation = ports.ID{1}
	if _, err := worker.PlacedLogSources(ctx, foreign); !errors.Is(err, errcode.AGENT003) {
		t.Fatalf("another installation's session listed log sources: %v", err)
	}
	_, api := openFixture(t, API)
	if _, err := api.PlacedLogSources(ctx, unplaced); !errors.Is(err, errcode.AGENT003) {
		t.Fatalf("the API role listed log sources: %v", err)
	}
	if _, err := api.LogSessionAuthority(ctx, unplaced); !errors.Is(err, errcode.AGENT003) {
		t.Fatalf("the API role read a log session: %v", err)
	}
}
