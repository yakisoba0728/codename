package traefik

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestBoundRouteSurvivesRestartAndRejectsMismatchedTransition(t *testing.T) {
	f := &fixture{directory: t.TempDir()}
	if err := os.Chmod(f.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	target := work.TargetRef{Kind: work.RuntimeDocker, TargetID: work.ID{1}, AgentID: work.ID{2}}
	key := work.WorkKey{InstallationID: work.ID{3}, OrganizationID: work.ID{4}, OperationID: work.ID{5}, TargetID: target.TargetID}
	loaded := []string{"http://10.2.0.1:8080"}
	opts := Options{Target: target, Installation: key.InstallationID, EntryPoint: "web", ProbeTimeout: time.Second,
		LoadedBackends: func(context.Context, runtime.ResourceRef, runtime.ApprovedHostname, string) ([]string, error) {
			return slices.Clone(loaded), nil
		},
		BackendProbe: func(context.Context, runtime.ApprovedEndpoint, string) (int, error) { return 200, nil },
	}
	ctx := t.Context()
	renderer, err := New(ctx, f.directory, f.probe, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		closeTransitionRenderer(t, renderer)
	}()
	intent := fixtureIntent(1, "10.2.0.1")
	intent.Backends[0].Port = 8080
	legacy := intent
	apply := func(intent work.RouteIntent, expected work.Digest) error {
		t.Helper()
		envelope, err := work.BindVerifiedEnvelope(key, target, work.EdgeRouteAction{
			Intent: intent, ExpectedTransition: expected, Profile: "edge",
		}, work.Digest{1})
		if err != nil {
			return err
		}
		_, err = renderer.ApplySigned(ctx, envelope)
		return err
	}
	if err := apply(legacy, work.Digest{}); err != nil {
		t.Fatal(err)
	}
	if refs, err := renderer.OwnedRoutes(ctx); err != nil || len(refs) != 0 {
		t.Fatalf("legacy route was eligible for adoption: %v, %v", refs, err)
	}
	intent.Resource.Generation++
	intent.Resource.Fence++
	intent.Group = work.ID{6}
	intent.Backends[0].Binding = work.RouteBackendBinding{ID: work.ID{7}, Revision: work.ID{8}, Placement: work.ID{9}, Target: work.ID{10}}
	if err := apply(intent, work.Digest{}); err != nil {
		t.Fatal(err)
	}
	closeTransitionRenderer(t, renderer)
	target.AgentID = work.ID{11}
	opts.Target = target
	renderer, err = New(ctx, f.directory, f.probe, opts)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := renderer.OwnedRoutes(ctx)
	if err != nil || !slices.Equal(refs, []runtime.ResourceRef{intent.Resource}) {
		t.Fatalf("replacement did not find its bound route: %v, %v", refs, err)
	}
	assertTransitionEvidence(t, renderer, intent.Resource, true)
	next := intent
	next.Resource.Generation++
	next.Resource.Fence++
	want, err := workcodec.RouteTransitionDigest(workcodec.RouteTransition(intent))
	if err != nil {
		t.Fatal(err)
	}
	assertTransitionPreserved(t, renderer, intent.Resource, func() {
		if err := apply(next, work.Digest{99}); !errors.Is(err, ErrRoute) {
			t.Fatalf("mismatched digest reached publication: %v", err)
		}
		loaded = []string{"http://10.2.0.8:8080"}
		assertTransitionEvidence(t, renderer, intent.Resource, false)
		if err := apply(next, want); !errors.Is(err, ErrRoute) {
			t.Fatalf("foreign loaded backend reached publication: %v", err)
		}
	})
	loaded[0] = "http://10.2.0.1:8080"
	checkTransitionRecovery(t, renderer, f, apply, next, want)
}

func assertTransitionEvidence(t *testing.T, renderer *Renderer, ref runtime.ResourceRef, want bool) {
	t.Helper()
	got, err := renderer.ObserveLocal(t.Context(), ref)
	if err != nil || (got.Transition != nil) != want {
		t.Fatalf("transition evidence eligibility = %v, err = %v", got.Transition != nil, err)
	}
	if !want && (!got.ReadyAt.IsZero() || got.Certificate != nil || len(got.Backends) != 0) {
		t.Fatalf("unconfirmed loaded backends produced serving evidence: %+v", got)
	}
}

func checkTransitionRecovery(t *testing.T, renderer *Renderer, f *fixture, apply func(work.RouteIntent, work.Digest) error, next work.RouteIntent, want work.Digest) {
	t.Helper()
	renderer.probeTimeout = 100 * time.Millisecond
	renderer.probe = func(context.Context, runtime.ApprovedHostname) (ProbeResponse, error) {
		return ProbeResponse{}, errors.New("edge unreachable")
	}
	if err := apply(next, want); !errors.Is(err, ErrRollback) || !renderer.recoveryRequired {
		t.Fatalf("transition should require recovery: %v", err)
	}
	renderer.probe = f.probe
	if err := apply(next, work.Digest{99}); !errors.Is(err, ErrRoute) || renderer.recoveryRequired {
		t.Fatalf("recovered route must still check transition digest: %v", err)
	}
	if err := apply(next, want); err != nil {
		t.Fatal(err)
	}
}

func TestConfirmedTransitionReplayAfterRestart(t *testing.T) {
	ctx := t.Context()
	f := &fixture{directory: t.TempDir()}
	if err := os.Chmod(f.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	prior := fixtureIntent(1, "10.2.0.1")
	prior.Group = work.ID{6}
	prior.Backends[0].Binding = work.RouteBackendBinding{ID: work.ID{7}, Revision: work.ID{8}, Placement: work.ID{9}, Target: work.ID{10}}
	initial := verifiedAction(t, work.EdgeRouteAction{Intent: prior, Profile: "edge"}, 1)
	loaded := backendURL(prior.Backends[0])
	opts := Options{
		Target: initial.Target(), Installation: initial.Key().InstallationID, EntryPoint: "web",
		BackendProbe: func(context.Context, runtime.ApprovedEndpoint, string) (int, error) { return 200, nil },
		LoadedBackends: func(context.Context, runtime.ResourceRef, runtime.ApprovedHostname, string) ([]string, error) {
			return []string{loaded}, nil
		},
	}
	r, err := New(ctx, f.directory, f.probe, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { closeTransitionRenderer(t, r) }()
	if _, err := r.ApplySigned(ctx, initial); err != nil {
		t.Fatal(err)
	}
	expected, err := workcodec.RouteTransitionDigest(workcodec.RouteTransition(prior))
	if err != nil {
		t.Fatal(err)
	}
	next := fixtureIntent(2, "10.2.0.2")
	next.Group, next.Backends[0].Binding = prior.Group, prior.Backends[0].Binding
	current, err := workcodec.RouteTransitionDigest(workcodec.RouteTransition(next))
	if err != nil {
		t.Fatal(err)
	}
	action := work.EdgeRouteAction{Intent: next, Profile: "edge", ExpectedTransition: expected}
	envelope := verifiedAction(t, action, 1)
	receipt, err := r.ApplySigned(ctx, envelope)
	if err != nil {
		t.Fatal(err)
	}
	closeTransitionRenderer(t, r)
	r, err = New(ctx, f.directory, f.probe, opts)
	if err != nil {
		t.Fatal(err)
	}
	assertTransitionPreserved(t, r, next.Resource, func() {
		if _, err := r.ApplySigned(ctx, envelope); !errors.Is(err, ErrRoute) {
			t.Fatalf("replay ignored stale provider backends: %v", err)
		}
		loaded = backendURL(next.Backends[0])
		for _, digest := range []work.Digest{current, {}} {
			action.ExpectedTransition = digest
			if _, err := r.ApplySigned(ctx, verifiedAction(t, action, 1)); !errors.Is(err, ErrRoute) {
				t.Fatalf("replay accepted changed precondition: %v", err)
			}
		}
		if got, err := r.ApplySigned(ctx, envelope); err != nil || got != receipt {
			t.Fatalf("replayed receipt = %+v, err = %v, want %+v", got, err, receipt)
		}
	})
}

func assertTransitionPreserved(t *testing.T, r *Renderer, ref runtime.ResourceRef, attempt func()) {
	t.Helper()
	before, err := r.readRegular(activePath(ref))
	if err != nil {
		t.Fatal(err)
	}
	attempt()
	after, err := r.readRegular(activePath(ref))
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("transition attempt changed the watched configuration: %v", err)
	}
}

func closeTransitionRenderer(t *testing.T, r *Renderer) {
	t.Helper()
	if r != nil {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}
}
