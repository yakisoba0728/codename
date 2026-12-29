package docker

import (
	"testing"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

func TestDatabaseWriterRecoveryRequiresOriginalSecretAndImage(t *testing.T) {
	in := testPlacement()
	repo, digest, err := managedpg.Catalog()[0].PinnedImage()
	if err != nil {
		t.Fatal(err)
	}
	in.Docker.Repository, in.ImageDigest = repo, digest
	in.Docker.Port, in.Docker.Availability = managedpg.Port, "stateful"
	in.Docker.PlacementID, in.Docker.Slot = work.ID{13}, 1
	in.Docker.Secrets = []work.RuntimeSecret{{Key: managedpg.PasswordEnv, Version: work.ID{14}}}
	in.Docker.Tmpfs = managedpg.ScratchPaths()
	in.Docker.Volumes = []runtime.DockerVolume{{ClaimID: work.ID{15}, PinnedTargetID: in.Target.TargetID, MountPath: managedpg.MountPath}}
	in.Docker.SecretScope.Project = work.ID{17}
	original := healthyContainer(t, in)
	original.Config.Healthcheck = databaseHealth()
	for _, endpoint := range original.NetworkSettings.Networks {
		endpoint.Aliases = []string{work.DatabaseHost(in.ApplicationID.String())}
	}
	in.RestartOrdinal++
	if !recoverableWriter(original, in, "current", "network-id", "image-id") {
		t.Fatal("matching original writer rejected")
	}
	for _, label := range []string{ownerLabel, resourceLabel, placementLabel, slotLabel, revisionLabel, secretBindingLabel, secretWrapperLabel, digestLabel, specLabel} {
		value := original.Config.Labels[label]
		original.Config.Labels[label] = "changed"
		if recoverableWriter(original, in, "current", "network-id", "image-id") {
			t.Errorf("accepted modified %s", label)
		}
		original.Config.Labels[label] = value
	}
	if recoverableWriter(original, in, "current", "network-id", "other-image") {
		t.Fatal("different image accepted")
	}
	in.Docker.Secrets[0].Version = work.ID{16}
	if recoverableWriter(original, in, "current", "network-id", "image-id") {
		t.Fatal("new secret would be sent to the old instance")
	}
}

func TestSnapshotNeverStopsAWriterItCannotRestart(t *testing.T) {
	in := testPlacement()
	labels := resourceLabels(in)
	labels[secretWrapperLabel] = "true"
	list := get("/containers/json", jsonBody(t, []map[string]any{
		{"Id": "ordinary", "State": "running", "Labels": resourceLabels(in)},
		{"Id": "database", "State": "running", "Labels": labels},
	}))
	e := fakeExecutor(t, list)
	if stopped, err := e.stopWriters(t.Context(), in, "claim"); err == nil || len(stopped) != 0 {
		t.Fatal("secret wrapper interrupted")
	}
}
