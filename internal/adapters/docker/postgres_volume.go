package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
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

// Initialize only a provably new volume. Existing data must never be
// re-seeded, chowned, or treated as an empty database after an error.
func (e *Executor) ensureRevisionVolume(ctx context.Context, input runtime.ResolvedPlacement, spec runtime.DockerVolume, image string) error {
	if !runtime.ManagedPostgreSQL(input) {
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
			seed, err := postgresDirectories()
			if err != nil {
				return policy()
			}
			_, err = e.engine.CopyToContainer(ctx, helper, client.CopyToContainerOptions{DestinationPath: "/", Content: bytes.NewReader(seed)})
			if err != nil {
				return unknown(ctx)
			}
			return nil
		})
	})
}

// PostgreSQL 18 runs under the same non-root UID as the secret wrapper.
// The image's entrypoint can initialize the empty, owned PGDATA without
// needing root or changing permissions on any existing file.
func postgresDirectories() ([]byte, error) {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, dir := range []string{volumeRoot + "/18/", volumeRoot + "/18/docker/"} {
		if err := tw.WriteHeader(&tar.Header{Name: dir, Typeflag: tar.TypeDir, Mode: 0o700, Uid: runtime.WorkloadUID, Gid: runtime.WorkloadGID}); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return raw.Bytes(), nil
}
