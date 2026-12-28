package bootstrap

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/agent/executor"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

func TestInstalledDockerSessionBindsSignedReadiness(t *testing.T) {
	config, key := dockerSessionKeys(t)
	bind := config.session(nil, nil, nil, key).Executor.(executor.Executor).Bind
	for _, tc := range []struct {
		name                          string
		volume, allowed, badSignature bool
		change                        func(*workcodec.DockerRevision)
	}{
		{name: "service", allowed: true},
		{name: "single writer", volume: true, allowed: true},
		{name: "bad signature", badSignature: true},
		{name: "wrong port", change: func(r *workcodec.DockerRevision) { r.Settings.Readiness.Port++ }},
		{name: "long path", change: func(r *workcodec.DockerRevision) { r.Settings.Readiness.HttpPath = "/" + strings.Repeat("a", 1024) }},
		{name: "unsupported settings", change: func(r *workcodec.DockerRevision) { r.Settings.TmpfsPaths = []string{"/tmp"} }},
		{name: "volume with liveness", volume: true, change: func(r *workcodec.DockerRevision) { r.Settings.Liveness = r.Settings.Readiness }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := workcodec.DockerRevisionInput{
				Application: work.ID{5}, Service: work.ID{6}, Revision: work.ID{7}, Placement: work.ID{8},
				Repository: "registry.example.com/team/web", ImageDigest: work.Digest{12}, Port: 8080, Slot: 1,
				Readiness: work.HTTPReadiness{Path: "/cli-ready", IntervalSeconds: 10, TimeoutSeconds: 3},
			}
			if tc.volume {
				source.Availability = "stateful"
				source.Volumes = []workcodec.DockerVolumeInput{{Claim: work.ID{13}, PinnedTarget: config.TargetID, MountPath: "/data"}}
			}
			input := dockerVolumeSignerInput(t, source, tc.change)
			message := signedDockerEnvelope(t, config, key, input, source.Service, 0, tc.badSignature)
			bound, err := bind(t.Context(), message)
			if !tc.allowed {
				if !errors.Is(err, workcodec.ErrWorkDenied) {
					t.Fatalf("invalid signed workload accepted or wrongly classified: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			spec := bound.Action().(runtime.DockerAction).Placement().Docker
			want := runtime.BackendHealth{Kind: runtime.ProbeHTTP, Path: "/cli-ready", Port: 8080, SuccessMin: 200,
				SuccessMax: 399, Interval: 10 * time.Second, Timeout: 3 * time.Second}
			if spec.Readiness != want || spec.StopBeforeStart() != tc.volume {
				t.Fatalf("Docker execution lost signed settings: %+v", spec.Readiness)
			}
		})
	}
}
