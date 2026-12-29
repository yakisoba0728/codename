package runtime

import (
	"crypto/sha256"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/managedpg"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

type DockerOperation uint8

const (
	DockerEnsure DockerOperation = 1
	DockerRetire DockerOperation = 3
)

// WorkloadUID and WorkloadGID are shared by the restricted Docker and K profiles.
const (
	WorkloadUID        = 10000
	WorkloadGID        = 10000
	WorkloadEntrypoint = validate.WorkloadEntrypoint
	WorkloadSecretDir  = "/run/secrets"
)

type DockerPlacement struct {
	PlacementID    ID
	Slot           uint32
	InstallationID ID
	OrganizationID ID
	EnvironmentID  ID
	Operation      DockerOperation
	Repository     string
	Pull           DockerImagePull
	Secrets        []work.RuntimeSecret
	SecretScope    DockerSecretScope
	Port           uint16
	Replicas       uint32
	Volumes        []DockerVolume
	Tmpfs          []string
	Stack          work.DockerStack
	Availability   string
	FixedPort      uint16
	Readiness      BackendHealth
	DrainTimeout   time.Duration
}

type DockerSecretScope struct {
	Project           ID
	Trust, Enrollment work.Generation
}

type DockerImagePull struct {
	Project, Version  ID
	ImageReference    Digest
	Trust, Enrollment work.Generation
}

type DockerVolume struct {
	ClaimID        ID
	PinnedTargetID ID
	MountPath      string
}

type DockerReplica struct {
	InstanceID     string
	PlacementID    ID
	Slot           uint32
	Resource       ResourceRef
	RevisionID     ID
	ImageDigest    Digest
	SpecDigest     Digest
	RestartOrdinal uint64
	// RestartCount is the engine's counter for this container, independent
	// of the ordinal assigned to a user-requested replacement.
	RestartCount uint32
	LastExitCode *uint32
	OOMKilled    bool
	Uplink       netip.AddrPort
	Running      bool
	Address      string
	Port         uint16
}

type DockerAction struct {
	input ResolvedPlacement
	kind  work.ActionKind
}

func NewDockerAction(input ResolvedPlacement) (DockerAction, error) {
	if !validDockerScope(input) {
		return DockerAction{}, errcode.RUN002
	}
	var kind work.ActionKind
	switch input.Docker.Operation {
	case DockerEnsure:
		kind = work.ActionEnsureRevision
		if input.Docker.DrainTimeout != 0 || !validDockerWorkload(input) {
			return DockerAction{}, errcode.RUN002
		}
	case DockerRetire:
		if input.Docker.DrainTimeout < 0 || input.Docker.DrainTimeout > time.Hour {
			return DockerAction{}, errcode.RUN002
		}
		kind = work.ActionRetireRevision
	default:
		return DockerAction{}, errcode.RUN001
	}
	if input.RevisionID == (ID{}) {
		return DockerAction{}, errcode.RUN002
	}
	return DockerAction{input: cloneDockerPlacement(input), kind: kind}, nil
}

func validDockerScope(input ResolvedPlacement) bool {
	spec := input.Docker
	return input.Target.Kind == work.RuntimeDocker && input.ValidRuntimePlacement() && spec.InstallationID != (ID{}) &&
		spec.OrganizationID != (ID{}) && spec.EnvironmentID != (ID{}) && input.ApplicationID != (ID{})
}

func (p DockerPlacement) StopBeforeStart() bool {
	return RestartInterruption(p.Availability, p.FixedPort != 0, len(p.Volumes) != 0) != ""
}

// RestartInterruption is shared by plan review and the runtime replacement order.
func RestartInterruption(availability string, fixedPort, volume bool) string {
	switch {
	case availability == "singleton":
		return "singleton"
	case availability == "stateful":
		return "stateful"
	case fixedPort:
		return "fixed-port"
	case volume:
		return "single-writer-volume"
	default:
		return ""
	}
}

func validDockerWorkload(input ResolvedPlacement) bool {
	spec := input.Docker
	return input.ImageDigest != (Digest{}) && validate.OCIRepository(spec.Repository) && spec.Pull.valid() &&
		validDockerStack(spec) &&
		(spec.Readiness == (BackendHealth{}) || ValidDockerHTTPReadiness(spec.Readiness, spec.Port)) &&
		spec.Port != 0 && spec.Replicas == 1 && ValidDockerVolumes(input) && ValidDockerTmpfs(input) && validDockerSecrets(input)
}

func validDockerStack(spec *DockerPlacement) bool {
	return spec.Stack.Empty() || (spec.Stack.Valid(spec.Secrets) && spec.Slot != 0 && (!spec.Stack.Networked() || spec.Slot == 1) && spec.PlacementID != (ID{}) &&
		spec.FixedPort == 0 && len(spec.Tmpfs) == 0 && (len(spec.Volumes) == 0 || len(spec.Secrets) == 0))
}

// ValidDockerHTTPReadiness checks both signed placements and probes recovered from container labels.
func ValidDockerHTTPReadiness(health BackendHealth, servicePort uint16) bool {
	return health.Kind == ProbeHTTP && !health.Weak && len(health.Path) <= work.MaxHTTPReadinessPath && validate.HTTPProbePath(health.Path) &&
		servicePort != 0 && health.Port == servicePort && health.SuccessMin == 200 && health.SuccessMax == 399 &&
		health.Interval >= time.Second && health.Interval <= 300*time.Second && health.Interval%time.Second == 0 &&
		health.Timeout >= time.Second && health.Timeout <= 60*time.Second && health.Timeout%time.Second == 0
}

func validDockerSecrets(input ResolvedPlacement) bool {
	spec := input.Docker
	if len(spec.Secrets) == 0 {
		return spec.SecretScope == (DockerSecretScope{})
	}
	scope := spec.SecretScope
	return scope.Project != (ID{}) && scope.Trust != 0 && scope.Enrollment != 0 &&
		work.ValidRuntimeSecrets(spec.Secrets) && (!spec.StopBeforeStart() || ManagedPostgreSQL(input))
}

// ManagedPostgreSQL is the sole exclusive writer that may receive a secret.
func ManagedPostgreSQL(input ResolvedPlacement) bool {
	spec := input.Docker
	return spec != nil && len(spec.Volumes) == 1 && spec.FixedPort == 0 && spec.Slot == 1 &&
		spec.PlacementID != (ID{}) && spec.Readiness == (BackendHealth{}) &&
		slices.Equal(spec.Tmpfs, managedpg.ScratchPaths()) &&
		managedpg.RuntimeProfile(spec.Repository, input.ImageDigest, uint32(spec.Port), spec.Availability, spec.Volumes[0].MountPath, spec.Secrets)
}

func (p DockerImagePull) valid() bool {
	return p == (DockerImagePull{}) || p.Project != (ID{}) && p.Version != (ID{}) &&
		p.ImageReference != (Digest{}) && p.Trust != 0 && p.Enrollment != 0
}

// ValidDockerVolumes is also used by the planner to classify invalid mount inputs.
func ValidDockerVolumes(input ResolvedPlacement) bool {
	spec := input.Docker
	if spec == nil || len(spec.Volumes) > 16 {
		return false
	}
	claims := make(map[ID]bool, len(spec.Volumes))
	for i, volume := range spec.Volumes {
		if volume.ClaimID == (ID{}) || claims[volume.ClaimID] ||
			volume.PinnedTargetID != input.Target.TargetID || !ValidMountPath(volume.MountPath) {
			return false
		}
		for _, prior := range spec.Volumes[:i] {
			if MountPathsOverlap(prior.MountPath, volume.MountPath) {
				return false
			}
		}
		claims[volume.ClaimID] = true
	}
	return true
}

// MaxDockerTmpfs bounds the declared writable scratch paths of one workload.
const MaxDockerTmpfs = 4

// ValidDockerTmpfs accepts a few clean scratch paths that neither overlap each other nor any volume mount.
func ValidDockerTmpfs(input ResolvedPlacement) bool {
	spec := input.Docker
	if spec == nil || len(spec.Tmpfs) > MaxDockerTmpfs {
		return false
	}
	for i, target := range spec.Tmpfs {
		if !ValidMountPath(target) || slices.ContainsFunc(spec.Tmpfs[:i], func(prior string) bool { return MountPathsOverlap(prior, target) }) ||
			slices.ContainsFunc(spec.Volumes, func(volume DockerVolume) bool { return MountPathsOverlap(volume.MountPath, target) }) {
			return false
		}
	}
	return true
}

// ValidMountPath and MountPathsOverlap apply the same rules as Compose.
func ValidMountPath(value string) bool   { return validate.ValidMountPath(value) }
func MountPathsOverlap(a, b string) bool { return validate.MountPathsOverlap(a, b) }

func cloneDockerPlacement(input ResolvedPlacement) ResolvedPlacement {
	if input.Docker != nil {
		spec := *input.Docker
		spec.Volumes = slices.Clone(spec.Volumes)
		spec.Secrets = slices.Clone(spec.Secrets)
		spec.Tmpfs = slices.Clone(spec.Tmpfs)
		spec.Stack.Environment = slices.Clone(spec.Stack.Environment)
		input.Docker = &spec
	}
	return input
}

func (a DockerAction) Kind() work.ActionKind        { return a.kind }
func (a DockerAction) Resource() ResourceRef        { return a.input.Resource }
func (a DockerAction) Placement() ResolvedPlacement { return cloneDockerPlacement(a.input) }

// DockerSpecDigest describes the immutable runtime specification shared by the worker and its verifier.
func DockerSpecDigest(repository string, image Digest, port uint16, ordinal uint64, fixedPort uint16, volumes []DockerVolume) Digest {
	return DockerSpecDigestWithTmpfs(repository, image, port, ordinal, fixedPort, volumes, nil)
}

// DockerSpecDigestWithTmpfs additionally binds the declared tmpfs paths; an empty set keeps the legacy digest.
func DockerSpecDigestWithTmpfs(repository string, image Digest, port uint16, ordinal uint64, fixedPort uint16, volumes []DockerVolume, tmpfs []string) Digest {
	fields := []string{repository + "@sha256:" + image.String(), strconv.Itoa(int(port))}
	for _, volume := range volumes {
		fields = append(fields, volume.ClaimID.String(), volume.MountPath)
	}
	if ordinal != 0 {
		fields = append(fields, "restart_ordinal", strconv.FormatUint(ordinal, 10))
	}
	if fixedPort != 0 {
		fields = append(fields, "fixed_port", strconv.Itoa(int(fixedPort)))
	}
	if len(tmpfs) != 0 {
		fields = append(fields, "tmpfs")
		fields = append(fields, slices.Sorted(slices.Values(tmpfs))...)
	}
	return sha256.Sum256([]byte(strings.Join(fields, "\x00")))
}

// DockerStackDigest preserves all earlier workload digests when no Compose
// settings were signed. The environment is in canonical key order.
func DockerStackDigest(base Digest, stack work.DockerStack) Digest {
	if stack.Empty() {
		return base
	}
	encoded, _ := json.Marshal(stack)
	return sha256.Sum256(append(base[:], encoded...))
}

// VolumeEvidence binds a named-volume archive to its claim and to the content,
// numeric ownership, permission bits and extended attributes of every entry.
type VolumeEvidence struct {
	Claim   ID
	Entries int64
	Content Digest
}

func (e VolumeEvidence) Valid() bool {
	return e.Claim != (ID{}) && e.Entries > 0 && e.Content != (Digest{})
}
