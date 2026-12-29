package traefik

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/workcodec"
)

var (
	ErrRoute       = errors.New(routeError)
	ErrRollback    = errors.New("last known route restoration failed")
	entryPointName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,62}$`)
)

const defaultProbeTimeout = 10 * time.Second

type ProbeResponse struct {
	StatusCode int
	Revision   string
	// Certificate is the leaf a TLS probe verified for the requested host, if the probe used TLS.
	Certificate *runtime.ServingCertificate
}

// Probe requests the approved host on this edge. An ACME edge probe must verify its TLS chain and SNI.
type Probe func(context.Context, runtime.ApprovedHostname) (ProbeResponse, error)

type Options struct {
	PreviewZone          string
	Target               runtime.TargetRef
	Installation         runtime.ID
	BackendProbe         BackendProbe
	LoadedBackends       LoadedBackends
	PublicProbe          Probe
	ConfirmRolloutPublic bool
	EntryPoint           string
	ACMEResolver         string
	ReservedHosts        []runtime.ApprovedHostname
	ProbeTimeout         time.Duration
}

type Renderer struct {
	previewZone          string
	target               runtime.TargetRef
	installation         runtime.ID
	root                 *os.Root
	entryPoint           string
	acmeResolver         string
	probe                Probe
	publicProbe          Probe
	confirmRolloutPublic bool
	probeTimeout         time.Duration
	reserved             map[runtime.ApprovedHostname]struct{}
	owners               map[runtime.ApprovedHostname]runtime.ID
	recoveryRequired     bool
	recoveryCandidate    routeConfig
	recoveryPrior        confirmedRoute
	backendProbe         BackendProbe
	loadedBackends       LoadedBackends
	stopHealth           context.CancelFunc
	healthDone           chan struct{}
	mu                   sync.Mutex
}

var _ runtime.RouteRenderer = (*Renderer)(nil)

// New opens an agent-owned directory. Traefik watches its dynamic subdirectory.
func New(ctx context.Context, directory string, probe Probe, options Options) (*Renderer, error) {
	if !entryPointName.MatchString(options.EntryPoint) || options.EntryPoint == "traefik" {
		return nil, fmt.Errorf("%w: invalid application entry point", ErrRoute)
	}
	if options.ACMEResolver != "" && !entryPointName.MatchString(options.ACMEResolver) {
		return nil, fmt.Errorf("%w: invalid ACME resolver name", ErrRoute)
	}
	if probe == nil || options.ProbeTimeout < 0 || options.ConfirmRolloutPublic && options.PublicProbe == nil {
		return nil, fmt.Errorf("%w: invalid probe configuration", ErrRoute)
	}
	if options.ProbeTimeout == 0 {
		options.ProbeTimeout = defaultProbeTimeout
	}
	reserved := make(map[runtime.ApprovedHostname]struct{}, len(options.ReservedHosts))
	for _, host := range options.ReservedHosts {
		if !validHost(host) {
			return nil, fmt.Errorf("%w: invalid reserved hostname", ErrRoute)
		}
		reserved[host] = struct{}{}
	}
	root, err := openStore(directory)
	if err != nil {
		return nil, err
	}
	renderer := &Renderer{
		root: root, target: options.Target, installation: options.Installation,
		entryPoint: options.EntryPoint, acmeResolver: options.ACMEResolver,
		probe: probe, publicProbe: options.PublicProbe, confirmRolloutPublic: options.ConfirmRolloutPublic, probeTimeout: options.ProbeTimeout, reserved: reserved,
		owners: make(map[runtime.ApprovedHostname]runtime.ID),
	}
	renderer.backendProbe, renderer.loadedBackends = options.BackendProbe, options.LoadedBackends
	if renderer.backendProbe == nil {
		renderer.backendProbe = backendProbe
	}
	if err := renderer.reservePreviewZone(options.PreviewZone); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	if err := renderer.recoverRoutes(ctx); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	healthCtx, cancel := context.WithCancel(ctx)
	renderer.stopHealth = cancel
	renderer.healthDone = make(chan struct{})
	go renderer.watchHealth(healthCtx)
	return renderer, nil
}

func (r *Renderer) Close() error {
	r.stopHealth()
	<-r.healthDone
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.root.Close()
}

// ApplySigned uses the renderer's durable publication record as the compare
// value for a verified action received by the edge.
func (r *Renderer) ApplySigned(ctx context.Context, envelope runtime.VerifiedEnvelope) (runtime.RouteReceipt, error) {
	action, ok := envelope.Action().(routeAction)
	if !ok || envelope.Action().Kind() != work.ActionApplyRoute || envelope.Target() != r.target ||
		envelope.Key().InstallationID != r.installation {
		return runtime.RouteReceipt{}, ErrRoute
	}
	intent := action.RouteIntent()
	r.mu.Lock()
	known, err := r.known(intent.Resource)
	r.mu.Unlock()
	if err != nil {
		return runtime.RouteReceipt{}, err
	}
	prepared, err := r.Prepare(ctx, runtime.LastKnownRoute(known.Handle), intent)
	if err != nil {
		return runtime.RouteReceipt{}, err
	}
	receipt, err := r.Apply(ctx, envelope, prepared)
	if err != nil || r.publicProbe == nil {
		return receipt, err
	}
	observation, err := r.Observe(ctx, intent.Resource)
	if err == nil {
		receipt.PublicReadyAt = observation.ReadyAt
	}
	return receipt, nil
}

func (r *Renderer) publicReadyAt(ctx context.Context, host runtime.ApprovedHostname) time.Time {
	ctx, cancel := context.WithTimeout(ctx, r.probeTimeout)
	defer cancel()
	response, err := r.publicProbe(ctx, host)
	// The tunnel's catch-all rule also responds with a 404. Use the same
	// success range for ongoing observations as for rollout confirmation.
	if err != nil || ctx.Err() != nil || response.StatusCode < 200 || response.StatusCode >= 500 ||
		(r.confirmRolloutPublic && response.StatusCode >= 400) {
		return time.Time{}
	}
	return time.Now().UTC()
}

func (r *Renderer) Prepare(ctx context.Context, last runtime.LastKnownRoute, intent runtime.RouteIntent) (runtime.PreparedRoute, error) {
	config, err := r.render(intent)
	if err != nil {
		return runtime.PreparedRoute{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return runtime.PreparedRoute{}, err
	}
	known, err := r.known(intent.Resource)
	if err != nil {
		return runtime.PreparedRoute{}, err
	}
	want := runtime.LastKnownRoute{Resource: known.Handle.Resource, Digest: known.Handle.Digest}
	if last != want {
		return runtime.PreparedRoute{}, fmt.Errorf("%w: last known route changed", ErrRoute)
	}
	if err := r.checkHost(config); err != nil {
		return runtime.PreparedRoute{}, err
	}
	if known.Handle == config.Handle {
		return config.Handle, nil
	}
	if err := r.writeAtomic(stagedPath(intent.Resource), config.Document, 0o644); err != nil {
		return runtime.PreparedRoute{}, err
	}
	return config.Handle, nil
}

// The verifier supplies route inputs bound to the signed work.
type routeAction interface {
	RouteIntent() runtime.RouteIntent
}

func (r *Renderer) boundConfig(envelope runtime.VerifiedEnvelope, prepared runtime.PreparedRoute) (routeConfig, error) {
	if (r.target != (runtime.TargetRef{}) && envelope.Target() != r.target) ||
		(r.installation != (runtime.ID{}) && envelope.Key().InstallationID != r.installation) {
		return routeConfig{}, fmt.Errorf("%w: route target mismatch", ErrRoute)
	}
	action := envelope.Action()
	intentAction, ok := action.(routeAction)
	if removal, ok := action.(interface{ RouteRemoval() bool }); ok && removal.RouteRemoval() {
		return routeConfig{}, ErrRoute
	}
	if !ok || action.Kind() != work.ActionApplyRoute || envelope.Target().Kind != work.RuntimeDocker ||
		action.Resource() != prepared.Resource {
		return routeConfig{}, fmt.Errorf("%w: invalid verified route action", ErrRoute)
	}
	config, err := r.render(intentAction.RouteIntent())
	if err != nil {
		return routeConfig{}, err
	}
	if config.Handle != prepared {
		return routeConfig{}, fmt.Errorf("%w: candidate differs from verified intent", ErrRoute)
	}
	if config.Group != (runtime.ID{}) {
		key := envelope.Key()
		config.Installation, config.Organization, config.Target = key.InstallationID, key.OrganizationID, key.TargetID
	}
	if route, ok := action.(work.EdgeRouteAction); ok {
		config.ExpectedTransition = route.ExpectedTransition
	}
	return config, nil
}

func (r *Renderer) Apply(ctx context.Context, envelope runtime.VerifiedEnvelope, prepared runtime.PreparedRoute) (runtime.RouteReceipt, error) {
	config, err := r.boundConfig(envelope, prepared)
	if err != nil {
		return runtime.RouteReceipt{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.recoverPublication(ctx); err != nil {
		return runtime.RouteReceipt{}, err
	}
	known, err := r.known(prepared.Resource)
	if err != nil {
		return runtime.RouteReceipt{}, err
	}
	if err := r.compareRouteTransition(ctx, known, config); err != nil {
		return runtime.RouteReceipt{}, err
	}
	if known.Handle == prepared {
		return known.Receipt, nil
	}
	if err := r.publish(ctx, config, known.Handle.Resource); err != nil {
		return runtime.RouteReceipt{}, err
	}

	receipt := runtime.RouteReceipt{Resource: prepared.Resource, AppliedAt: time.Now().UTC()}
	if err := r.confirmAndRemember(ctx, config, receipt, r.confirmRolloutPublic && envelope.Key().Step >= work.FirstRolloutRouteStep); err != nil {
		if restoreErr := r.restore(ctx, config, known); restoreErr != nil {
			r.recoveryRequired = true
			r.recoveryCandidate, r.recoveryPrior = config, known
			return receipt, errors.Join(err, ErrRollback, restoreErr)
		}
		return receipt, errors.Join(runtime.ErrRouteRestored, err)
	}
	if !known.Removed {
		delete(r.owners, known.Hostname)
	}
	r.owners[config.Hostname] = config.Handle.Resource.ID
	return receipt, r.syncDir(stageDir)
}

func (r *Renderer) checkHost(config routeConfig) error {
	if r.reserves(config.Hostname) {
		return ErrRoute
	}
	if owner, ok := r.owners[config.Hostname]; ok && owner != config.Handle.Resource.ID {
		return fmt.Errorf("%w: hostname already assigned", ErrRoute)
	}
	return nil
}

func (r *Renderer) publish(ctx context.Context, config routeConfig, prior runtime.ResourceRef) error {
	if err := r.checkHost(config); err != nil {
		return err
	}
	ref := config.Handle.Resource
	if ref.Generation < prior.Generation || ref.Fence < prior.Fence || ref == prior {
		return fmt.Errorf("%w: stale route version", ErrRoute)
	}
	path := stagedPath(ref)
	data, err := r.readRegular(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, config.Document) {
		return fmt.Errorf("%w: staged contents changed", ErrRoute)
	}
	projected, err := r.projectWithHealth(ctx, config, nil, true)
	if err != nil {
		return err
	}
	if err := r.writeAtomic(path, projected, 0o644); err != nil {
		return err
	}
	return r.root.Rename(path, activePath(ref))
}

func (r *Renderer) confirmAndRemember(ctx context.Context, config routeConfig, receipt runtime.RouteReceipt, confirmPublic bool) error {
	if err := r.syncDir(watchDir); err != nil {
		return err
	}
	if _, err := r.waitForRoute(ctx, config.Hostname, config.Revision); err != nil {
		return err
	}
	if confirmPublic && r.publicReadyAt(ctx, config.Hostname).IsZero() {
		return fmt.Errorf("%w: public tunnel route did not respond", ErrRoute)
	}
	return r.remember(config, receipt)
}

// recoverPublication runs under the publication lock before any mutation
// or comparison with the provider's active configuration.
func (r *Renderer) recoverPublication(ctx context.Context) error {
	if err := ctx.Err(); err != nil || !r.recoveryRequired {
		return err
	}
	if err := r.restore(ctx, r.recoveryCandidate, r.recoveryPrior); err != nil {
		return errors.Join(ErrRollback, err)
	}
	r.recoveryRequired = false
	r.recoveryCandidate, r.recoveryPrior = routeConfig{}, confirmedRoute{}
	return ctx.Err()
}

func (r *Renderer) restore(ctx context.Context, candidate routeConfig, prior confirmedRoute) error {
	path := activePath(candidate.Handle.Resource)
	host, revision := prior.Hostname, prior.Revision
	var err error
	if prior.Document == nil || prior.Removed {
		err = r.removeActive(candidate.Handle.Resource)
		host = candidate.Hostname
	} else {
		var projected []byte
		projected, err = r.project(context.WithoutCancel(ctx), prior.routeConfig)
		if err == nil {
			err = r.writeAtomic(path, projected, 0o644)
		}
	}
	if err != nil {
		return fmt.Errorf("restore last known route: %w", err)
	}
	// Cancellation ends the candidate check, but must leave time to verify the restored route.
	syncErr := r.syncDir(watchDir)
	_, probeErr := r.waitForRoute(context.WithoutCancel(ctx), host, revision)
	return errors.Join(syncErr, probeErr)
}

func (r *Renderer) Observe(ctx context.Context, ref runtime.ResourceRef) (runtime.RouteObservation, error) {
	return r.observe(ctx, ref, true)
}

// ObserveLocal confirms a revision through its local listener and management API.
func (r *Renderer) ObserveLocal(ctx context.Context, ref runtime.ResourceRef) (runtime.RouteObservation, error) {
	return r.observe(ctx, ref, false)
}

func (r *Renderer) observe(ctx context.Context, ref runtime.ResourceRef, public bool) (runtime.RouteObservation, error) {
	observation := runtime.RouteObservation{Resource: ref}
	if !runtime.ValidResource(ref) {
		return observation, fmt.Errorf("%w: invalid route resource", ErrRoute)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	known, err := r.known(ref)
	if err != nil {
		return observation, err
	}
	if known.Handle.Resource != ref || known.Removed {
		return observation, nil
	}
	if r.recoveryRequired && r.recoveryCandidate.Handle.Resource.ID == ref.ID {
		return observation, ErrRollback
	}
	ready, err := r.projectedBackends(known)
	if err != nil {
		return observation, err
	}
	if known.Group != (runtime.ID{}) && r.loadedBackends != nil {
		if err := r.confirmLoadedBackends(ctx, known, ready); err != nil {
			// The file and the running proxy may temporarily disagree during
			// reload. Do not attribute either backend health or TLS to it yet.
			return observation, ctx.Err()
		}
		if !r.recoveryRequired {
			intent := known.intent()
			observation.Transition = &intent
		}
	}
	for _, endpoint := range known.Backends {
		observation.Backends = append(observation.Backends, runtime.BackendObservation{
			Endpoint: endpoint, Ready: ready[backendURL(endpoint)], Weak: endpoint.Health.IsWeak(),
		})
	}
	if len(ready) == 0 {
		return observation, nil
	}
	var served *runtime.ServingCertificate
	observation.ReadyAt, served, err = r.probeRoute(ctx, known.Hostname, known.Revision)
	if served != nil && served.ServerName == known.Hostname && served.LeafSHA256 != (work.Digest{}) && !served.NotAfter.IsZero() {
		leaf := *served
		observation.Certificate = &leaf
	}
	if err == nil && public && r.publicProbe != nil {
		observation.ReadyAt = r.publicReadyAt(ctx, known.Hostname)
	}
	return observation, err
}

func (r *Renderer) waitForRoute(ctx context.Context, host runtime.ApprovedHostname, revision string) (time.Time, error) {
	ready, _, err := r.probeRoute(ctx, host, revision)
	return ready, err
}

// probeRoute waits for the route's revision and returns the certificate the passing probe verified.
func (r *Renderer) probeRoute(ctx context.Context, host runtime.ApprovedHostname, revision string) (time.Time, *runtime.ServingCertificate, error) {
	ctx, cancel := context.WithTimeout(ctx, r.probeTimeout)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		response, err := r.probe(ctx, host)
		if err == nil && ctx.Err() == nil && matches(response, revision) {
			return time.Now().UTC(), response.Certificate, nil
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return time.Time{}, nil, fmt.Errorf("%w: route probe: %w", ErrRoute, ctx.Err())
}

func matches(response ProbeResponse, revision string) bool {
	if response.Revision != revision {
		return false
	}
	if revision == "" {
		return response.StatusCode == 404
	}
	return response.StatusCode >= 200 && response.StatusCode < 500
}

// LoadedBackends reads the active File provider service from the local management API.
type LoadedBackends func(context.Context, runtime.ResourceRef, runtime.ApprovedHostname, string) ([]string, error)

func (r *Renderer) compareRouteTransition(ctx context.Context, known confirmedRoute, candidate routeConfig) error {
	replay := known.Handle == candidate.Handle
	if replay && known.ExpectedTransition != candidate.ExpectedTransition {
		return ErrRoute
	}
	if candidate.ExpectedTransition == (work.Digest{}) {
		return nil
	}
	if known.Organization != candidate.Organization || known.Group != candidate.Group {
		return ErrRoute
	}
	// A replay has already replaced the predecessor. Its saved precondition
	// must match, and the provider must still serve the confirmed configuration.
	if !replay {
		digest, err := workcodec.RouteTransitionDigest(workcodec.RouteTransition(known.intent()))
		if err != nil || digest != candidate.ExpectedTransition {
			return ErrRoute
		}
	}
	return r.transitionBackends(ctx, known)
}
