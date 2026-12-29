package docker

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// BackupSelection is deliberately limited to an installed workload node's
// own named claim. Database is required for the managed PostgreSQL profile.
type BackupSelection struct {
	Organization, Environment, Application, Claim work.ID
	Database                                      string
}

// BackupWorkload holds the same lock as an agent rollout. The local owner
// plans and executes against the exact applied fence and active container.
type BackupWorkload struct {
	origin      work.BackupOrigin
	snapshot    *VolumeSnapshot
	containerID string
	root        *os.Root
	lock        io.Closer
}

func (b *BackupWorkload) Origin() work.BackupOrigin { return b.origin }
func (b *BackupWorkload) Close() error {
	if b.lock == nil {
		return nil
	}
	lock := b.lock
	b.lock = nil
	return errors.Join(b.root.Close(), lock.Close())
}

func (e *Executor) OpenBackup(ctx context.Context, s BackupSelection) (*BackupWorkload, error) {
	if s.Application == (work.ID{}) || s.Organization == (work.ID{}) || s.Environment == (work.ID{}) || s.Claim == (work.ID{}) || s.Database != "" && !work.ValidBackupDatabase(s.Database) {
		return nil, policy()
	}
	root, lock, err := e.lock(ctx)
	if err != nil {
		return nil, err
	}
	b, err := e.appliedBackup(ctx, root, s)
	if err != nil {
		_ = root.Close()
		_ = lock.Close()
		return nil, err
	}
	b.root, b.lock = root, lock
	return b, nil
}

func (e *Executor) appliedBackup(ctx context.Context, root *os.Root, s BackupSelection) (*BackupWorkload, error) {
	input := runtime.ResolvedPlacement{Target: e.target, ApplicationID: s.Application, Docker: &runtime.DockerPlacement{
		InstallationID: e.installation, OrganizationID: s.Organization, EnvironmentID: s.Environment,
	}}
	item, err := e.activeBackupWriter(ctx, input, s.Claim)
	if err != nil {
		return nil, err
	}
	labels := item.Config.Labels
	resource, err := work.ParseID(labels[resourceLabel])
	if err != nil {
		return nil, conflict()
	}
	fence, err := e.readFence(root, resource)
	if err != nil {
		return nil, err
	}
	if e.appliedReader != nil {
		fence.Applied, err = e.applied(ctx, root, resource)
		if err != nil {
			return nil, err
		}
	}
	input.Resource = fence.Resource
	input.RevisionID, input.RestartOrdinal = fence.Applied.RevisionID, fence.Applied.RestartOrdinal
	if !backupFenceMatches(input, item, fence) {
		return nil, conflict()
	}
	if _, err = hex.Decode(input.ImageDigest[:], []byte(labels[digestLabel])); err != nil {
		return nil, conflict()
	}
	origin := work.BackupOrigin{Installation: e.installation, Organization: s.Organization, Target: e.target.TargetID, Environment: s.Environment,
		Application: s.Application, Resource: resource, Revision: input.RevisionID, Generation: input.Resource.Generation, Fence: input.Resource.Fence,
		Instance: input.RestartOrdinal, Image: input.ImageDigest, Claim: s.Claim, Database: s.Database}
	if !origin.Valid() || !e.matchesBackupProfile(ctx, item, origin) {
		return nil, policy()
	}
	if err = e.requireVolume(ctx, input, s.Claim); err != nil {
		return nil, err
	}
	snapshot, err := e.VolumeSnapshot(VolumeRequest{Placement: input, Claim: s.Claim, Image: item.Image})
	if err != nil {
		return nil, err
	}
	return &BackupWorkload{origin: origin, snapshot: snapshot, containerID: item.ID}, nil
}

func (e *Executor) activeBackupWriter(ctx context.Context, input runtime.ResolvedPlacement, claim work.ID) (container.InspectResponse, error) {
	list, err := e.engine.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("volume", volumeName(claim))})
	if err != nil {
		return container.InspectResponse{}, unknown(ctx)
	}
	id := ""
	for _, v := range list.Items {
		if !labelsMatch(v.Labels, scope(input)) {
			return container.InspectResponse{}, conflict()
		}
		if v.State == container.StateRunning {
			if id != "" || v.ID == "" {
				return container.InspectResponse{}, conflict()
			}
			id = v.ID
		} else if !slices.Contains(inactiveStates, v.State) {
			return container.InspectResponse{}, conflict()
		}
	}
	if id == "" {
		return container.InspectResponse{}, conflict()
	}
	item, err := e.inspectContainer(ctx, id)
	if err != nil {
		return container.InspectResponse{}, err
	}
	if item.ID != id || !runningWorkload(item.State) || item.HostConfig == nil || !item.HostConfig.RestartPolicy.IsNone() ||
		!item.HostConfig.ReadonlyRootfs || item.HostConfig.Privileged || item.Config.User != backupUser() || !labelsMatch(item.Config.Labels, scope(input)) {
		return container.InspectResponse{}, conflict()
	}
	return item, nil
}

func backupUser() string {
	return strconv.Itoa(runtime.WorkloadUID) + ":" + strconv.Itoa(runtime.WorkloadGID)
}

func backupFenceMatches(input runtime.ResolvedPlacement, item container.InspectResponse, fence resourceFence) bool {
	labels := item.Config.Labels
	if input.Resource.ID == (work.ID{}) || fence.Applied.Generation != input.Resource.Generation || fence.Applied.WorkDigest == (work.Digest{}) || fence.Applied.OperationID == (work.ID{}) ||
		!labelsMatch(fence.Owner, resourceLabels(input)) || !labelsMatch(labels, resourceLabels(input)) || item.Name != "/"+containerName(input) {
		return false
	}
	ordinal, ok := instanceOrdinal(labels)
	return ok && ordinal == input.RestartOrdinal && labels[revisionLabel] == input.RevisionID.String() &&
		labels[genLabel] == strconv.FormatUint(uint64(input.Resource.Generation), 10) && labels[fenceLabel] == strconv.FormatUint(uint64(input.Resource.Fence), 10) &&
		len(labels[digestLabel]) == 64 && len(labels[specLabel]) == 64
}

func (e *Executor) matchesBackupProfile(ctx context.Context, item container.InspectResponse, o work.BackupOrigin) bool {
	dest := ""
	for _, m := range item.Mounts {
		if m.Type == mount.TypeVolume && m.Name == volumeName(o.Claim) && m.RW {
			if dest != "" {
				return false
			}
			dest = m.Destination
		}
	}
	if dest == "" || item.Image == "" {
		return false
	}
	labels := item.Config.Labels
	if o.Database == "" {
		return labels[secretWrapperLabel] == "" && labels[secretBindingLabel] == "" && !strings.HasPrefix(dest, managedpg.MountPath) &&
			!slices.Contains([]string{"5432", "3306", "27017"}, labels[portLabel])
	}
	if !databaseContainer(item, dest) {
		return false
	}
	release, _ := managedpg.Lookup("18")
	repo, digest, err := release.PinnedImage()
	if err != nil || digest != o.Image {
		return false
	}
	if mirror := labels[dbMirrorLabel]; mirror != "" {
		if !managedpg.PinnedRepository(mirror, digest) {
			return false
		}
		repo = mirror
	}
	image, err := e.engine.ImageInspect(ctx, item.Image)
	return err == nil && image.ID == item.Image && image.Config != nil && approvedImageVolumes(image.Config.Volumes, true) && matchesImageDigest(image.RepoDigests, repo+"@sha256:"+digest.String())
}

func databaseContainer(item container.InspectResponse, dest string) bool {
	labels := item.Config.Labels
	entry := []string{runtime.WorkloadEntrypoint, "docker-entrypoint", "-" + managedpg.PasswordEnv, "--"}
	return dest == managedpg.MountPath && labels[portLabel] == strconv.Itoa(managedpg.Port) && labels[secretWrapperLabel] == "true" &&
		len(labels[secretBindingLabel]) == 64 && slices.Equal(item.Config.Entrypoint, entry) &&
		slices.Contains(item.Config.Env, managedpg.PasswordEnv+"_FILE="+runtime.WorkloadSecretDir+"/"+managedpg.PasswordEnv)
}

func (b *BackupWorkload) DumpVolume(ctx context.Context, w io.Writer) (work.VolumeEvidence, error) {
	if b.lock == nil || b.origin.Database != "" {
		return work.VolumeEvidence{}, policy()
	}
	return b.snapshot.dumpLocked(ctx, w)
}

func (b *BackupWorkload) Held() error { return b.snapshot.Held() }

// VerifyVolume is read-only and does not require a live writer.
func VerifyVolume(ctx context.Context, r io.Reader, want work.VolumeEvidence) error {
	got, err := inspectVolumeArchive(ctx, r, want.Claim)
	return sameEvidence(got, err, want)
}

// ClaimRestore ties the authenticated source stream to an unused claim
// reserved for this applied application. The current mounted claim remains
// untouched until a separately reviewed application change selects the new one.
type ClaimRestore struct {
	target   *VolumeRestore
	evidence work.VolumeEvidence
	owner    *BackupWorkload
}

func (b *BackupWorkload) NewClaimRestore(source work.BackupOrigin, proof work.VolumeEvidence, newClaim work.ID) (*ClaimRestore, error) {
	if b.lock == nil || !b.permits(source) || source.Database != "" || b.origin.Database != "" || proof.Claim != source.Claim || !proof.Valid() ||
		newClaim == b.origin.Claim || newClaim == source.Claim {
		return nil, policy()
	}
	request := b.snapshot.request
	request.Claim = source.Claim
	target, err := b.snapshot.executor.VolumeRestore(request, newClaim)
	if err != nil {
		return nil, err
	}
	return &ClaimRestore{target: target, evidence: proof, owner: b}, nil
}

func (r *ClaimRestore) PreflightRestore(ctx context.Context, archive io.Reader) error {
	if r.owner.lock == nil {
		return policy()
	}
	return r.target.PreflightVolume(ctx, archive, r.evidence)
}

func (r *ClaimRestore) Restore(ctx context.Context, archive io.Reader) error {
	if r.owner.lock == nil {
		return policy()
	}
	return r.target.restoreLocked(ctx, archive, r.evidence)
}
