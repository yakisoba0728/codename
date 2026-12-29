package docker

import (
	"archive/tar"
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
)

func postgresPlacement(t *testing.T) runtime.ResolvedPlacement {
	t.Helper()
	input := testPlacement()
	release, _ := managedpg.Lookup("18")
	var err error
	input.Docker.Repository, input.ImageDigest, err = release.PinnedImage()
	if err != nil {
		t.Fatal(err)
	}
	spec := input.Docker
	spec.SecretScope = runtime.DockerSecretScope{Project: work.ID{22}, Trust: 1, Enrollment: 1}
	spec.Port = managedpg.Port
	spec.Tmpfs = managedpg.ScratchPaths()
	spec.Volumes = []runtime.DockerVolume{{ClaimID: sourceClaim, MountPath: managedpg.MountPath, PinnedTargetID: input.Target.TargetID}}
	spec.Secrets = []work.RuntimeSecret{{Key: managedpg.PasswordEnv, Version: work.ID{11}}}
	spec.Slot, spec.PlacementID, spec.Availability = 1, work.ID{12}, "stateful"
	if !runtime.ManagedPostgreSQL(input) {
		t.Fatal("not a catalog profile")
	}
	return input
}

func TestPostgresDeclaredVolumeMatchesCatalogAndNeverReseeds(t *testing.T) {
	input := postgresPlacement(t)
	paths := map[string]struct{}{managedpg.MountPath: {}}
	if !approvedImageVolumes(paths, true) || approvedImageVolumes(paths, false) || approvedImageVolumes(nil, true) {
		t.Fatal("wrong implicit volume policy")
	}
	paths["/other"] = struct{}{}
	if approvedImageVolumes(paths, true) {
		t.Fatal("second implicit volume allowed")
	}
	host := &container.HostConfig{}
	maskImageVolume(input, host)
	if host.Tmpfs[managedpg.MountPath] == "" {
		t.Fatal("helper may leak a volume")
	}
	executor := fakeExecutor(t, volumeListing(t, volumeJSON(input, sourceClaim)), volumeListing(t, volumeJSON(testPlacement(), sourceClaim)))
	spec := input.Docker.Volumes[0]
	if err := executor.ensureRevisionVolume(t.Context(), input, spec, "image"); err != nil {
		t.Fatal(err)
	}
	if err := executor.ensureRevisionVolume(t.Context(), input, spec, "image"); !errors.Is(err, errcode.RES002) {
		t.Fatalf("foreign data adopted: %v", err)
	}
}

func TestPostgresSeedOwnsOnlyEmptyVersionDirectories(t *testing.T) {
	raw, err := initialDirectories(false)
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(bytes.NewReader(raw))
	for _, name := range []string{"cn-volume/18/", "cn-volume/18/docker/"} {
		h, err := reader.Next()
		if err != nil || h.Name != name || h.Uid != runtime.WorkloadUID || h.Gid != runtime.WorkloadGID || h.Mode != 0o700 || h.Typeflag != tar.TypeDir || h.Size != 0 {
			t.Fatalf("bad seed %v %v", h, err)
		}
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatal("unexpected seed member")
	}
}

func kumaPlacement(t *testing.T) runtime.ResolvedPlacement {
	t.Helper()
	input := testPlacement()
	if _, err := hex.Decode(input.ImageDigest[:], []byte(work.UptimeKumaIndex)); err != nil {
		t.Fatal(err)
	}
	d := input.Docker
	d.Repository, d.Port, d.Availability = "docker.io/louislam/uptime-kuma", 3001, "stateful"
	d.Slot, d.PlacementID = 1, work.ID{15}
	d.Volumes = []runtime.DockerVolume{{ClaimID: sourceClaim, MountPath: work.UptimeKumaMount, PinnedTargetID: input.Target.TargetID}}
	return input
}

func TestKumaNewDataMountRejectsImageOwnershipAndNeverReseeds(t *testing.T) {
	input := kumaPlacement(t)
	spec := input.Docker.Volumes[0]
	if m := revisionMounts(input)[0]; m.VolumeOptions == nil || !m.VolumeOptions.NoCopy || m.ReadOnly {
		t.Fatal("Docker would copy image ownership onto the empty mount")
	}
	foreign := kumaPlacement(t)
	foreign.ApplicationID[0]++
	executor := fakeExecutor(t, volumeListing(t, volumeJSON(input, sourceClaim)), volumeListing(t, volumeJSON(foreign, sourceClaim)))
	if err := executor.ensureRevisionVolume(t.Context(), input, spec, "image"); err != nil {
		t.Fatal(err)
	}
	if err := executor.ensureRevisionVolume(t.Context(), input, spec, "image"); !errors.Is(err, errcode.RES002) {
		t.Fatalf("foreign volume was accepted: %v", err)
	}
	for _, change := range []func(*runtime.ResolvedPlacement){
		func(p *runtime.ResolvedPlacement) { p.ImageDigest[0]++ },
		func(p *runtime.ResolvedPlacement) { p.Docker.Port++ },
		func(p *runtime.ResolvedPlacement) { p.Docker.Slot++ },
		func(p *runtime.ResolvedPlacement) { p.Docker.FixedPort++ },
		func(p *runtime.ResolvedPlacement) { p.Docker.Volumes[0].MountPath = "/data" },
		func(p *runtime.ResolvedPlacement) { p.Docker.Availability = "replicated" },
	} {
		other := kumaPlacement(t)
		change(&other)
		if kumaDataVolume(other, other.Docker.Volumes[0]) || revisionMounts(other)[0].VolumeOptions != nil {
			t.Fatal("a different workload inherited the data-volume profile")
		}
	}
}

func TestKumaSeedContainsOnlyAnOwnedDirectory(t *testing.T) {
	raw, err := initialDirectories(true)
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(bytes.NewReader(raw))
	h, err := reader.Next()
	if err != nil || h.Name != "cn-volume/" || h.Typeflag != tar.TypeDir || h.Mode != 0o700 || h.Uid != runtime.WorkloadUID || h.Gid != runtime.WorkloadGID {
		t.Fatalf("unexpected data directory: %+v, %v", h, err)
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatal("seed must be empty")
	}
}
