package bootstrap

import (
	"testing"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/agentwire"
)

func TestRouteReviewRequiresTheSignedDockerReadiness(t *testing.T) {
	step := postgres.ManagedStepEvidence{
		Application: work.ID{1}, Service: work.ID{2}, Revision: work.ID{3}, Placement: work.ID{4},
		Slot: 1, Repository: "registry.example.com/example/app", ImageDigest: work.Digest{5}, Port: 8080,
		Readiness: work.HTTPReadiness{Path: "/live", IntervalSeconds: 10, TimeoutSeconds: 3},
	}
	prepare := func() *agentwire.WorkInput {
		t.Helper()
		_, raw, err := approvedDockerRevision(step)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := agentwire.DecodeEnvelopeInput(raw)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	msg := prepare()
	placed := postgres.PlacedRevision{Port: 8080, Readiness: step.Readiness}
	if !matchesRevisionProbe(msg, placed) {
		t.Fatal("review rejected the signer-derived probe")
	}
	for _, mismatch := range []postgres.PlacedRevision{
		{Port: 8080},
		{Port: 8081, Readiness: step.Readiness},
		{Port: 8080, Readiness: work.HTTPReadiness{Path: "/different", IntervalSeconds: 10, TimeoutSeconds: 3}},
		{Port: 8080, Readiness: work.HTTPReadiness{Path: "/live", IntervalSeconds: 5, TimeoutSeconds: 3}},
		{Port: 8080, Readiness: work.HTTPReadiness{Path: "/live", IntervalSeconds: 10, TimeoutSeconds: 2}},
	} {
		if matchesRevisionProbe(msg, mismatch) {
			t.Fatalf("review accepted a different probe: %+v", mismatch)
		}
	}
	step.Readiness = work.HTTPReadiness{}
	legacy := prepare()
	if matchesRevisionProbe(legacy, placed) || !matchesRevisionProbe(legacy, postgres.PlacedRevision{Port: 8080}) {
		t.Fatal("a legacy permit may only serve the revision with no HTTP probe")
	}
}

func TestConnectorRestoresTheSelectedRevisionsReadiness(t *testing.T) {
	current := postgres.KubernetesStepEvidence{ManagedStepEvidence: postgres.ManagedStepEvidence{
		Service: work.ID{1}, Revision: work.ID{2}, Repository: "registry.example.com/example/app",
		ImageDigest: work.Digest{3}, Port: 8080,
		Readiness: work.HTTPReadiness{Path: "/current", IntervalSeconds: 10, TimeoutSeconds: 3},
	}}
	prior := postgres.PlacedRevision{ID: work.ID{4}, Repository: current.Repository,
		ImageDigest: work.Digest{5}, Port: 9090,
		Readiness: work.HTTPReadiness{Path: "/previous", IntervalSeconds: 4, TimeoutSeconds: 1}}
	for _, tc := range []struct {
		selected postgres.PlacedRevision
		expected work.ID
		want     work.HTTPReadiness
		port     uint32
	}{
		{selectedConnectorRevision(current), prior.ID, current.Readiness, 8080},
		{prior, current.Revision, prior.Readiness, 9090},
	} {
		spec, err := connectorRevisionSpec(current.Service, tc.selected, 2, runtime.KubernetesShift, tc.expected)
		if err != nil {
			t.Fatal(err)
		}
		_, raw, err := agentwire.PrepareKubernetesRevision(spec, "workloads")
		if err != nil {
			t.Fatal(err)
		}
		msg, err := agentwire.DecodeEnvelopeInput(raw)
		if err != nil {
			t.Fatal(err)
		}
		rev := msg.GetEnsureRevision()
		probe := rev.GetSettings().GetReadiness()
		if rev.GetRevisionId() != tc.selected.ID.String() || len(rev.GetPorts()) != 1 || rev.GetPorts()[0].GetPort() != tc.port ||
			probe.GetHttpPath() != tc.want.Path || probe.GetIntervalSeconds() != uint32(tc.want.IntervalSeconds) ||
			probe.GetTimeoutSeconds() != uint32(tc.want.TimeoutSeconds) {
			t.Fatal("the signed selector change lost the selected revision's readiness")
		}
	}
	prior.Readiness.Path = ""
	if _, err := connectorRevisionSpec(current.Service, prior, 2, runtime.KubernetesShift, current.Revision); err == nil {
		t.Fatal("invalid retained HTTP probe accepted")
	}
}
