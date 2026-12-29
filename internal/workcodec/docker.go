package workcodec

import (
	"math"
	"slices"
	"strings"
	"time"

	agentv1 "github.com/codename-dev/codename/internal/gen/agent/v1"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	ServerTarget                   = agentv1.TargetKind_TARGET_KIND_SERVER
	WorkloadRole                   = agentv1.AgentRole_AGENT_ROLE_WORKLOAD
	dockerRevision                 = work.DockerRevisionCapability
	DockerServingCapability        = "docker-serving-revisions"
	DockerVolumeCapability         = "docker-volume-revisions"
	DockerTmpfsCapability          = "docker-workload-tmpfs"
	DockerPostgreSQLCapability     = "docker-postgresql-18"
	DockerStackCapability          = "docker-compose-services"
	DockerSettingsCapability       = "docker-workload-settings"
	DockerDatabaseClientCapability = "docker-postgresql-client"
)

func DockerCompatibility() Compatibility {
	return Compatibility{Version: HeldRetryWorkloadVersion, Protocol: 1, MinProtocol: 1, JournalSchema: 1,
		Capabilities: []string{dockerRevision, work.CapabilityRestart, DockerServingCapability, DockerVolumeCapability, DockerTmpfsCapability,
			DockerPostgreSQLCapability, DockerStackCapability, DockerSettingsCapability, DockerDatabaseClientCapability}}
}

func DockerActions() map[work.ActionKind]ActionRequirement {
	requirement := ActionRequirement{Version: "0.1.0", Capability: dockerRevision}
	return map[work.ActionKind]ActionRequirement{work.ActionEnsureRevision: requirement, work.ActionRetireRevision: requirement}
}

type DockerRevision = agentv1.EnsureRevision
type WorkloadSettings = agentv1.WorkloadSettings
type DockerVolumeMount = agentv1.VolumeMount
type DockerEnvironmentNetwork = agentv1.EnvironmentNetwork

// DockerVolumeInput is one claim mounted into the workload; PinnedTarget is the server the claim lives on.
type DockerVolumeInput struct {
	Claim, PinnedTarget work.ID
	MountPath           string
	ReadOnly            bool
}

type DockerRevisionInput struct {
	PullVersion                               work.ID
	Application, Service, Revision, Placement work.ID
	Slot                                      uint32
	Repository                                string
	ImageDigest                               work.Digest
	Port                                      uint32
	RestartOrdinal                            uint64
	Secrets                                   []work.RuntimeSecret
	Volumes                                   []DockerVolumeInput
	Availability                              string
	Readiness                                 work.HTTPReadiness
	Stack                                     work.DockerStack
}

func PrepareDockerRevision(input DockerRevisionInput) (SignerInput, []byte, error) {
	volumes, ok := dockerVolumeMounts(input.Volumes)
	if !work.ValidRuntimeSecrets(input.Secrets) || !ok {
		return SignerInput{}, nil, ErrNonCanonical
	}
	message := &agentv1.WorkInput{Action: &agentv1.WorkInput_EnsureRevision{EnsureRevision: &agentv1.EnsureRevision{
		ApplicationId: input.Application.String(), ServiceId: input.Service.String(), RevisionId: input.Revision.String(),
		PlacementId: input.Placement.String(), Slot: input.Slot, RestartOrdinal: input.RestartOrdinal,
		Image: &agentv1.ImageReference{Repository: input.Repository, Digest: input.ImageDigest[:]},
		Ports: []*agentv1.ServicePort{{Name: "http", Port: input.Port, Protocol: "tcp"}}, Volumes: volumes,
	}}}
	if err := dockerSettings(message.GetEnsureRevision(), input); err != nil {
		return SignerInput{}, nil, err
	}
	for _, ref := range input.Secrets {
		message.GetEnsureRevision().Secrets = append(message.GetEnsureRevision().Secrets, runtimeSecretReference(ref))
	}
	if input.PullVersion != (work.ID{}) {
		message.GetEnsureRevision().GetImage().CredentialVersionId = input.PullVersion.String()
	}
	raw, err := Canonical(message)
	if err != nil {
		return SignerInput{}, nil, err
	}
	parsed, err := DecodeSignerInput(raw)
	return parsed, raw, err
}

func dockerSettings(revision *DockerRevision, input DockerRevisionInput) error {
	p := input.Readiness
	if p == (work.HTTPReadiness{}) && input.Availability == "" && input.Stack.Empty() {
		return nil // Preserve existing digests when no settings were declared.
	}
	revision.Settings = &agentv1.WorkloadSettings{Availability: input.Availability}
	if !input.Stack.Empty() {
		if err := setDockerStack(revision, input); err != nil {
			return err
		}
	}
	if p == (work.HTTPReadiness{}) && input.Slot == 1 && input.Placement != (work.ID{}) &&
		len(input.Volumes) == 1 && !input.Volumes[0].ReadOnly &&
		managedpg.RuntimeProfile(input.Repository, input.ImageDigest, input.Port, input.Availability, input.Volumes[0].MountPath, input.Secrets) {
		revision.Settings.TmpfsPaths = managedpg.ScratchPaths()
	}
	if p != (work.HTTPReadiness{}) {
		if !p.Valid() || input.Port == 0 || input.Port > math.MaxUint16 {
			return ErrNonCanonical
		}
		revision.Settings.Readiness = &agentv1.ProbeSpec{HttpPath: p.Path, Port: input.Port,
			IntervalSeconds: uint32(p.IntervalSeconds), TimeoutSeconds: uint32(p.TimeoutSeconds)}
	}
	return nil
}

func dockerVolumeMounts(inputs []DockerVolumeInput) ([]*agentv1.VolumeMount, bool) {
	mounts := make([]*agentv1.VolumeMount, 0, len(inputs))
	claims := make(map[work.ID]bool, len(inputs))
	for _, volume := range inputs {
		if volume.Claim == (work.ID{}) || volume.PinnedTarget == (work.ID{}) || volume.MountPath == "" || claims[volume.Claim] {
			return nil, false
		}
		claims[volume.Claim] = true
		mounts = append(mounts, &agentv1.VolumeMount{ClaimId: volume.Claim.String(), MountPath: volume.MountPath,
			ReadOnly: volume.ReadOnly, PinnedTargetId: volume.PinnedTarget.String()})
	}
	slices.SortFunc(mounts, func(a, b *agentv1.VolumeMount) int { return strings.Compare(a.MountPath, b.MountPath) })
	for i := 1; i < len(mounts); i++ {
		if mounts[i].MountPath == mounts[i-1].MountPath {
			return nil, false
		}
	}
	return mounts, true
}

type DockerRetirementInput struct {
	Application, Service, Revision work.ID
	RestartOrdinal                 uint64
	DrainTimeout                   time.Duration
}

// PrepareDockerRetirement drains, stops and removes one instance of a revision.
func PrepareDockerRetirement(input DockerRetirementInput) (SignerInput, []byte, error) {
	seconds := input.DrainTimeout / time.Second
	if seconds <= 0 || seconds > math.MaxUint32 || input.DrainTimeout%time.Second != 0 {
		return SignerInput{}, nil, ErrNonCanonical
	}
	message := &agentv1.WorkInput{Action: &agentv1.WorkInput_RetireRevision{RetireRevision: &agentv1.RetireRevision{
		ApplicationId: input.Application.String(), ServiceId: input.Service.String(), RevisionId: input.Revision.String(),
		DrainTimeoutSeconds: uint32(seconds), RestartOrdinal: input.RestartOrdinal,
	}}}
	raw, err := Canonical(message)
	if err != nil {
		return SignerInput{}, nil, err
	}
	parsed, err := DecodeSignerInput(raw)
	return parsed, raw, err
}
