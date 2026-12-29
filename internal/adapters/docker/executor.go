// Package docker executes verified Docker work against one node's Engine.
package docker

import (
	"context"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/egress/probe"
	"github.com/moby/moby/client"
)

type Executor struct {
	engine          *client.Client
	installation    work.ID
	target          work.TargetRef
	stateDir        string
	appliedReader   AppliedReader
	readiness       ReadinessProbe
	privateHTTP     func(context.Context, netip.AddrPort, string) (int, error)
	uplink          *UplinkOptions
	registryArchive RegistryArchive
}

// AppliedReader supplies the node journal's committed resource state.
type AppliedReader interface {
	LastApplied(context.Context, work.ID) (runtime.AppliedResource, error)
}

// ReadinessProbe supplies legacy readiness evidence when the service declares no HTTP path.
type ReadinessProbe func(context.Context, runtime.DockerReplica) (runtime.PublicProbe, error)

// RegistryArchive writes a verified image archive for the exact approved reference.
// A permanent rejection must be marked REQ006 or RUN002. An unclassified
// transport error cannot establish that the image is invalid.
type RegistryArchive func(context.Context, io.Writer, string, secretvalue.Value) error

type Options struct {
	// StateDirectory binds an offline owner command to the same transition lock as the enrolled agent.
	StateDirectory  string
	Journal         AppliedReader
	Readiness       ReadinessProbe
	Uplink          *UplinkOptions
	RegistryArchive RegistryArchive
}

var _ runtime.RuntimeExecutor = (*Executor)(nil)

func OpenUnixSocket(path string, installation work.ID, target work.TargetRef, options ...Options) (*Executor, error) {
	engine, err := unixClient(path)
	if err != nil {
		return nil, err
	}
	executor, err := New(engine, installation, target, options...)
	if err != nil {
		_ = engine.Close()
		return nil, err
	}
	return executor, nil
}

func unixClient(path string) (*client.Client, error) {
	if !filepath.IsAbs(path) {
		return nil, policy()
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return nil, policy()
	}
	return client.New(client.WithHost("unix://" + path))
}

// CheckEngine runs the same read-only compatibility check as startup before
// a new node has an agent ID. No executor or runtime state is created.
func CheckEngine(ctx context.Context, path string) error {
	engine, err := unixClient(path)
	if err != nil {
		return err
	}
	defer func() { _ = engine.Close() }()
	caps, err := engineCapabilities(ctx, engine)
	if err != nil {
		return err
	}
	if len(caps.Diagnostics) != 0 {
		return errcode.RUN001
	}
	return nil
}

func (e *Executor) Close() error { return e.engine.Close() }

// New binds one executor to the local Engine and to the enrolled target.
func New(engine *client.Client, installation work.ID, target work.TargetRef, options ...Options) (*Executor, error) {
	if len(options) > 1 || engine == nil || !strings.HasPrefix(engine.DaemonHost(), "unix://") || installation == (work.ID{}) || target.Kind != work.RuntimeDocker ||
		target.TargetID == (work.ID{}) || target.AgentID == (work.ID{}) {
		return nil, policy()
	}
	var state string
	if len(options) > 0 {
		state = options[0].StateDirectory
	}
	dir, err := stateDirectory(strings.TrimPrefix(engine.DaemonHost(), "unix://"), state)
	if err != nil {
		return nil, err
	}
	executor := &Executor{engine: engine, installation: installation, target: target, stateDir: dir, privateHTTP: probe.PrivateHTTP}
	if len(options) != 0 {
		executor.appliedReader = options[0].Journal
		executor.readiness = options[0].Readiness
		executor.registryArchive = options[0].RegistryArchive
		if options[0].Uplink != nil {
			config, err := options[0].Uplink.validated()
			if err != nil {
				return nil, err
			}
			executor.uplink = &config
		}
	}
	return executor, nil
}

func (e *Executor) Capabilities(ctx context.Context, target work.TargetRef) (runtime.CapabilitySet, error) {
	if err := e.checkTarget(target); err != nil {
		return runtime.CapabilitySet{}, err
	}
	return engineCapabilities(ctx, e.engine)
}

func engineCapabilities(ctx context.Context, engine *client.Client) (runtime.CapabilitySet, error) {
	version, err := engine.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return runtime.CapabilitySet{}, unknown(ctx)
	}
	caps := runtime.CapabilitySet{Runtime: work.RuntimeDocker, Version: version.Version, APIVersion: engine.ClientVersion()}
	if version.Os != "linux" || !supportedAPI(caps.APIVersion) || !supportedAPI(version.APIVersion) {
		caps.Diagnostics = runtime.Diagnostics{{Code: string(errcode.RUN001), Field: "engine"}}
	} else {
		caps.Restart = true
	}
	return caps, nil
}

func supportedAPI(version string) bool {
	major, minor, ok := strings.Cut(version, ".")
	number, err := strconv.ParseUint(minor, 10, 16)
	return ok && major == "1" && err == nil && number >= 57
}

func (e *Executor) checkTarget(target work.TargetRef) error {
	if target.Kind != work.RuntimeDocker {
		return errcode.RUN001
	}
	if target != e.target {
		return errcode.RES001
	}
	return nil
}

func (e *Executor) Apply(ctx context.Context, envelope runtime.VerifiedEnvelope) (runtime.Receipt, error) {
	return e.applyWork(ctx, envelope, secretvalue.Value{}, nil)
}

func (e *Executor) ApplyWithRegistryCredential(ctx context.Context, envelope runtime.VerifiedEnvelope,
	credential secretvalue.Value) (runtime.Receipt, error) {
	return e.applyWork(ctx, envelope, credential, nil)
}

func (e *Executor) ApplyWithRuntimeSecrets(ctx context.Context, envelope runtime.VerifiedEnvelope,
	credential secretvalue.Value, values []runtime.DockerSecretValue) (runtime.Receipt, error) {
	return e.applyWork(ctx, envelope, credential, values)
}

func (e *Executor) applyWork(ctx context.Context, envelope runtime.VerifiedEnvelope, credential secretvalue.Value,
	values []runtime.DockerSecretValue) (runtime.Receipt, error) {
	if envelope.Action() == nil {
		return receipt(work.ResourceRef{}, policy())
	}
	if envelope.Target().Kind != work.RuntimeDocker {
		return receipt(work.ResourceRef{}, errcode.RUN001)
	}
	if envelope.Target() != e.target {
		return receipt(work.ResourceRef{}, errcode.AGENT003)
	}
	action, ok := envelope.Action().(runtime.DockerAction)
	if !ok || action.Kind() == 0 {
		return receipt(work.ResourceRef{}, errcode.RUN001)
	}
	input := action.Placement()
	if (credential != (secretvalue.Value{})) != (input.Docker.Pull.Version != (work.ID{})) ||
		!matchesRuntimeSecretValues(input.Docker.Secrets, values) {
		return receipt(input.Resource, errcode.RUN002)
	}
	key := envelope.Key()
	if input.Target != e.target {
		return receipt(input.Resource, errcode.AGENT003)
	}
	if key.InstallationID != e.installation || key.InstallationID != input.Docker.InstallationID ||
		key.OrganizationID != input.Docker.OrganizationID {
		return receipt(input.Resource, policy())
	}

	root, lock, err := e.lock(ctx)
	if err != nil {
		return receipt(input.Resource, err)
	}
	defer func() { _ = root.Close(); _ = lock.Close() }()
	if err := e.apply(ctx, root, key, input, credential, values); err != nil {
		return receipt(input.Resource, err)
	}
	if e.appliedReader == nil {
		return receipt(input.Resource, e.recordApplied(root, input, envelope))
	}
	return receipt(input.Resource, nil)
}

func (e *Executor) apply(ctx context.Context, root *os.Root, key work.WorkKey, input runtime.ResolvedPlacement, credential secretvalue.Value,
	values []runtime.DockerSecretValue) error {
	caps, err := e.Capabilities(ctx, e.target)
	if err != nil {
		return err
	}
	if len(caps.Diagnostics) != 0 {
		return errcode.RUN001
	}
	owned, err := e.ownedReplicas(ctx, input.Resource.ID)
	if err != nil {
		return err
	}
	if err = checkReplicas(owned, input); err != nil {
		return err
	}
	applied, err := e.applied(ctx, root, input.Resource.ID)
	if err != nil {
		return err
	}
	if err := e.recordWorkFence(root, input, key, applied); err != nil {
		return err
	}
	switch input.Docker.Operation {
	case runtime.DockerEnsure:
		return e.ensureRevision(ctx, input, applied, credential, values)
	case runtime.DockerRetire:
		if err := e.retire(ctx, input); err != nil {
			return err
		}
		instance := revisionInstance{input.RevisionID, input.RestartOrdinal}
		_, _, reclaim := work.ParseDockerReclaimStep(key.Step)
		if instance.removesApplied(key, applied) || (!reclaim && applied.RevisionID == (work.ID{})) {
			return e.verifyRetiredSlot(ctx, input.Resource.ID)
		}
		return nil
	default:
		return errcode.RUN001
	}
}

// A retired serving slot must be empty even if its journal no longer names
// a current instance. Never stop an unreviewed sibling or report success
// while it can still be running.
func (e *Executor) verifyRetiredSlot(ctx context.Context, resource work.ID) error {
	remaining, err := e.ownedReplicas(ctx, resource)
	if err != nil {
		return unknown(ctx)
	}
	for _, item := range remaining {
		if !isResourceHelper(item, resource) && !inactiveWorkload(item.State) {
			return unknown(ctx)
		}
	}
	return nil
}

func receipt(resource work.ResourceRef, err error) (runtime.Receipt, error) {
	result := runtime.Receipt{Resource: resource}
	if err == nil {
		result.Outcome = runtime.OutcomeObserved
		result.ObservedAt = time.Now()
		return result, nil
	}
	failure := errcode.Of(err)
	result.Outcome = runtime.OutcomeRejected
	if failure == errcode.WORK002 {
		result.Outcome = runtime.OutcomeUnknown
	}
	result.Code = string(failure)
	return result, err
}

func policy() error { return errcode.RUN002 }

func conflict() error { return errcode.RES002 }

func unknown(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	return errcode.WORK002
}
