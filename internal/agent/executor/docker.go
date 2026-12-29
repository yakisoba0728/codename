package executor

import (
	"context"
	"slices"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

// DockerRevisionBinder projects authorized single-replica Docker work.
type DockerRevisionBinder struct {
	Target                    runtime.TargetRef
	Installation              work.ID
	LegacyApplicationResource bool
	Verify                    func(context.Context, string, []byte, []byte) error
}

func (b DockerRevisionBinder) Bind(ctx context.Context, wire *workcodec.SignedEnvelope) (runtime.VerifiedEnvelope, error) {
	if b.Target.Kind != work.RuntimeDocker || wire.GetScope() != workcodec.EnvironmentWorkScope {
		return runtime.VerifiedEnvelope{}, workcodec.ErrWorkDenied
	}
	key, err := verifyRuntimeWork(ctx, wire, b.Target, b.Installation, workcodec.ServerTarget, workcodec.WorkloadRole, b.Verify)
	if err != nil {
		return runtime.VerifiedEnvelope{}, err
	}
	if wire.GetInput().GetDeliverSecret() != nil {
		if workcodec.IsDockerSecretDelivery(wire) {
			return workcodec.BindDockerSecretDelivery(wire)
		}
		return workcodec.BindImagePullDelivery(wire)
	}
	var action runtime.DockerAction
	if wire.GetInput().GetRetireRevision() != nil {
		action, err = b.retirement(wire, key)
	} else {
		action, err = b.revision(wire, key)
	}
	if err != nil {
		return runtime.VerifiedEnvelope{}, workcodec.ErrWorkDenied
	}
	return runtime.BindVerifiedEnvelope(key, b.Target, action, work.Digest(wire.WorkDigest))
}

func (b DockerRevisionBinder) revision(wire *workcodec.SignedEnvelope, key work.WorkKey) (runtime.DockerAction, error) {
	input := wire.GetInput().GetEnsureRevision()
	image, settings := input.GetImage(), input.GetSettings()
	resource := wire.GetResourceId()
	legacy := b.LegacyApplicationResource && input.GetApplicationId() == resource
	if input == nil || (input.GetServiceId() != resource && !legacy) ||
		len(image.GetDigest()) != len(work.Digest{}) ||
		input.GetKubernetesReplicas() != 0 || input.GetKubernetesStage() != workcodec.KubernetesStageUnspecified || input.GetExpectedActiveRevisionId() != "" ||
		unsupportedDockerSettings(wire) {
		return runtime.DockerAction{}, workcodec.ErrWorkDenied
	}
	placement, err := b.placement(wire, key, input.GetApplicationId(), input.GetRevisionId())
	if err != nil {
		return runtime.DockerAction{}, err
	}
	if input.GetPlacementId() != "" {
		placement.Docker.PlacementID, err = work.ParseID(input.GetPlacementId())
		if err != nil {
			return runtime.DockerAction{}, err
		}
	}
	placement.Docker.Slot = input.GetSlot()
	placement.ImageDigest = work.Digest(image.GetDigest())
	placement.RestartOrdinal = input.GetRestartOrdinal()
	placement.Docker.Operation = runtime.DockerEnsure
	placement.Docker.Repository = image.GetRepository()
	if err := bindDockerPort(input, placement.Docker, legacy); err != nil {
		return runtime.DockerAction{}, err
	}
	placement.Docker.Replicas = 1
	pull, err := dockerImagePull(wire, placement)
	if err != nil {
		return runtime.DockerAction{}, err
	}
	placement.Docker.Pull = pull
	if placement.Docker.Stack, err = workcodec.ReadDockerStack(input); err != nil || legacy && !placement.Docker.Stack.Empty() {
		return runtime.DockerAction{}, workcodec.ErrWorkDenied
	}
	if err := bindDockerSecrets(wire, placement.Docker, legacy); err != nil {
		return runtime.DockerAction{}, err
	}
	placement.Docker.Availability = settings.GetAvailability()
	if placement.Docker.Volumes, err = bindDockerVolumes(input.GetVolumes(), b.Target.TargetID, placement.Docker.Availability, legacy); err != nil {
		return runtime.DockerAction{}, err
	}
	if tmpfs := settings.GetTmpfsPaths(); len(tmpfs) != 0 {
		if legacy {
			return runtime.DockerAction{}, workcodec.ErrWorkDenied
		}
		placement.Docker.Tmpfs = slices.Sorted(slices.Values(tmpfs))
	}
	return runtime.NewDockerAction(placement)
}

func bindDockerPort(input *workcodec.DockerRevision, spec *runtime.DockerPlacement, legacy bool) error {
	if len(input.GetPorts()) != 1 {
		return workcodec.ErrWorkDenied
	}
	service := input.GetPorts()[0]
	port, valid := boundedUint16(service.GetPort())
	protocol := service.GetProtocol()
	if !valid || port == 0 || (protocol != "" && protocol != "TCP" && protocol != "tcp") {
		return workcodec.ErrWorkDenied
	}
	spec.Port = port
	if probe := input.GetSettings().GetReadiness(); probe != nil {
		if legacy || service.GetName() != "http" || protocol == "" || probe.GetPort() != service.GetPort() {
			return workcodec.ErrWorkDenied
		}
		spec.Readiness = runtime.BackendHealth{
			Kind: runtime.ProbeHTTP, Path: probe.GetHttpPath(), Port: port, SuccessMin: 200, SuccessMax: 399,
			Interval: time.Duration(probe.GetIntervalSeconds()) * time.Second,
			Timeout:  time.Duration(probe.GetTimeoutSeconds()) * time.Second,
		}
	}
	return nil
}

// bindDockerVolumes accepts only single-writer claims pinned by the signer to this agent's own server.
func bindDockerVolumes(mounts []*workcodec.DockerVolumeMount, target work.ID, availability string, legacy bool) ([]runtime.DockerVolume, error) {
	if len(mounts) == 0 {
		return nil, nil
	}
	if legacy || availability != "singleton" && availability != "stateful" {
		return nil, workcodec.ErrWorkDenied
	}
	volumes := make([]runtime.DockerVolume, 0, len(mounts))
	for _, mount := range mounts {
		claim, claimErr := work.ParseID(mount.GetClaimId())
		pinned, pinnedErr := work.ParseID(mount.GetPinnedTargetId())
		if claimErr != nil || pinnedErr != nil || pinned != target || mount.GetReadOnly() {
			return nil, workcodec.ErrWorkDenied
		}
		volumes = append(volumes, runtime.DockerVolume{ClaimID: claim, PinnedTargetID: pinned, MountPath: mount.GetMountPath()})
	}
	return volumes, nil
}

func bindDockerSecrets(wire *workcodec.SignedEnvelope, spec *runtime.DockerPlacement, legacy bool) error {
	refs, err := workcodec.DockerRuntimeSecrets(wire.GetInput().GetEnsureRevision())
	if err != nil || len(refs) != 0 && legacy {
		return workcodec.ErrWorkDenied
	}
	if len(refs) == 0 {
		return nil
	}
	project, err := work.ParseID(wire.GetProjectId())
	if err != nil {
		return err
	}
	spec.Secrets = refs
	spec.SecretScope = runtime.DockerSecretScope{Project: project, Trust: work.Generation(wire.TrustGeneration),
		Enrollment: work.Generation(wire.EnrollmentGeneration)}
	return nil
}

func dockerImagePull(wire *workcodec.SignedEnvelope, placement runtime.ResolvedPlacement) (runtime.DockerImagePull, error) {
	credential := wire.GetInput().GetEnsureRevision().GetImage().GetCredentialVersionId()
	if credential == "" {
		return runtime.DockerImagePull{}, nil
	}
	version, versionErr := work.ParseID(credential)
	project, projectErr := work.ParseID(wire.GetProjectId())
	digest, err := workcodec.PullImageDigest(placement.Docker.Repository, placement.ImageDigest, version)
	if versionErr != nil || projectErr != nil || err != nil || wire.Step == 0 || placement.Resource.ID.String() != wire.GetInput().GetEnsureRevision().GetServiceId() {
		return runtime.DockerImagePull{}, workcodec.ErrWorkDenied
	}
	return runtime.DockerImagePull{Project: project, Version: version, ImageReference: digest,
		Trust: work.Generation(wire.TrustGeneration), Enrollment: work.Generation(wire.EnrollmentGeneration)}, nil
}

func (b DockerRevisionBinder) retirement(wire *workcodec.SignedEnvelope, key work.WorkKey) (runtime.DockerAction, error) {
	input := wire.GetInput().GetRetireRevision()
	if input.GetServiceId() != wire.GetResourceId() || input.GetNamespace() != "" {
		return runtime.DockerAction{}, workcodec.ErrWorkDenied
	}
	placement, err := b.placement(wire, key, input.GetApplicationId(), input.GetRevisionId())
	if err != nil {
		return runtime.DockerAction{}, err
	}
	placement.Docker.Operation = runtime.DockerRetire
	placement.Docker.DrainTimeout = time.Duration(input.GetDrainTimeoutSeconds()) * time.Second
	placement.RestartOrdinal = input.GetRestartOrdinal()
	return runtime.NewDockerAction(placement)
}

func (b DockerRevisionBinder) placement(wire *workcodec.SignedEnvelope, key work.WorkKey, app, revisionID string) (runtime.ResolvedPlacement, error) {
	resource, resourceErr := work.ParseID(wire.GetResourceId())
	environment, environmentErr := work.ParseID(wire.GetEnvironmentId())
	application, applicationErr := work.ParseID(app)
	revision, revisionErr := work.ParseID(revisionID)
	if resourceErr != nil || environmentErr != nil || applicationErr != nil || revisionErr != nil {
		return runtime.ResolvedPlacement{}, workcodec.ErrWorkDenied
	}
	return runtime.ResolvedPlacement{
		Resource: runtime.ResourceRef{ID: resource, Generation: work.Generation(wire.GetResourceGeneration()), Fence: work.ResourceFence(wire.GetResourceFence())},
		Target:   b.Target, ApplicationID: application, RevisionID: revision,
		Docker: &runtime.DockerPlacement{
			InstallationID: key.InstallationID, OrganizationID: key.OrganizationID, EnvironmentID: environment,
		},
	}, nil
}

func unsupportedDockerSettings(wire *workcodec.SignedEnvelope) bool {
	settings := wire.GetInput().GetEnsureRevision().GetSettings()
	return settings.GetCpuRequestMillis() != 0 || settings.GetMemoryRequestBytes() != 0 ||
		len(settings.GetRequiredNodeLabels()) != 0 || settings.GetNamespace() != "" || settings.GetLiveness() != nil ||
		settings.GetStartup() != nil || !validDockerAvailability(settings.GetAvailability())
}

func validDockerAvailability(value string) bool {
	switch value {
	case "", "stateless", "replicated", "singleton", "stateful":
		return true
	}
	return false
}
