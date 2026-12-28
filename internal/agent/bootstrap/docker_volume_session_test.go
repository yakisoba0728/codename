package bootstrap

import (
	"errors"
	"testing"

	"github.com/codename-dev/codename/internal/agent/executor"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestConfiguredDockerSessionBindsOnlyPinnedSingleWriterVolumes(t *testing.T) {
	config, key := dockerSessionKeys(t)
	bind := config.session(nil, nil, nil, key).Executor.(executor.Executor).Bind
	for _, tc := range []struct {
		name                               string
		change                             func(*workcodec.DockerRevision)
		allowed, badSignature, withSecrets bool
	}{
		{name: "stateful", allowed: true},
		{name: "singleton", allowed: true, change: func(r *workcodec.DockerRevision) { r.Settings.Availability = "singleton" }},
		{name: "bad signature", badSignature: true},
		{name: "different target", change: func(r *workcodec.DockerRevision) { r.Volumes[0].PinnedTargetId = (work.ID{15}).String() }},
		{name: "read only", change: func(r *workcodec.DockerRevision) { r.Volumes[0].ReadOnly = true }},
		{name: "reserved path", change: func(r *workcodec.DockerRevision) { r.Volumes[0].MountPath = "/proc/data" }},
		{name: "replicated", change: func(r *workcodec.DockerRevision) { r.Settings.Availability = "replicated" }},
		{name: "second slot", change: func(r *workcodec.DockerRevision) { r.Slot = 2 }},
		{name: "missing placement", change: func(r *workcodec.DockerRevision) { r.PlacementId = "" }},
		{name: "legacy scope", change: func(r *workcodec.DockerRevision) { r.ApplicationId = r.ServiceId }},
		{name: "missing settings", change: func(r *workcodec.DockerRevision) { r.Settings = nil }},
		{name: "availability alone", change: func(r *workcodec.DockerRevision) { r.Volumes = nil }},
		{name: "unsupported limits", change: func(r *workcodec.DockerRevision) { r.Settings.CpuLimitMillis = 100 }},
		{name: "mixed tmpfs", change: func(r *workcodec.DockerRevision) { r.Settings.TmpfsPaths = []string{"/tmp"} }},
		{name: "mixed secrets", withSecrets: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := workcodec.DockerRevisionInput{
				Application: work.ID{5}, Service: work.ID{6}, Revision: work.ID{7}, Placement: work.ID{8},
				Repository: "registry.example.com/team/web", ImageDigest: work.Digest{12}, Port: 8080, Slot: 1,
				Availability: "stateful", Volumes: []workcodec.DockerVolumeInput{{Claim: work.ID{13}, PinnedTarget: config.TargetID, MountPath: "/data"}},
			}
			if tc.withSecrets {
				source.Secrets = []work.RuntimeSecret{{Key: "APP_TOKEN", Version: work.ID{14}}}
			}
			input := dockerVolumeSignerInput(t, source, tc.change)
			message := signedDockerEnvelope(t, config, key, input, source.Service, 0, tc.badSignature)
			bound, err := bind(t.Context(), message)
			if !tc.allowed {
				if !errors.Is(err, workcodec.ErrWorkDenied) {
					t.Fatalf("unsupported mount reached executor: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			spec := bound.Action().(runtime.DockerAction).Placement().Docker
			if !spec.StopBeforeStart() || len(spec.Volumes) != 1 || spec.Volumes[0].PinnedTargetID != config.TargetID ||
				spec.Volumes[0].ClaimID != source.Volumes[0].Claim || spec.Volumes[0].MountPath != "/data" {
				t.Fatalf("incorrect single writer binding: %+v", spec)
			}
		})
	}
}

func dockerVolumeSignerInput(t *testing.T, source workcodec.DockerRevisionInput, change func(*workcodec.DockerRevision)) workcodec.SignerInput {
	t.Helper()
	input, raw, err := workcodec.PrepareDockerRevision(source)
	if err != nil {
		t.Fatal(err)
	}
	if change == nil {
		return input
	}
	action, err := workcodec.DecodeEnvelopeInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	change(action.GetEnsureRevision())
	raw, err = workcodec.Canonical(action)
	if err != nil {
		t.Fatal(err)
	}
	input, err = workcodec.DecodeSignerInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	return input
}
