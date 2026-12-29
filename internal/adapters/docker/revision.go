package docker

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

func (e *Executor) ensureRevision(ctx context.Context, input runtime.ResolvedPlacement, applied runtime.AppliedResource,
	credential secretvalue.Value, values []runtime.DockerSecretValue) error {
	// A new replicated slot can join a placement after it was restarted.
	// A replacement of a live or exclusive instance still needs its own
	// applied revision, and the resource fence checks retired instances.
	newSlot := applied.RevisionID == (runtime.ID{}) && input.Docker.Slot > 1 &&
		input.Docker.PlacementID != (runtime.ID{}) && !input.Docker.StopBeforeStart()
	if input.RestartOrdinal != 0 && applied.RevisionID != input.RevisionID && !newSlot {
		return conflict()
	}
	if applied.RevisionID == input.RevisionID && input.RestartOrdinal < applied.RestartOrdinal {
		return errcode.AGENT003
	}
	replacing := input.RestartOrdinal > applied.RestartOrdinal
	current, err := e.targetContainer(ctx, input)
	if err != nil {
		return err
	}
	netw, err := e.inspectNetwork(ctx, input)
	if err != nil {
		return err
	}
	writer, err := e.volumeWriters(ctx, input, current.ID)
	if err != nil {
		return err
	}
	if replacing && input.Docker.StopBeforeStart() {
		writer, err = e.restartWriter(ctx, input, applied.RestartOrdinal, writer)
		if err != nil {
			return err
		}
	}
	imageID, err := e.resolveRevisionImage(ctx, input, credential)
	if err != nil {
		return err
	}
	if current.ID != "" && !matchesContainer(current, input, netw.ID, imageID) {
		return conflict()
	}
	netID, err := e.ensureNetwork(ctx, input, netw.ID)
	if err != nil {
		return err
	}
	for _, volume := range input.Docker.Volumes {
		if err := e.ensureRevisionVolume(ctx, input, volume, imageID); err != nil {
			return err
		}
	}
	return e.cutover(ctx, input, current, netID, imageID, writer, replacing, values)
}

type revisionWriter struct {
	id      string
	stopped bool
}

func (e *Executor) restartWriter(ctx context.Context, input runtime.ResolvedPlacement, ordinal uint64, writer revisionWriter) (revisionWriter, error) {
	input.RestartOrdinal = ordinal
	prior, err := e.targetContainer(ctx, input)
	if err != nil {
		return revisionWriter{}, err
	}
	if prior.ID == "" || (writer.id != "" && writer.id != prior.ID) {
		return revisionWriter{}, conflict()
	}
	// A replay after Stop still needs the old ID if the candidate fails.
	stopped := prior.State.Status == container.StateExited && inactiveWorkload(prior.State)
	return revisionWriter{id: prior.ID, stopped: stopped}, nil
}

func (e *Executor) targetContainer(ctx context.Context, input runtime.ResolvedPlacement) (container.InspectResponse, error) {
	name := containerName(input)
	list, err := e.engine.ContainerList(ctx, client.ContainerListOptions{
		All: true, Filters: client.Filters{}.Add("name", "^/?"+name+"$"),
	})
	if err != nil {
		return container.InspectResponse{}, unknown(ctx)
	}
	for _, summary := range list.Items {
		if slices.Contains(summary.Names, "/"+name) {
			return e.inspectOwnedContainer(ctx, input, summary.ID)
		}
	}
	return container.InspectResponse{}, nil
}

func (e *Executor) inspectOwnedContainer(ctx context.Context, input runtime.ResolvedPlacement, id string) (container.InspectResponse, error) {
	item, err := e.inspectContainer(ctx, id)
	if err != nil {
		return item, err
	}
	ordinal, validOrdinal := instanceOrdinal(item.Config.Labels)
	if item.ID != id || !validOrdinal || ordinal != input.RestartOrdinal || !labelsMatch(item.Config.Labels, resourceLabels(input)) ||
		item.Config.Labels[revisionLabel] != input.RevisionID.String() ||
		item.Name != "/"+containerName(input) {
		return container.InspectResponse{}, conflict()
	}
	return item, nil
}

func (e *Executor) cutover(ctx context.Context, input runtime.ResolvedPlacement, current container.InspectResponse,
	netID, imageID string, writer revisionWriter, replacing bool, values []runtime.DockerSecretValue) error {
	if err := e.checkWriterRecovery(ctx, input, writer, netID, imageID, values); err != nil {
		return err
	}
	if current.ID == "" {
		var err error
		current, err = e.create(ctx, input, netID, imageID)
		if err != nil {
			return err
		}
	}
	if writer.id != "" && !writer.stopped {
		if err := e.stopWithTimeout(ctx, writer.id, 0); err != nil {
			// Stop may have taken effect even if its response was lost.
			if cleanup := e.restoreRevision(ctx, input, current.ID, writer.id, values); cleanup != nil {
				return cleanup
			}
			return unknown(ctx)
		}
	}
	err := e.startRevision(ctx, input, current, netID, imageID, values)
	if err == nil {
		return nil
	}
	if replacing || writer.id != "" {
		if cleanup := e.restoreRevision(ctx, input, current.ID, writer.id, values); cleanup != nil {
			return cleanup
		}
	}
	if replacing {
		return errcode.RUN002
	}
	return err
}

func (e *Executor) checkWriterRecovery(ctx context.Context, input runtime.ResolvedPlacement, writer revisionWriter,
	netID, imageID string, values []runtime.DockerSecretValue) error {
	if writer.id != "" && len(input.Docker.Secrets) != 0 {
		// A stopped secret wrapper needs its original stdin frames. Refuse
		// to interrupt a writer we cannot safely restart on candidate failure.
		prior, err := e.inspectContainer(ctx, writer.id)
		if err != nil || !recoverableWriter(prior, input, writer.id, netID, imageID) ||
			!matchesRuntimeSecretValues(input.Docker.Secrets, values) {
			return conflict()
		}
	}
	return nil
}

func recoverableWriter(prior container.InspectResponse, input runtime.ResolvedPlacement, id, netID, imageID string) bool {
	if !runtime.ManagedPostgreSQL(input) || prior.ID != id || prior.Config == nil || prior.State == nil {
		return false
	}
	labels := prior.Config.Labels
	revision, err := work.ParseID(labels[revisionLabel])
	ordinal, valid := instanceOrdinal(labels)
	input.RevisionID, input.RestartOrdinal = revision, ordinal
	return err == nil && revision != (runtime.ID{}) && valid && prior.Name == "/"+containerName(input) &&
		labelsMatch(labels, resourceLabels(input)) && labels[placementLabel] == input.Docker.PlacementID.String() &&
		labels[slotLabel] == "1" && labels[digestLabel] == input.ImageDigest.String() &&
		(runningWorkload(prior.State) || inactiveWorkload(prior.State) && prior.State.Status == container.StateExited) &&
		matchesContainer(prior, input, netID, imageID)
}

func (e *Executor) startRevision(ctx context.Context, input runtime.ResolvedPlacement, current container.InspectResponse,
	netID, imageID string, values []runtime.DockerSecretValue) error {
	if current.State.Status != container.StateRunning {
		if err := e.startWorkload(ctx, current.ID, values); err != nil {
			return err
		}
	}
	observed, err := e.inspectOwnedContainer(ctx, input, current.ID)
	if err != nil {
		return err
	}
	if !runningWorkload(observed.State) || !matchesContainer(observed, input, netID, imageID) {
		return unknown(ctx)
	}
	if e.uplink != nil && !runtime.ManagedPostgreSQL(input) {
		if err := e.ensureUplink(ctx, input, observed, netID); err != nil {
			return err
		}
	}
	if input.RestartOrdinal != 0 {
		return e.waitReady(ctx, input, current.ID, netID, imageID)
	}
	return nil
}

func (e *Executor) waitReady(ctx context.Context, input runtime.ResolvedPlacement, id, netID, imageID string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	interval := input.Docker.Readiness.Interval
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return errcode.RUN002
		}
		item, err := e.inspectOwnedContainer(ctx, input, id)
		if err != nil {
			return err
		}
		if !runningWorkload(item.State) || !matchesContainer(item, input, netID, imageID) {
			return errcode.RUN002
		}
		replica, err := observedReplica(input.Resource.ID, item)
		if err != nil {
			return err
		}
		if e.probeRevision(ctx, item, replica, input.Docker.Readiness, nil) {
			return nil
		}
		select {
		case <-ctx.Done():
			return errcode.RUN002
		case <-ticker.C:
		}
	}
}

func (e *Executor) probeRevision(ctx context.Context, item container.InspectResponse, replica runtime.DockerReplica,
	health runtime.BackendHealth, relay *container.InspectResponse) bool {
	if ctx.Err() != nil {
		return false
	}
	if item.Config != nil && item.Config.Labels[dbServerLabel] != "" {
		return databaseHealthy(item)
	}
	// Neither the legacy callback nor the image HEALTHCHECK knows the signed path.
	if health.Path != "" {
		if !replica.Running || !runtime.ValidDockerHTTPReadiness(health, replica.Port) {
			return false
		}
		if e.uplink == nil {
			return e.probePrivateHTTP(ctx, item, replica, health)
		}
	} else if e.readiness != nil {
		return e.ready(ctx, replica, health)
	} else if e.uplink == nil {
		return item.State.Health != nil && item.State.Health.Status == container.Healthy
	}
	return e.probeThroughUplink(ctx, item, replica, health, relay)
}

func (e *Executor) probePrivateHTTP(ctx context.Context, item container.InspectResponse, replica runtime.DockerReplica, health runtime.BackendHealth) bool {
	if e.privateHTTP == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, health.Timeout)
	defer cancel()
	endpoint, _ := e.observedWorkloadEndpoint(ctx, item, replica.Port)
	if !endpoint.IsValid() || endpoint.Addr().String() != replica.Address {
		return false
	}
	status, err := e.privateHTTP(ctx, endpoint, health.Path)
	return err == nil && ctx.Err() == nil && status >= int(health.SuccessMin) && status <= int(health.SuccessMax)
}

func runningWorkload(state *container.State) bool {
	return state.Status == container.StateRunning && state.Running && !state.Paused && !state.Restarting && !state.Dead
}

// Missing or contradictory state is not proof that a volume writer stopped.
func inactiveWorkload(state *container.State) bool {
	return state != nil && !state.Running && !state.Paused && !state.Restarting && slices.Contains(inactiveStates, state.Status)
}

func (e *Executor) restoreRevision(ctx context.Context, input runtime.ResolvedPlacement, candidate, prior string, values []runtime.DockerSecretValue) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	var uplinkErr error
	if e.uplink != nil && !runtime.ManagedPostgreSQL(input) {
		uplinkErr = e.retireUplink(ctx, input, 0)
	}
	// Removing the candidate also fences a delayed Start by its old container ID.
	if err := e.stopAndRemove(ctx, candidate, 0, false); err != nil {
		return err
	}
	if len(input.Docker.Secrets) != 0 {
		if err := e.removeSecretWrapper(ctx, input); err != nil {
			return err
		}
	}
	if prior != "" {
		if err := e.resumeWriter(ctx, prior, values); err != nil {
			return unknown(ctx)
		}
		item, err := e.inspectContainer(ctx, prior)
		if err != nil || item.ID != prior || !labelsMatch(item.Config.Labels, resourceLabels(input)) || !runningWorkload(item.State) {
			return unknown(ctx)
		}
	}
	if uplinkErr != nil {
		return unknown(ctx)
	}
	return nil
}

func (e *Executor) resumeWriter(ctx context.Context, prior string, values []runtime.DockerSecretValue) error {
	if len(values) != 0 {
		// Stop may have failed before taking effect. Never stream a second
		// batch of frames into a live database process.
		item, err := e.inspectContainer(ctx, prior)
		if err != nil || item.ID != prior || item.State == nil {
			return unknown(ctx)
		}
		if runningWorkload(item.State) {
			return nil
		}
		if !inactiveWorkload(item.State) || item.State.Status != container.StateExited {
			return unknown(ctx)
		}
	}
	return e.startWorkload(ctx, prior, values)
}

func (e *Executor) create(ctx context.Context, input runtime.ResolvedPlacement, netID, imageID string) (container.InspectResponse, error) {
	mounts := make([]mount.Mount, 0, len(input.Docker.Volumes))
	for _, v := range input.Docker.Volumes {
		mounts = append(mounts, mount.Mount{Type: mount.TypeVolume, Source: volumeName(v.ClaimID), Target: v.MountPath})
	}
	port, _ := network.PortFrom(input.Docker.Port, network.TCP)
	labels := containerLabels(input)
	if e.uplink != nil && !runtime.ManagedPostgreSQL(input) {
		labels[uplinkEnabledLabel] = "true"
	}
	var portBindings network.PortMap
	if input.Docker.FixedPort != 0 {
		portBindings = network.PortMap{port: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: strconv.Itoa(int(input.Docker.FixedPort))}}}
	}
	options := client.ContainerCreateOptions{
		Name: containerName(input), Image: imageID,
		Config: &container.Config{
			User: strconv.Itoa(runtime.WorkloadUID) + ":" + strconv.Itoa(runtime.WorkloadGID), Labels: labels,
			ExposedPorts: network.PortSet{port: {}},
		},
		HostConfig: &container.HostConfig{
			NetworkMode: container.NetworkMode(netID), ReadonlyRootfs: true, CapDrop: []string{"ALL"},
			SecurityOpt: []string{"no-new-privileges=true"}, Mounts: mounts, PortBindings: portBindings, Tmpfs: workloadTmpfs(input),
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
		},
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
			netID: {NetworkID: netID},
		}},
	}
	configureDatabase(input, netID, &options)
	if err := configureStack(input.Docker.Stack, netID, &options); err != nil {
		return container.InspectResponse{}, err
	}
	if err := e.configureSecretWorkload(ctx, input, &options); err != nil {
		return container.InspectResponse{}, err
	}
	result, err := e.engine.ContainerCreate(ctx, options)
	if err != nil || result.ID == "" {
		return container.InspectResponse{}, unknown(ctx)
	}
	return e.inspectOwnedContainer(ctx, input, result.ID)
}

// tmpfsOptions mounts a private, non-executable scratch directory owned by the workload user.
var tmpfsOptions = "nosuid,nodev,noexec,mode=0700,size=64m,uid=" + strconv.Itoa(runtime.WorkloadUID) + ",gid=" + strconv.Itoa(runtime.WorkloadGID)

// workloadTmpfs merges the declared scratch paths with the secret directory.
func workloadTmpfs(input runtime.ResolvedPlacement) map[string]string {
	if len(input.Docker.Tmpfs) == 0 && len(input.Docker.Secrets) == 0 {
		return nil
	}
	mounts := make(map[string]string, len(input.Docker.Tmpfs)+1)
	for _, target := range input.Docker.Tmpfs {
		mounts[target] = "rw," + tmpfsOptions
	}
	if len(input.Docker.Secrets) != 0 {
		mounts[runtime.WorkloadSecretDir] = tmpfsOptions
	}
	return mounts
}

func matchesTmpfs(item container.InspectResponse, input runtime.ResolvedPlacement) bool {
	want := workloadTmpfs(input)
	var got map[string]string
	if item.HostConfig != nil {
		got = item.HostConfig.Tmpfs
	}
	if len(got) != len(want) {
		return false
	}
	for target := range want {
		if _, ok := got[target]; !ok {
			return false
		}
	}
	return true
}

func matchesContainer(item container.InspectResponse, input runtime.ResolvedPlacement, netID, imageID string) bool {
	labels := item.Config.Labels
	if netID == "" || labels[specLabel] != specDigest(input) || item.Image != imageID ||
		labels[portLabel] != strconv.Itoa(int(input.Docker.Port)) || labels[readinessLabel] != readinessValue(input.Docker.Readiness) ||
		!matchesSecretBindings(item, input) || !matchesTmpfs(item, input) || !matchesStack(item, input.Docker.Stack) ||
		item.NetworkSettings == nil || len(item.NetworkSettings.Networks) != 1 {
		return false
	}
	for _, endpoint := range item.NetworkSettings.Networks {
		return endpoint != nil && endpoint.NetworkID == netID && matchesDatabaseContainer(item, input, endpoint.Aliases) && (!input.Docker.Stack.Networked() || slices.Contains(endpoint.Aliases, input.Docker.Stack.Service))
	}
	return false
}

func (e *Executor) volumeWriters(ctx context.Context, input runtime.ResolvedPlacement, currentID string) (revisionWriter, error) {
	var writer revisionWriter
	for _, spec := range input.Docker.Volumes {
		name := volumeName(spec.ClaimID)
		exists, err := e.inspectVolume(ctx, input, name, spec)
		if err != nil {
			return revisionWriter{}, err
		}
		if !exists {
			continue
		}
		id, err := e.volumeWriter(ctx, input, name, currentID)
		if err != nil {
			return revisionWriter{}, err
		}
		if id == "" {
			continue
		}
		if writer.id != "" && writer.id != id {
			return revisionWriter{}, conflict()
		}
		writer.id = id
	}
	return writer, nil
}

func (e *Executor) volumeWriter(ctx context.Context, input runtime.ResolvedPlacement, name, currentID string) (string, error) {
	list, err := e.engine.ContainerList(ctx, client.ContainerListOptions{
		All: true, Filters: client.Filters{}.Add("volume", name),
	})
	if err != nil {
		return "", unknown(ctx)
	}
	var writer string
	labels := resourceLabels(input)
	for _, item := range list.Items {
		if !labelsMatch(item.Labels, labels) {
			return "", conflict()
		}
		attached, err := e.inspectContainer(ctx, item.ID)
		if err != nil {
			return "", err
		}
		if attached.ID != item.ID || !labelsMatch(attached.Config.Labels, labels) ||
			!matchesSecretBindings(attached, input) {
			return "", conflict()
		}
		if inactiveWorkload(attached.State) {
			continue
		}
		if !attached.State.Running && !attached.State.Restarting {
			return "", unknown(ctx)
		}
		if writer != "" {
			return "", conflict()
		}
		writer = item.ID
	}
	if writer == currentID {
		return "", nil
	}
	return writer, nil
}

func (e *Executor) retire(ctx context.Context, input runtime.ResolvedPlacement) error {
	item, err := e.targetContainer(ctx, input)
	if err != nil {
		return err
	}
	grace := input.Docker.DrainTimeout
	if (e.uplink != nil && (item.Config == nil || item.Config.Labels[dbServerLabel] == "")) || (item.Config != nil && item.Config.Labels[uplinkEnabledLabel] == "true") {
		if err := e.retireUplink(ctx, input, grace); err != nil {
			return err
		}
		grace = 0
	}
	if item.ID != "" {
		if !recoverStackNetwork(input.Docker, item.Config.Labels) {
			return conflict()
		}
		if err := e.stopAndRemove(ctx, item.ID, grace, false); err != nil {
			return err
		}
	}
	if err := e.removeSecretWrapper(ctx, input); err != nil {
		return err
	}
	return e.removeNetwork(ctx, input)
}

func (e *Executor) stopAndRemove(ctx context.Context, id string, timeout time.Duration, removeVolumes bool) error {
	err := e.stopWithTimeout(ctx, id, timeout)
	if err == nil {
		_, err = e.engine.ContainerRemove(ctx, id, client.ContainerRemoveOptions{RemoveVolumes: removeVolumes})
	}
	return removal(ctx, err)
}

func (e *Executor) stopWithTimeout(ctx context.Context, id string, timeout time.Duration) error {
	seconds := 3
	if timeout > 0 {
		seconds = int(timeout / time.Second)
	}
	_, err := e.engine.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &seconds})
	if err != nil {
		return err
	}
	result, err := e.engine.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	item := result.Container
	if item.ID != id || item.Config == nil || !inactiveWorkload(item.State) {
		return unknown(ctx)
	}
	return nil
}
