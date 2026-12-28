package docker

import (
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

func TestDockerObservationSkipsOnlyAnInactiveVolumeHelper(t *testing.T) {
	in, claim := testPlacement(), work.ID{12}
	labels := volumeLabels(in, claim)
	labels[volumeHelperLabel] = "true"
	helper := container.InspectResponse{
		ID: "helper", Name: "/" + volumeHelperName(claim), State: &container.State{Status: container.StateCreated},
		Config: &container.Config{Labels: labels, Entrypoint: []string{"/dev/null"}},
		Mounts: []container.MountPoint{{Type: mount.TypeVolume, Name: volumeName(claim), Destination: volumeMount}},
	}
	items := []container.InspectResponse{helper, healthyContainer(t, in)}
	applied := runtime.AppliedResource{Generation: in.Resource.Generation, RevisionID: in.RevisionID}
	seen, err := fakeExecutor(t).observeReplicas(t.Context(), in.Target, in.Resource.ID, applied, items)
	if err != nil || !seen.Ready || len(seen.Docker) != 1 {
		t.Fatalf("helper obscured the running instance: %+v, %v", seen, err)
	}
	helper.State.Running = true
	if err := checkReplicas(items, in); err == nil {
		t.Fatal("ignored a running helper")
	}
	helper.State.Running = false
	labels[fenceLabel] = "2"
	if err := checkReplicas(items, in); err == nil {
		t.Fatal("ignored a fenced container")
	}
}

func TestDockerObservationDistinguishesExitFromCurrentState(t *testing.T) {
	in := testPlacement()
	in.RestartOrdinal = 7
	in.Docker.PlacementID, in.Docker.Slot = work.ID{11}, 1
	for _, tc := range []struct {
		state        container.ContainerState
		code         int
		oom, present bool
	}{
		{container.StateRunning, 0, false, false},
		{container.StateCreated, 0, false, false},
		{container.StatePaused, 0, false, false},
		{container.StateExited, 0, false, true},
		{container.StateExited, 137, false, true},
		{container.StateExited, 137, true, true},
		{container.StateRestarting, 1, false, true},
		{container.StateDead, 255, false, true},
		{container.StateExited, -1, false, false},
		{container.StateExited, 256, false, false},
	} {
		item := container.InspectResponse{
			Config: &container.Config{Labels: containerLabels(in)}, RestartCount: 3,
			State: &container.State{Status: tc.state, Running: tc.state == container.StateRunning, OOMKilled: tc.oom, ExitCode: tc.code},
		}
		got, err := observedReplica(in.Resource.ID, item)
		if err != nil || got.RestartOrdinal != 7 || got.RestartCount != 3 || got.OOMKilled != tc.oom ||
			(got.LastExitCode != nil) != tc.present || tc.present && int(*got.LastExitCode) != tc.code {
			t.Fatalf("%+v: replica = %+v, err = %v", tc, got, err)
		}
		if tc.present {
			executor := &Executor{}
			seen, err := executor.observeReplicas(t.Context(), in.Target, in.Resource.ID,
				runtime.AppliedResource{Generation: in.Resource.Generation, RevisionID: in.RevisionID, RestartOrdinal: 7},
				[]container.InspectResponse{item})
			if err != nil || seen.Ready || seen.RevisionID != in.RevisionID || len(seen.Docker) != 1 ||
				seen.Docker[0].LastExitCode == nil || seen.Docker[0].Uplink.IsValid() {
				t.Fatalf("stopped Docker process was missing or served: %+v, %v", seen, err)
			}
		}
	}
}
