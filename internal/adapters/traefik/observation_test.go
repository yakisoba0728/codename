package traefik

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/ports/runtime"
)

func confirmedFixture(t *testing.T) (*fixture, runtime.RouteIntent, runtime.PreparedRoute) {
	t.Helper()
	f := newFixture(t)
	// These tests drive health samples explicitly and inspect the watched file.
	f.renderer.stopHealth()
	<-f.renderer.healthDone
	intent := fixtureIntent(1, "10.2.0.1")
	prepared := f.prepare(t, runtime.LastKnownRoute{}, intent)
	if _, err := f.apply(t, prepared, intent); err != nil {
		t.Fatal(err)
	}
	return f, intent, prepared
}

func TestUnhealthyCandidateNeverReplacesServingBackends(t *testing.T) {
	f, initial, prepared := confirmedFixture(t)
	r := f.renderer
	active, err := r.readRegular(activePath(initial.Resource))
	if err != nil {
		t.Fatal(err)
	}
	r.backendProbe = func(_ context.Context, target runtime.ApprovedEndpoint, _ string) (int, error) {
		if target == initial.Backends[0] {
			return 200, nil
		}
		return 503, nil
	}
	candidate := fixtureIntent(2, "10.2.0.2")
	next := f.prepare(t, knownHandle(prepared), candidate)
	if _, err := f.apply(t, next, candidate); !errors.Is(err, runtime.ErrRouteRestored) {
		t.Fatalf("unhealthy revision was published: %v", err)
	}
	after, err := r.readRegular(activePath(initial.Resource))
	if err != nil || !bytes.Equal(active, after) {
		t.Fatalf("last serving file changed: %v", err)
	}
	if got, err := r.Observe(t.Context(), initial.Resource); err != nil || got.ReadyAt.IsZero() {
		t.Fatalf("previous route unavailable: %+v, %v", got, err)
	}
}

func TestObservationRejectsUnexpectedDestinationsAndDrainedRoutes(t *testing.T) {
	f, intent, _ := confirmedFixture(t)
	r := f.renderer
	path := activePath(intent.Resource)
	active, err := r.readRegular(path)
	if err != nil {
		t.Fatal(err)
	}
	drift := bytes.ReplaceAll(active, []byte("10.2.0.1"), []byte("10.2.0.9"))
	if err := r.writeAtomic(path, drift, 0o644); err != nil {
		t.Fatal(err)
	}
	r.probe = func(context.Context, runtime.ApprovedHostname) (ProbeResponse, error) {
		t.Fatal("invalid projection reached the HTTPS probe")
		return ProbeResponse{}, nil
	}
	got, err := r.Observe(t.Context(), intent.Resource)
	if !errors.Is(err, ErrRoute) || !got.ReadyAt.IsZero() || got.Certificate != nil || got.Transition != nil {
		t.Fatalf("foreign destination claimed ready: %+v, %v", got, err)
	}
	r.backendProbe = func(context.Context, runtime.ApprovedEndpoint, string) (int, error) { return 500, nil }
	r.refreshHealth(t.Context(), nil)
	got, err = r.ObserveLocal(t.Context(), intent.Resource)
	if err != nil || !got.ReadyAt.IsZero() || got.Certificate != nil || len(got.Backends) != 1 || got.Backends[0].Ready {
		t.Fatalf("drained route observation: %+v, %v", got, err)
	}
}

func TestTunnelCatchAllNeverReportsPublicReadiness(t *testing.T) {
	f, intent, _ := confirmedFixture(t)
	r := f.renderer
	r.confirmRolloutPublic = true
	var status int
	r.publicProbe = func(ctx context.Context, host runtime.ApprovedHostname) (ProbeResponse, error) {
		if _, bounded := ctx.Deadline(); !bounded || host != intent.Hostname {
			t.Fatalf("unexpected public probe for %q, bounded=%v", host, bounded)
		}
		return ProbeResponse{StatusCode: status}, nil
	}
	for _, value := range []int{404, 403, 302, 200, 502} {
		status = value
		got, err := r.Observe(t.Context(), intent.Resource)
		if err != nil || got.ReadyAt.IsZero() != (value >= 400) {
			t.Fatalf("public HTTP %d: observation=%+v, err=%v", value, got, err)
		}
	}
	local, err := r.ObserveLocal(t.Context(), intent.Resource)
	if err != nil || local.ReadyAt.IsZero() {
		t.Fatalf("local health was lost during public failure: %+v, %v", local, err)
	}
}

func TestServingCertificateSnapshotIsIndependentOfLaterProbes(t *testing.T) {
	f, intent, _ := confirmedFixture(t)
	r := f.renderer
	expiry := time.Now().UTC().Add(time.Hour)
	served := runtime.ServingCertificate{ServerName: intent.Hostname, LeafSHA256: runtime.Digest{1}, NotAfter: expiry}
	r.probe = func(ctx context.Context, host runtime.ApprovedHostname) (ProbeResponse, error) {
		result, err := f.probe(ctx, host)
		result.Certificate = &served
		return result, err
	}
	got, err := r.Observe(t.Context(), intent.Resource)
	served.NotAfter = time.Time{}
	if err != nil || got.Certificate == nil || !got.Certificate.NotAfter.Equal(expiry) {
		t.Fatalf("verified leaf changed after observation: %+v, %v", got.Certificate, err)
	}
	got, err = r.Observe(t.Context(), intent.Resource)
	if err != nil || got.ReadyAt.IsZero() || got.Certificate != nil {
		t.Fatalf("incomplete leaf was reported: %+v, %v", got, err)
	}
}
