package docker

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// ErrWritersHeld reports a captured volume whose writers did not all restart.
// The archive is complete; the stopped writers need an operator decision.
var ErrWritersHeld = errors.New("volume writers held after backup")

const volumeHelperLabel = "codename.example/volume-helper"

var (
	helperEntrypoint = []string{"/dev/null"}
	inactiveStates   = []container.ContainerState{container.StateCreated, container.StateExited, container.StateDead}
)

// VolumeRequest names one managed volume. Image must already be on the node:
// the helper container that mounts the volume is created from it but never started.
type VolumeRequest struct {
	Placement runtime.ResolvedPlacement
	Claim     work.ID
	Image     string
}

// VolumeSnapshot stops the volume's writers, archives the volume and restarts them.
type VolumeSnapshot struct {
	executor *Executor
	request  VolumeRequest
	held     error
}

// VolumeRestore writes an archive into a new volume for Target and reads it
// back to compare it with the signed evidence. The source volume is untouched.
type VolumeRestore struct {
	executor *Executor
	request  VolumeRequest
	target   work.ID
	nonce    string
}

func (e *Executor) checkVolumeRequest(request VolumeRequest) error {
	if request.Placement.Docker == nil || request.Claim == (work.ID{}) || request.Image == "" {
		return policy()
	}
	return e.checkTarget(request.Placement.Target)
}

func (e *Executor) VolumeSnapshot(request VolumeRequest) (*VolumeSnapshot, error) {
	if err := e.checkVolumeRequest(request); err != nil {
		return nil, err
	}
	return &VolumeSnapshot{executor: e, request: request}, nil
}

func (e *Executor) VolumeRestore(request VolumeRequest, target work.ID) (*VolumeRestore, error) {
	if err := e.checkVolumeRequest(request); err != nil {
		return nil, err
	}
	if target == (work.ID{}) || target == request.Claim {
		return nil, policy()
	}
	return &VolumeRestore{executor: e, request: request, target: target, nonce: rand.Text()}, nil
}

// Held returns ErrWritersHeld when the last DumpVolume could not restart every writer.
func (s *VolumeSnapshot) Held() error { return s.held }

// DumpVolume restarts the writers before returning, so the caller can upload
// while the service runs again. A failed restart is reported by Held, not here.
func (s *VolumeSnapshot) DumpVolume(ctx context.Context, out io.Writer) (runtime.VolumeEvidence, error) {
	e := s.executor
	// Hold the writer-transition lock so an apply cannot restart a writer mid-copy.
	root, lock, err := e.lock(ctx)
	if err != nil {
		return runtime.VolumeEvidence{}, err
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	return s.dumpLocked(ctx, out)
}

func (s *VolumeSnapshot) dumpLocked(ctx context.Context, out io.Writer) (runtime.VolumeEvidence, error) {
	e, input, name := s.executor, s.request.Placement, volumeName(s.request.Claim)
	if err := e.requireVolume(ctx, input, s.request.Claim); err != nil {
		return runtime.VolumeEvidence{}, err
	}
	stopped, err := e.stopWriters(ctx, input, name)
	var evidence runtime.VolumeEvidence
	if err == nil {
		err = e.withVolumeHelper(ctx, s.request, s.request.Claim, true, func(helper string) (readErr error) {
			evidence, readErr = e.readVolume(ctx, helper, s.request.Claim, out)
			return readErr
		})
	}
	s.held = e.startWriters(ctx, stopped)
	if err != nil {
		return runtime.VolumeEvidence{}, errors.Join(err, s.held)
	}
	return evidence, nil
}

func (r *VolumeRestore) PreflightVolume(ctx context.Context, archive io.Reader, evidence runtime.VolumeEvidence) error {
	if err := r.checkClaim(evidence); err != nil {
		return err
	}
	got, err := inspectVolumeArchive(ctx, archive, r.request.Claim)
	if err := sameEvidence(got, err, evidence); err != nil {
		return err
	}
	return r.requireNewVolume(ctx)
}

// RestoreVolume creates the target volume itself, so an existing volume is
// never overwritten, and removes it again when the read-back does not match.
func (r *VolumeRestore) RestoreVolume(ctx context.Context, archive io.Reader, evidence runtime.VolumeEvidence) error {
	e := r.executor
	if err := r.checkClaim(evidence); err != nil {
		return err
	}
	root, lock, err := e.lock(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	return r.restoreLocked(ctx, archive, evidence)
}

func (r *VolumeRestore) restoreLocked(ctx context.Context, archive io.Reader, evidence runtime.VolumeEvidence) error {
	e := r.executor
	if err := r.checkClaim(evidence); err != nil {
		return err
	}
	if err := r.requireNewVolume(ctx); err != nil {
		return err
	}
	return e.populateFreshVolume(ctx, r.fresh(), func() error {
		return e.withVolumeHelper(ctx, r.request, r.target, false, func(helper string) error {
			// Preflight confined every entry to the volume root, so extracting at
			// the helper's root writes only into the new volume.
			if _, err := e.engine.CopyToContainer(ctx, helper, client.CopyToContainerOptions{
				DestinationPath: "/", Content: archive,
			}); err != nil {
				return unknown(ctx)
			}
			got, err := e.readVolume(ctx, helper, r.request.Claim, io.Discard)
			return sameEvidence(got, err, evidence)
		})
	})
}

func (r *VolumeRestore) fresh() freshVolume {
	return freshVolume{placement: r.request.Placement, claim: r.target, nonce: r.nonce}
}

func (r *VolumeRestore) checkClaim(evidence runtime.VolumeEvidence) error {
	if evidence.Claim != r.request.Claim || !evidence.Valid() {
		return policy()
	}
	return nil
}

func (r *VolumeRestore) requireNewVolume(ctx context.Context) error {
	exists, err := r.executor.inspectVolume(ctx, r.request.Placement, volumeName(r.target), runtime.DockerVolume{ClaimID: r.target})
	if err != nil {
		return err
	}
	if exists {
		return conflict()
	}
	return nil
}

func sameEvidence(got runtime.VolumeEvidence, err error, want runtime.VolumeEvidence) error {
	if err != nil {
		return err
	}
	if got != want {
		return policy()
	}
	return nil
}

// RemoveRestoredVolume only reclaims a rehearsal created by this same operation.
func (r *VolumeRestore) RemoveRestoredVolume(ctx context.Context) error {
	root, lock, err := r.executor.lock(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	return r.executor.removeFreshVolume(ctx, r.fresh())
}

func (e *Executor) requireVolume(ctx context.Context, input runtime.ResolvedPlacement, claim work.ID) error {
	exists, err := e.inspectVolume(ctx, input, volumeName(claim), runtime.DockerVolume{ClaimID: claim})
	if err != nil {
		return err
	}
	if !exists {
		return errcode.RES001
	}
	return nil
}

// stopWriters stops every running container that mounts the volume. A
// container outside this placement, or one the daemon may start or resume
// on its own during the copy, makes the volume unsupported.
func (e *Executor) stopWriters(ctx context.Context, input runtime.ResolvedPlacement, name string) ([]string, error) {
	list, err := e.engine.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("volume", name)})
	if err != nil {
		return nil, unknown(ctx)
	}
	labels := resourceLabels(input)
	var running []string
	for _, item := range list.Items {
		if !labelsMatch(item.Labels, labels) {
			return nil, conflict()
		}
		if item.State == container.StateRunning {
			// A plain ContainerStart cannot re-deliver a secret wrapper's
			// authorized stdin frames. Use a logical dump for a running DB.
			if item.Labels[secretWrapperLabel] != "" || item.Labels[secretBindingLabel] != "" {
				return nil, conflict()
			}
			running = append(running, item.ID)
		} else if !slices.Contains(inactiveStates, item.State) {
			return nil, conflict()
		}
	}
	for index, id := range running {
		if _, err := e.engine.ContainerStop(ctx, id, client.ContainerStopOptions{}); err != nil {
			// The daemon may have stopped this container before its response
			// was lost. Include it in recovery, and never copy on uncertainty.
			return running[:index+1], unknown(ctx)
		}
	}
	return running, nil
}

func (e *Executor) startWriters(ctx context.Context, ids []string) error {
	restart, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	var held error
	for _, id := range ids {
		// A start can reply before the writer exits, or lose the reply after
		// starting successfully. Check the original container in either case.
		_, _ = e.engine.ContainerStart(restart, id, client.ContainerStartOptions{})
		item, err := e.inspectContainer(restart, id)
		if err != nil || item.ID != id || !runningWorkload(item.State) {
			held = ErrWritersHeld
		}
	}
	return held
}

func volumeHelperName(claim work.ID) string { return "cn-volume-helper-" + claim.String() }

func (e *Executor) withVolumeHelper(ctx context.Context, request VolumeRequest, claim work.ID, readOnly bool, use func(string) error) error {
	name, labels := volumeHelperName(claim), volumeLabels(request.Placement, claim)
	labels[volumeHelperLabel] = "true"
	spec := client.ContainerCreateOptions{
		Name: name, Image: request.Image, Config: &container.Config{Labels: labels, Entrypoint: helperEntrypoint},
		// Docker refuses to extract at "/" of a read-only root, so only the restore helper's root is writable.
		HostConfig: &container.HostConfig{NetworkMode: "none", ReadonlyRootfs: readOnly, CapDrop: []string{"ALL"},
			Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: volumeName(claim), Target: volumeMount, ReadOnly: readOnly,
				VolumeOptions: &mount.VolumeOptions{NoCopy: true}}}},
	}
	maskImageVolume(request.Placement, spec.HostConfig)
	helper, err := e.engine.ContainerCreate(ctx, spec)
	if errdefs.IsConflict(err) {
		if err := e.removeVolumeHelper(ctx, name, labels); err != nil {
			return err
		}
		helper, err = e.engine.ContainerCreate(ctx, spec)
	}
	if err != nil || helper.ID == "" {
		return unknown(ctx)
	}
	useErr := use(helper.ID)
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	_, err = e.engine.ContainerRemove(cleanup, helper.ID, client.ContainerRemoveOptions{})
	return errors.Join(useErr, removal(cleanup, err))
}

// removeVolumeHelper removes a helper stranded by an interrupted run, only if
// it was never started and carries the same labels and entrypoint.
func (e *Executor) removeVolumeHelper(ctx context.Context, name string, labels map[string]string) error {
	result, err := e.engine.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return unknown(ctx)
	}
	helper := result.Container
	if helper.ID == "" || helper.Name != "/"+name || helper.State == nil || helper.State.Status != container.StateCreated ||
		helper.Config == nil || !labelsMatch(helper.Config.Labels, labels) || !slices.Equal(helper.Config.Entrypoint, helperEntrypoint) {
		return conflict()
	}
	_, err = e.engine.ContainerRemove(ctx, helper.ID, client.ContainerRemoveOptions{})
	return removal(ctx, err)
}

// readVolume streams the helper's volume mount to out while inspecting it.
func (e *Executor) readVolume(ctx context.Context, helper string, claim work.ID, out io.Writer) (runtime.VolumeEvidence, error) {
	result, err := e.engine.CopyFromContainer(ctx, helper, client.CopyFromContainerOptions{SourcePath: volumeMount})
	if err != nil {
		return runtime.VolumeEvidence{}, unknown(ctx)
	}
	defer func() { _ = result.Content.Close() }()
	sink := &recordingWriter{out: out}
	evidence, err := inspectVolumeArchive(ctx, io.TeeReader(result.Content, sink), claim)
	if sink.err != nil {
		return runtime.VolumeEvidence{}, sink.err
	}
	return evidence, err
}

// recordingWriter keeps the destination's own error, such as a size limit,
// which the tar reader would otherwise report as a malformed archive.
type recordingWriter struct {
	out io.Writer
	err error
}

func (w *recordingWriter) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if w.err == nil {
		w.err = err
	}
	return n, err
}
