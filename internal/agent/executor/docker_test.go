package executor

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestSignedDockerRevisionRejectsRuntimeVersionSubstitution(t *testing.T) {
	cluster, wire := clusterRevisionFixture(t)
	cluster.Target.Kind = work.RuntimeDocker
	wire.TargetKind, wire.Role = workcodec.ServerTarget, workcodec.WorkloadRole
	wire.Scope = workcodec.EnvironmentWorkScope
	wire.ProjectId, wire.EnvironmentId = (work.ID{15}).String(), (work.ID{16}).String()
	ref := work.RuntimeSecret{Key: "API_TOKEN", Version: work.ID{18}}
	_, raw, err := workcodec.PrepareDockerRevision(workcodec.DockerRevisionInput{
		Application: work.ID{17}, Service: runtimeFixtureResource, Placement: work.ID{19}, Revision: work.ID{20},
		Port: 8080, Repository: "registry.example.com/team/web", ImageDigest: work.Digest{6}, Secrets: []work.RuntimeSecret{ref},
	})
	if err != nil {
		t.Fatal(err)
	}
	wire.Input, err = workcodec.DecodeEnvelopeInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	digestFixture(t, wire)
	preimage, err := workcodec.SigningInput(wire)
	if err != nil {
		t.Fatal(err)
	}
	wire.Signature = ed25519.Sign(private, preimage)
	binder := DockerRevisionBinder{Target: cluster.Target, Installation: cluster.Installation,
		Verify: func(_ context.Context, _ string, message, signature []byte) error {
			if ed25519.Verify(public, message, signature) {
				return nil
			}
			return workcodec.ErrWorkDenied
		}}
	bound, err := binder.Bind(t.Context(), wire)
	if err != nil {
		t.Fatal(err)
	}
	values := bound.Action().(runtime.DockerAction).Placement().Docker.Secrets
	if len(values) != 1 || values[0] != ref {
		t.Fatal("실행기가 서명된 시크릿 버전을 받지 못했습니다")
	}
	wire.Input.GetEnsureRevision().Secrets[0].VersionId = (work.ID{21}).String()
	digestFixture(t, wire)
	if _, err := binder.Bind(t.Context(), wire); !errors.Is(err, workcodec.ErrWorkDenied) {
		t.Fatal("다른 시크릿 버전으로 바꾼 실행 봉투가 허용됐습니다")
	}
}

func dockerBindingFixture(t *testing.T) (DockerRevisionBinder, *workcodec.SignedEnvelope) {
	t.Helper()
	cluster, source := clusterRevisionFixture(t)
	cluster.Target.Kind = work.RuntimeDocker
	source.TargetKind, source.Role = workcodec.ServerTarget, workcodec.WorkloadRole
	source.Scope = workcodec.EnvironmentWorkScope
	source.ProjectId, source.EnvironmentId = (work.ID{15}).String(), (work.ID{16}).String()
	ensure := source.Input.GetEnsureRevision()
	ensure.ApplicationId = (work.ID{17}).String()
	ensure.KubernetesStage = workcodec.KubernetesStageUnspecified
	ensure.Settings = nil
	binder := DockerRevisionBinder{Target: cluster.Target, Installation: cluster.Installation, Verify: acceptFixtureSignature}
	digestFixture(t, source)
	return binder, source
}

func TestSignedDockerRevisionBinding(t *testing.T) {
	binder, source := dockerBindingFixture(t)
	envelope, err := binder.Bind(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	placement := envelope.Action().(runtime.DockerAction).Placement()
	if placement.Docker.EnvironmentID != (work.ID{16}) || placement.Docker.Port != 8080 || placement.Docker.Replicas != 1 ||
		placement.ApplicationID != (work.ID{17}) || placement.Resource.ID != runtimeFixtureResource {
		t.Fatalf("incorrect Docker placement: %+v", placement)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*workcodec.SignedEnvelope)
	}{
		{"edge role", func(w *workcodec.SignedEnvelope) { w.Role = workcodec.EdgeRole }},
		{"Kubernetes stage", func(w *workcodec.SignedEnvelope) {
			w.Input.GetEnsureRevision().KubernetesStage = workcodec.KubernetesPrepare
		}},
		{"different service", func(w *workcodec.SignedEnvelope) { w.Input.GetEnsureRevision().ServiceId = (work.ID{18}).String() }},
		{"invalid port", func(w *workcodec.SignedEnvelope) { w.Input.GetEnsureRevision().Ports[0].Port = 65537 }},
		{"unsupported UDP", func(w *workcodec.SignedEnvelope) { w.Input.GetEnsureRevision().Ports[0].Protocol = "UDP" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := workcodec.Clone(source)
			tc.mutate(wire)
			digestFixture(t, wire)
			if _, err := binder.Bind(t.Context(), wire); !errors.Is(err, workcodec.ErrWorkDenied) {
				t.Fatalf("unsuitable Docker work accepted: %v", err)
			}
		})
	}
}

func dockerReadinessFixture(t *testing.T) (DockerRevisionBinder, *workcodec.SignedEnvelope) {
	t.Helper()
	binder, source := dockerBindingFixture(t)
	_, fixture := clusterRevisionFixture(t)
	probe := fixture.Input.GetEnsureRevision().Settings.Readiness
	probe.HttpPath, probe.Port, probe.IntervalSeconds, probe.TimeoutSeconds = "/", 8080, 10, 3
	input := source.Input.GetEnsureRevision()
	input.Ports[0].Protocol = "tcp"
	input.Settings = &workcodec.WorkloadSettings{Readiness: probe, Availability: "stateless"}
	digestFixture(t, source)
	return binder, source
}

func TestSignedDockerHTTPReadiness(t *testing.T) {
	binder, source := dockerReadinessFixture(t)
	for _, tc := range []struct {
		path, protocol    string
		interval, timeout uint32
	}{
		{"/", "tcp", 10, 3},
		{"/ready", "TCP", 1, 1},
		{"/status/ready/", "tcp", 300, 60},
	} {
		wire := workcodec.Clone(source)
		input := wire.Input.GetEnsureRevision()
		input.Ports[0].Protocol = tc.protocol
		probe := input.Settings.Readiness
		probe.HttpPath, probe.IntervalSeconds, probe.TimeoutSeconds = tc.path, tc.interval, tc.timeout
		digestFixture(t, wire)
		bound, err := binder.Bind(t.Context(), wire)
		if err != nil {
			t.Fatal(err)
		}
		spec := bound.Action().(runtime.DockerAction).Placement().Docker
		want := runtime.BackendHealth{Kind: runtime.ProbeHTTP, Path: tc.path, Port: 8080, SuccessMin: 200, SuccessMax: 399,
			Interval: time.Duration(tc.interval) * time.Second, Timeout: time.Duration(tc.timeout) * time.Second}
		if spec.Readiness != want || spec.Port != want.Port || spec.Availability != "stateless" {
			t.Fatalf("incorrect HTTP readiness projection: %+v", spec)
		}
	}
	source.Input.GetEnsureRevision().Settings.Readiness.HttpPath = "/changed"
	if _, err := binder.Bind(t.Context(), source); !errors.Is(err, workcodec.ErrWorkDenied) {
		t.Fatalf("accepted a path changed after signing: %v", err)
	}
}

func TestSignedDockerHTTPReadinessRejectsUnsupportedWork(t *testing.T) {
	binder, source := dockerReadinessFixture(t)
	for name, mutate := range map[string]func(*workcodec.DockerRevision){
		"no port": func(i *workcodec.DockerRevision) { i.Ports = nil },
		"two ports": func(i *workcodec.DockerRevision) {
			other := workcodec.Clone(i.Ports[0])
			other.Name, other.Port = "metrics", 9090
			i.Ports = append(i.Ports, other)
		},
		"other service":   func(i *workcodec.DockerRevision) { i.Ports[0].Name = "db" },
		"absent protocol": func(i *workcodec.DockerRevision) { i.Ports[0].Protocol = "" },
		"legacy resource": func(i *workcodec.DockerRevision) { i.ApplicationId = source.ResourceId },
		"zero port":       func(i *workcodec.DockerRevision) { i.Settings.Readiness.Port = 0 },
		"other port":      func(i *workcodec.DockerRevision) { i.Settings.Readiness.Port++ },
		"truncated port":  func(i *workcodec.DockerRevision) { i.Settings.Readiness.Port += 1 << 16 },
		"missing path":    func(i *workcodec.DockerRevision) { i.Settings.Readiness.HttpPath = "" },
		"absolute URL":    func(i *workcodec.DockerRevision) { i.Settings.Readiness.HttpPath = "http://other.test/" },
		"authority":       func(i *workcodec.DockerRevision) { i.Settings.Readiness.HttpPath = "//other.test/" },
		"query":           func(i *workcodec.DockerRevision) { i.Settings.Readiness.HttpPath = "/ready?k=1" },
		"traversal":       func(i *workcodec.DockerRevision) { i.Settings.Readiness.HttpPath = "/a/../b" },
		"zero interval":   func(i *workcodec.DockerRevision) { i.Settings.Readiness.IntervalSeconds = 0 },
		"long interval":   func(i *workcodec.DockerRevision) { i.Settings.Readiness.IntervalSeconds = 301 },
		"zero timeout":    func(i *workcodec.DockerRevision) { i.Settings.Readiness.TimeoutSeconds = 0 },
		"long timeout":    func(i *workcodec.DockerRevision) { i.Settings.Readiness.TimeoutSeconds = 61 },
		"liveness":        func(i *workcodec.DockerRevision) { i.Settings.Liveness = i.Settings.Readiness },
		"startup":         func(i *workcodec.DockerRevision) { i.Settings.Startup = i.Settings.Readiness },
		"namespace":       func(i *workcodec.DockerRevision) { i.Settings.Namespace = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			wire := workcodec.Clone(source)
			mutate(wire.Input.GetEnsureRevision())
			digestFixture(t, wire)
			denier := binder
			denier.LegacyApplicationResource = name == "legacy resource"
			if _, err := denier.Bind(t.Context(), wire); !errors.Is(err, workcodec.ErrWorkDenied) {
				t.Fatalf("accepted invalid readiness: %v", err)
			}
		})
	}
}

func TestSignedDockerRevisionVolumes(t *testing.T) {
	binder, source := dockerBindingFixture(t)
	own := binder.Target.TargetID.String()
	stateful := func(w *workcodec.SignedEnvelope) {
		w.Input.GetEnsureRevision().Settings = &workcodec.WorkloadSettings{Availability: "stateful"}
		w.Input.GetEnsureRevision().Volumes = []*workcodec.DockerVolumeMount{{ClaimId: (work.ID{30}).String(), MountPath: "/data", PinnedTargetId: own}}
	}
	stateful(source)
	digestFixture(t, source)
	bound, err := binder.Bind(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	spec := bound.Action().(runtime.DockerAction).Placement().Docker
	if spec.Availability != "stateful" || len(spec.Volumes) != 1 || spec.Volumes[0] != (runtime.DockerVolume{
		ClaimID: work.ID{30}, PinnedTargetID: binder.Target.TargetID, MountPath: "/data"}) {
		t.Fatalf("incorrect volume projection: %+v", spec)
	}
	ensure := func(w *workcodec.SignedEnvelope) *workcodec.DockerRevision { return w.Input.GetEnsureRevision() }
	for _, tc := range []struct {
		name   string
		mutate func(*workcodec.SignedEnvelope)
	}{
		{"other target", func(w *workcodec.SignedEnvelope) { ensure(w).Volumes[0].PinnedTargetId = (work.ID{99}).String() }},
		{"empty pinned target", func(w *workcodec.SignedEnvelope) { ensure(w).Volumes[0].PinnedTargetId = "" }},
		{"read only", func(w *workcodec.SignedEnvelope) { ensure(w).Volumes[0].ReadOnly = true }},
		{"replicated", func(w *workcodec.SignedEnvelope) { ensure(w).Settings.Availability = "replicated" }},
		{"no availability", func(w *workcodec.SignedEnvelope) { ensure(w).Settings.Availability = "" }},
		{"same claim twice", func(w *workcodec.SignedEnvelope) {
			ensure(w).Volumes = append(ensure(w).Volumes, &workcodec.DockerVolumeMount{ClaimId: (work.ID{30}).String(), MountPath: "/other", PinnedTargetId: own})
		}},
		{"reserved mount path", func(w *workcodec.SignedEnvelope) { ensure(w).Volumes[0].MountPath = "/proc/x" }},
		{"legacy application resource", func(w *workcodec.SignedEnvelope) {
			ensure(w).ApplicationId = w.ResourceId
		}},
		{"environment network", func(w *workcodec.SignedEnvelope) {
			ensure(w).EnvironmentNetwork = &workcodec.DockerEnvironmentNetwork{Alias: "db"}
		}},
		{"unknown availability", func(w *workcodec.SignedEnvelope) { ensure(w).Settings.Availability = "bogus" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, denier := workcodec.Clone(source), binder
			tc.mutate(wire)
			denier.LegacyApplicationResource = tc.name == "legacy application resource"
			digestFixture(t, wire)
			if _, err := denier.Bind(t.Context(), wire); !errors.Is(err, workcodec.ErrWorkDenied) {
				t.Fatalf("unsuitable volume work accepted: %v", err)
			}
		})
	}
}

func TestSignedDockerRevisionTmpfs(t *testing.T) {
	binder, source := dockerBindingFixture(t)
	own := binder.Target.TargetID.String()
	declare := func(w *workcodec.SignedEnvelope, paths ...string) {
		input := w.Input.GetEnsureRevision()
		input.Settings = &workcodec.WorkloadSettings{Availability: "stateful", TmpfsPaths: paths}
		input.Volumes = []*workcodec.DockerVolumeMount{{ClaimId: (work.ID{30}).String(), MountPath: "/var/lib/postgresql/data", PinnedTargetId: own}}
	}
	declare(source, "/tmp", "/run/postgresql")
	digestFixture(t, source)
	bound, err := binder.Bind(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if got := bound.Action().(runtime.DockerAction).Placement().Docker.Tmpfs; !slices.Equal(got, []string{"/run/postgresql", "/tmp"}) {
		t.Fatalf("tmpfs paths not projected sorted: %q", got)
	}
	for name, paths := range map[string][]string{
		"root":             {"/"},
		"proc":             {"/proc/x"},
		"secret dir":       {runtime.WorkloadSecretDir},
		"under secret dir": {runtime.WorkloadSecretDir + "/a"},
		"entrypoint":       {runtime.WorkloadEntrypoint},
		"traversal":        {"../tmp"},
		"unclean":          {"/tmp/"},
		"five":             {"/a", "/b", "/c", "/d", "/e"},
		"nested":           {"/tmp", "/tmp/x"},
		"volume":           {"/var/lib/postgresql/data"},
		"under volume":     {"/var/lib/postgresql/data/pg_wal"},
	} {
		t.Run(name, func(t *testing.T) {
			wire := workcodec.Clone(source)
			declare(wire, paths...)
			digestFixture(t, wire)
			if _, err := binder.Bind(t.Context(), wire); !errors.Is(err, workcodec.ErrWorkDenied) {
				t.Fatalf("invalid tmpfs set %q accepted: %v", paths, err)
			}
		})
	}
	t.Run("legacy application resource", func(t *testing.T) {
		wire, legacy := workcodec.Clone(source), binder
		wire.Input.GetEnsureRevision().ApplicationId = wire.ResourceId
		legacy.LegacyApplicationResource = true
		digestFixture(t, wire)
		if _, err := legacy.Bind(t.Context(), wire); !errors.Is(err, workcodec.ErrWorkDenied) {
			t.Fatalf("legacy resource accepted tmpfs: %v", err)
		}
	})
}
