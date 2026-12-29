package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"io"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// Reject implicit, anonymous image volumes. The PostgreSQL 18 catalog
// declares exactly the directory covered by its signed named mount.
func approvedImageVolumes(paths map[string]struct{}, managed bool) bool {
	if !managed {
		return len(paths) == 0
	}
	_, ok := paths[managedpg.MountPath]
	return ok && len(paths) == 1
}

// A never-started seed/helper must not create an anonymous database volume.
func maskImageVolume(input runtime.ResolvedPlacement, host *container.HostConfig) {
	if runtime.ManagedPostgreSQL(input) {
		host.Tmpfs = map[string]string{managedpg.MountPath: "rw," + tmpfsOptions}
	}
}

// Docker normally copies the image's mount ownership onto an empty volume.
// The rootless Kuma image ships /app/data as UID 1000. The workload always
// runs as the platform UID, even on a fresh node.
func kumaDataVolume(input runtime.ResolvedPlacement, spec runtime.DockerVolume) bool {
	d := input.Docker
	return d != nil && d.Stack.Empty() && d.Slot == 1 && d.FixedPort == 0 && d.Availability == "stateful" &&
		d.Port == 3001 && len(d.Volumes) == 1 && d.Volumes[0] == spec && spec.MountPath == work.UptimeKumaMount &&
		input.ImageDigest.String() == work.UptimeKumaIndex
}

func revisionMounts(input runtime.ResolvedPlacement) []mount.Mount {
	mounts := make([]mount.Mount, 0, len(input.Docker.Volumes))
	for _, v := range input.Docker.Volumes {
		m := mount.Mount{Type: mount.TypeVolume, Source: volumeName(v.ClaimID), Target: v.MountPath}
		if kumaDataVolume(input, v) {
			m.VolumeOptions = &mount.VolumeOptions{NoCopy: true}
		}
		mounts = append(mounts, m)
	}
	return mounts
}

// Initialize only a provably new volume. Existing data must never be
// re-seeded, chowned, or treated as an empty database after an error.
func (e *Executor) ensureRevisionVolume(ctx context.Context, input runtime.ResolvedPlacement, spec runtime.DockerVolume, image string) error {
	kuma := kumaDataVolume(input, spec)
	if !kuma && !runtime.ManagedPostgreSQL(input) {
		return e.ensureVolume(ctx, input, spec)
	}
	exists, err := e.inspectVolume(ctx, input, volumeName(spec.ClaimID), spec)
	if err != nil || exists {
		return err
	}
	request := VolumeRequest{Placement: input, Claim: spec.ClaimID, Image: image}
	fresh := freshVolume{placement: input, claim: spec.ClaimID, nonce: rand.Text()}
	return e.populateFreshVolume(ctx, fresh, func() error {
		return e.withVolumeHelper(ctx, request, spec.ClaimID, false, func(helper string) error {
			return e.seedCatalogVolume(ctx, helper, spec.ClaimID, kuma)
		})
	})
}

func (e *Executor) seedCatalogVolume(ctx context.Context, helper string, claim work.ID, kuma bool) error {
	seed, err := initialDirectories(kuma)
	if err != nil {
		return policy()
	}
	_, err = e.engine.CopyToContainer(ctx, helper, client.CopyToContainerOptions{DestinationPath: "/", Content: bytes.NewReader(seed)})
	if err != nil {
		return unknown(ctx)
	}
	if !kuma {
		return nil
	}
	// The empty Kuma mount has no child entries. Confirm the daemon applied
	// the root ownership and permissions before marking the volume ready.
	want, err := inspectVolumeArchive(ctx, bytes.NewReader(seed), claim)
	if err != nil {
		return err
	}
	got, err := e.readVolume(ctx, helper, claim, io.Discard)
	return sameEvidence(got, err, want)
}

// PostgreSQL 18 initializes a versioned PGDATA. Kuma writes directly to the
// mount. Neither image needs root or permission changes on existing data.
func initialDirectories(kuma bool) ([]byte, error) {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	dirs := []string{volumeRoot + "/18/", volumeRoot + "/18/docker/"}
	if kuma {
		dirs = []string{volumeRoot + "/"}
	}
	for _, dir := range dirs {
		if err := tw.WriteHeader(&tar.Header{Name: dir, Typeflag: tar.TypeDir, Mode: 0o700, Uid: runtime.WorkloadUID, Gid: runtime.WorkloadGID}); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return raw.Bytes(), nil
}
