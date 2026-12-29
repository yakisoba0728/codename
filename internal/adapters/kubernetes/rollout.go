package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

const (
	initialBindingKey = domain + "initial-binding"
	selectionFromKey  = domain + "selection-from"
	switchKey         = domain + "switch"
	failedSwitchKey   = domain + "failed-switch"
	drainKey          = domain + "draining"
	portHistoryKey    = domain + "service-port-history"
	// unboundRevision is a valid label value that no revision Pod carries.
	unboundRevision = "unbound"
)

// switchAction is the revision a SHIFT selects and the owned routes it confirms.
type switchAction struct {
	Ref        runtime.ResourceRef
	RevisionID runtime.ID
	routes     []servingRoute
}

type previousService struct {
	Selector  map[string]string  `json:"selector"`
	Ports     []core.ServicePort `json:"ports"`
	Revision  string             `json:"revision"`
	Candidate servingTarget      `json:"candidate"`
	VerifyBy  time.Time          `json:"verify_by"`
}

// shiftRevision changes only the Service. Owned routes keep their backend
// reference, so each route's port and host are read in place.
func (e *Executor) shiftRevision(ctx context.Context, stamp meta.ObjectMeta, action runtime.KubernetesRevisionSpec) error {
	services := e.kube.CoreV1().Services(e.config.Namespace)
	active, exists, err := readOwned(ctx, services, stamp)
	if err != nil {
		return err
	}
	if !exists {
		return e.bindFirstRevision(ctx, nil, stamp, action)
	}
	if err := checkShiftService(active, stamp, action.Ref.ID); err != nil {
		return err
	}
	if active.Annotations[initialBindingKey] != "" {
		return e.bindFirstRevision(ctx, active, stamp, action)
	}
	revision := action.RevisionID.String()
	pending := active.Annotations[switchKey] != ""
	// The stored deadline and rollback state belong to the work that changed
	// the selector. A later fence cannot commit or undo that work for it.
	if pending && !matchesStamp(active, stamp) {
		return errcode.WORK002
	}
	if !pending && matchesStamp(active, stamp) && active.Spec.Selector[revisionKey] == revision {
		if !matchesPreviousSelection(active, action.ExpectedActiveRevisionID) {
			return ErrStaleResource
		}
		return e.verifySelectedRevision(ctx, active, stamp, action)
	}
	// Decode a pending switch into a fresh value: previousService shares the
	// live selector map and port slice, which json.Unmarshal would overwrite.
	var previous previousService
	if pending {
		err = decodeAnnotation(active, switchKey, &previous)
	} else {
		previous, err = e.previousService(ctx, active, action.Ref)
	}
	if err != nil {
		return err
	}
	if action.ExpectedActiveRevisionID == (runtime.ID{}) || previous.Revision != action.ExpectedActiveRevisionID.String() {
		return ErrStaleResource
	}
	if !pending && previous.Revision == revision {
		if err := e.verifySelectedRevision(ctx, active, stamp, action); err != nil {
			return err
		}
		active.Annotations[selectionFromKey] = previous.Revision
		return e.stampActiveRevision(ctx, active, stamp, action.RevisionID)
	}
	routes, err := e.ownedRoutes(ctx, active.Name, action.Ref.ID, previous.Ports)
	if err != nil {
		return err
	}
	return e.switchRevision(ctx, active, stamp, switchAction{Ref: action.Ref, RevisionID: action.RevisionID, routes: routes}, action.Replicas)
}

func matchesPreviousSelection(active *core.Service, expected runtime.ID) bool {
	if expected == (runtime.ID{}) {
		return active.Annotations[selectionFromKey] == ""
	}
	return active.Annotations[selectionFromKey] == expected.String()
}

func checkShiftService(active *core.Service, stamp meta.ObjectMeta, resource runtime.ID) error {
	if !allowedService(&active.Spec) {
		return ErrBackend
	}
	if active.Annotations[initialBindingKey] == "" && active.Spec.Selector[revisionKey] != "" &&
		!validSelector(resource, active.Spec.Selector, stamp.Labels) {
		return ErrStaleResource
	}
	return nil
}

// bindFirstRevision gives a resource that has never served its stable Service.
// Until the candidate serves, initialBindingKey keeps observation and routes
// off the Service. The connector Role cannot delete Services, so a failed
// binding is parked on a selector that matches no Pod and is reused by the
// next first binding.
func (e *Executor) bindFirstRevision(ctx context.Context, active *core.Service, stamp meta.ObjectMeta, action runtime.KubernetesRevisionSpec) error {
	if action.ExpectedActiveRevisionID != (runtime.ID{}) {
		return ErrStaleResource
	}
	if active != nil {
		if err := e.releaseUnboundService(ctx, active, stamp, action.RevisionID); err != nil {
			return err
		}
	}
	candidate, err := e.waitCandidate(ctx, stamp, action.Ref, action.RevisionID, &action.Replicas)
	if err != nil {
		return err
	}
	ports := portsForDeployment(candidate)
	if len(ports) == 0 || !e.allowedCandidate(candidate, stamp, action.Ref.ID, action.RevisionID) {
		return errcode.RUN002
	}
	target := deploymentTarget(candidate, action.Replicas)
	if !target.valid() {
		return errcode.RUN002
	}
	active, err = e.claimFirstBinding(ctx, active, stamp, candidate, ports, action.RevisionID.String())
	if err != nil {
		return err
	}
	verify, stop := context.WithTimeout(ctx, e.verificationTimeout(ctx))
	defer stop()
	if err := e.waitServing(verify, active, switchAction{Ref: action.Ref, RevisionID: action.RevisionID}, target); err != nil {
		return e.parkFirstBinding(ctx, active, stamp, action.RevisionID, err)
	}
	delete(active.Annotations, initialBindingKey)
	if _, err := e.updateService(ctx, active); err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	return nil
}

// A failed first binding rejects a replay of the same work. A later work
// can prepare the same revision again and reuse the parked Service.
func (e *Executor) releaseUnboundService(ctx context.Context, active *core.Service, stamp meta.ObjectMeta, revision runtime.ID) error {
	if active.Annotations[failedSwitchKey] == revision.String() && matchesStamp(active, stamp) {
		return e.finishFirstBindingRollback(ctx, active, stamp, revision)
	}
	pending := active.Annotations[initialBindingKey]
	if pending == revision.String() {
		return nil
	}
	abandoned, err := work.ParseID(pending)
	if err != nil || abandoned == (work.ID{}) {
		return ErrForeignResource
	}
	return e.deleteRevision(ctx, stamp, abandoned)
}

func (e *Executor) claimFirstBinding(ctx context.Context, active *core.Service, stamp meta.ObjectMeta, candidate *apps.Deployment, ports []core.ServicePort, revision string) (*core.Service, error) {
	if active == nil {
		desired := service(stamp, candidate, ports)
		desired.Annotations = maps.Clone(desired.Annotations)
		desired.Annotations[initialBindingKey] = revision
		return e.kube.CoreV1().Services(e.config.Namespace).Create(ctx, desired, meta.CreateOptions{FieldManager: manager})
	}
	if active.Annotations[initialBindingKey] == revision && matchesStamp(active, stamp) &&
		maps.Equal(active.Spec.Selector, candidate.Spec.Selector.MatchLabels) && apiequality.Semantic.DeepEqual(active.Spec.Ports, ports) {
		return active, nil
	}
	next := active.DeepCopy()
	next.Spec.Selector, next.Spec.Ports = maps.Clone(candidate.Spec.Selector.MatchLabels), ports
	next.Annotations[initialBindingKey] = revision
	next.Annotations[generationKey] = stamp.Annotations[generationKey]
	next.Annotations[fenceKey] = stamp.Annotations[fenceKey]
	delete(next.Annotations, failedSwitchKey)
	return e.updateService(ctx, next)
}

// parkFirstBinding withdraws the unconfirmed endpoints without deleting the
// Service, then removes the failed candidate.
func (e *Executor) parkFirstBinding(caller context.Context, active *core.Service, stamp meta.ObjectMeta, revision runtime.ID, cause error) error {
	ctx, cancel := cleanupContext(caller, e.rolloutTimeout())
	defer cancel()
	parked := active.DeepCopy()
	parked.Spec.Selector[revisionKey] = unboundRevision
	parked.Annotations[failedSwitchKey] = revision.String()
	parked, err := e.updateService(ctx, parked)
	if err != nil {
		return errcode.New(errcode.WORK002, errors.Join(cause, err))
	}
	if err := e.finishFirstBindingRollback(ctx, parked, stamp, revision); !errors.Is(err, errcode.RUN002) {
		return err
	}
	return errcode.New(errcode.RUN002, cause)
}

func (e *Executor) finishFirstBindingRollback(ctx context.Context, parked *core.Service, stamp meta.ObjectMeta, revision runtime.ID) error {
	if parked.Spec.Selector[revisionKey] != unboundRevision {
		return errcode.WORK002
	}
	if err := e.deleteRevision(ctx, stamp, revision); err != nil {
		return errcode.New(errcode.WORK002, fmt.Errorf("retire failed first candidate: %w", err))
	}
	return errcode.RUN002
}

func (e *Executor) verifySelectedRevision(ctx context.Context, active *core.Service, stamp meta.ObjectMeta, action runtime.KubernetesRevisionSpec) error {
	// The Service already selects this revision. Let waitServing check the
	// requested size so an unconfirmed selection still reports WORK002.
	candidate, err := e.waitCandidate(ctx, stamp, action.Ref, action.RevisionID, nil)
	if err != nil {
		return err
	}
	routes, err := e.ownedRoutes(ctx, active.Name, action.Ref.ID, active.Spec.Ports)
	if err != nil {
		return err
	}
	selected := switchAction{Ref: action.Ref, RevisionID: action.RevisionID, routes: routes}
	if err := e.waitServing(ctx, active, selected, deploymentTarget(candidate, action.Replicas)); err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	return nil
}

func (e *Executor) switchRevision(ctx context.Context, active *core.Service, stamp meta.ObjectMeta, action switchAction, replicas int32) error {
	revision := action.RevisionID.String()
	if active.Annotations[failedSwitchKey] == revision {
		if active.Annotations[switchKey] != "" {
			return e.finishRollback(ctx, active, stamp, action)
		}
		if matchesStamp(active, stamp) {
			return errcode.RUN002
		}
	}
	for _, route := range action.routes {
		if !e.routeOnService(ctx, active, route) {
			return errcode.REQ006
		}
	}
	if len(action.routes) != 0 && e.config.Probe == nil {
		return errcode.RUN002
	}
	if active.Annotations[switchKey] == "" {
		candidate, err := e.waitCandidate(ctx, stamp, action.Ref, action.RevisionID, &replicas)
		if err != nil {
			return err
		}
		active, err = e.selectCandidate(ctx, active, candidate, action, replicas)
		if err != nil {
			return err
		}
	}
	return e.finishSelectedSwitch(ctx, active, stamp, action, replicas)
}

func (e *Executor) finishSelectedSwitch(ctx context.Context, active *core.Service, stamp meta.ObjectMeta, action switchAction, replicas int32) error {
	revision := action.RevisionID.String()
	if active.Spec.Selector[revisionKey] != revision {
		return errcode.WORK002
	}
	var previous previousService
	if err := decodeAnnotation(active, switchKey, &previous); err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	verify, cancel := context.WithDeadline(ctx, previous.VerifyBy)
	defer cancel()
	if !previous.Candidate.valid() || previous.Candidate.Replicas != replicas ||
		e.waitServing(verify, active, action, previous.Candidate) != nil || verify.Err() != nil {
		return e.rollbackSwitch(active, stamp, action, ctx)
	}

	return e.commitSwitch(ctx, active)
}

func (e *Executor) waitCandidate(ctx context.Context, stamp meta.ObjectMeta, ref runtime.ResourceRef, revision runtime.ID, replicas *int32) (*apps.Deployment, error) {
	deployments := e.kube.AppsV1().Deployments(e.config.Namespace)
	stamp.Name = revisionDeploymentName(ref.ID, revision)
	var candidate *apps.Deployment
	err := e.waitRollout(ctx, func(ctx context.Context) (bool, error) {
		current, exists, err := readOwned(ctx, deployments, stamp)
		if err != nil || !exists {
			return false, err
		}
		// readOwned already checked that the preparation stamp is no newer
		// than the shift. The Deployment must also name the signed revision.
		if current.Labels[revisionKey] != revision.String() || current.Annotations[revisionKey] != revision.String() {
			return false, ErrStaleResource
		}
		// A Deployment can still be ready at its old size. Wait for the
		// requested count before exposing it through the Service.
		candidate = current
		return deploymentReady(candidate) && (replicas == nil || *candidate.Spec.Replicas == *replicas), nil
	})
	if err != nil {
		return nil, errcode.New(errcode.RUN002, err)
	}
	return candidate, nil
}

func (e *Executor) selectCandidate(ctx context.Context, active *core.Service, candidate *apps.Deployment, action switchAction, replicas int32) (*core.Service, error) {
	next := active.DeepCopy()
	stamp := e.metadata(action.Ref)
	if !e.allowedCandidate(candidate, stamp, action.Ref.ID, action.RevisionID) {
		return nil, ErrForeignResource
	}
	previous, err := e.previousService(ctx, active, action.Ref)
	if err != nil {
		return nil, err
	}
	history := map[string]int32{}
	if err := decodeAnnotation(active, portHistoryKey, &history); err != nil {
		return nil, err
	}
	for _, port := range active.Spec.Ports {
		history[port.Name] = port.Port
	}
	ports := portsForDeployment(candidate)
	for i := range ports {
		port := &ports[i]
		if number, seen := history[port.Name]; seen {
			port.Port = number
		}
	}
	if len(ports) == 0 {
		return nil, errcode.REQ006
	}
	for _, route := range action.routes {
		if !slices.ContainsFunc(ports, func(port core.ServicePort) bool { return port.Name == route.portName }) {
			return nil, errcode.REQ006
		}
	}
	previous.Candidate = deploymentTarget(candidate, replicas)
	previous.VerifyBy = time.Now().Add(e.verificationTimeout(ctx)).UTC()
	if err := encodeAnnotation(next, switchKey, previous); err != nil {
		return nil, err
	}
	next.Spec.Ports = ports
	next.Spec.Selector = candidate.Spec.Selector.MatchLabels
	next.Annotations[generationKey] = stamp.Annotations[generationKey]
	next.Annotations[fenceKey] = stamp.Annotations[fenceKey]
	delete(next.Annotations, failedSwitchKey)
	return e.updateService(ctx, next)
}

func (e *Executor) allowedCandidate(candidate *apps.Deployment, stamp meta.ObjectMeta, resource, revision runtime.ID) bool {
	expected := revisionPodLabels(resource, revision, stamp.Labels)
	return candidate.Spec.Selector != nil && len(candidate.Spec.Selector.MatchExpressions) == 0 &&
		maps.Equal(candidate.Spec.Selector.MatchLabels, expected) && e.allowedPod(&candidate.Spec.Template.Spec)
}

func (e *Executor) previousService(ctx context.Context, active *core.Service, ref runtime.ResourceRef) (previousService, error) {
	revision := active.Spec.Selector[revisionKey]
	if revision == "" {
		stamp := e.metadata(ref)
		legacy, found, err := readOwned(ctx, e.kube.AppsV1().Deployments(e.config.Namespace), stamp)
		if err != nil {
			return previousService{}, err
		}
		if !found {
			return previousService{}, ErrBackend
		}
		revision = legacy.Annotations[revisionKey]
	}
	if id, err := work.ParseID(revision); err != nil || id == (work.ID{}) {
		return previousService{}, ErrForeignResource
	}
	return previousService{Revision: revision, Selector: active.Spec.Selector, Ports: active.Spec.Ports}, nil
}

func (e *Executor) commitSwitch(ctx context.Context, active *core.Service) error {
	var previous previousService
	draining := map[string]time.Time{}
	history := map[string]int32{}
	if err := errors.Join(decodeAnnotation(active, switchKey, &previous), decodeAnnotation(active, drainKey, &draining),
		decodeAnnotation(active, portHistoryKey, &history)); err != nil {
		return err
	}
	for _, ports := range [][]core.ServicePort{previous.Ports, active.Spec.Ports} {
		for _, port := range ports {
			history[port.Name] = port.Port
		}
	}
	draining[previous.Revision] = time.Now().UTC()
	delete(draining, active.Spec.Selector[revisionKey])
	if err := errors.Join(encodeAnnotation(active, drainKey, draining), encodeAnnotation(active, portHistoryKey, history)); err != nil {
		return err
	}
	active.Annotations[selectionFromKey] = previous.Revision
	delete(active.Annotations, switchKey)
	_, err := e.updateService(ctx, active)
	return err
}

func (e *Executor) rollbackSwitch(active *core.Service, stamp meta.ObjectMeta, action switchAction, caller context.Context) error {
	ctx, cancel := cleanupContext(caller, e.rolloutTimeout()+5*time.Second)
	defer cancel()
	var previous previousService
	if err := decodeAnnotation(active, switchKey, &previous); err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	active.Spec.Selector, active.Spec.Ports = previous.Selector, previous.Ports
	active.Annotations[failedSwitchKey] = action.RevisionID.String()
	restored, err := e.updateService(ctx, active)
	if err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	return e.finishRollback(ctx, restored, stamp, action)
}

func (e *Executor) finishRollback(ctx context.Context, restored *core.Service, stamp meta.ObjectMeta, action switchAction) error {
	var previous previousService
	if err := decodeAnnotation(restored, switchKey, &previous); err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	prior, err := work.ParseID(previous.Revision)
	if err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	deployment, err := e.revisionDeployment(ctx, stamp, prior)
	if err != nil || deployment == nil || deployment.Spec.Replicas == nil {
		return errcode.New(errcode.WORK002, err)
	}
	restore := action
	restore.RevisionID = prior
	if err := e.waitServing(ctx, restored, restore, deploymentTarget(deployment, *deployment.Spec.Replicas)); err != nil {
		return errcode.New(errcode.WORK002, fmt.Errorf("verify restored Service: %w", err))
	}
	if err := e.deleteRevision(ctx, stamp, action.RevisionID); err != nil {
		return errcode.New(errcode.WORK002, fmt.Errorf("retire failed candidate: %w", err))
	}
	delete(restored.Annotations, switchKey)
	if _, err := e.updateService(ctx, restored); err != nil {
		return errcode.New(errcode.WORK002, err)
	}
	return errcode.RUN002
}

func encodeAnnotation[T any](service *core.Service, key string, value T) error {
	raw, err := json.Marshal(value)
	if err == nil {
		service.Annotations[key] = string(raw)
	}
	return err
}

func decodeAnnotation[T any](service *core.Service, key string, dest *T) error {
	if raw := service.Annotations[key]; raw != "" {
		// JSON null would erase a preallocated journal map, turning its next
		// write into a panic or treating a prior drain as an unserved revision.
		if strings.TrimSpace(raw) == "null" {
			return ErrForeignResource
		}
		return json.Unmarshal([]byte(raw), dest)
	}
	return nil
}

func (e *Executor) updateService(ctx context.Context, service *core.Service) (*core.Service, error) {
	return e.kube.CoreV1().Services(e.config.Namespace).Update(ctx, service, meta.UpdateOptions{FieldManager: manager})
}

func (e *Executor) waitServing(ctx context.Context, service *core.Service, action switchAction, target servingTarget) error {
	expected := runtime.ExpectedService{Resource: action.Ref, Revision: action.RevisionID, Path: "/"}
	hosts := make([]runtime.ApprovedHostname, len(action.routes))
	for i, route := range action.routes {
		hosts[i] = route.host
	}
	return e.waitRollout(ctx, func(ctx context.Context) (bool, error) {
		if len(action.routes) == 0 {
			return retryServing(e.serving(ctx, service, target, "", expected))
		}
		routed, err := e.currentRoutes(ctx, service, action.routes)
		if err != nil || !routed {
			return false, err
		}
		served, _, err := e.servingHosts(ctx, service, target, hosts, expected)
		return retryServing(served, err)
	})
}

// All hosts on this placement share the approved Gateway and listener.
// Read their capability evidence once per poll, never across attempts.
func (e *Executor) currentRoutes(ctx context.Context, service *core.Service, routes []servingRoute) (bool, error) {
	capability, gw, err := e.capabilities(ctx, e.config.Target, false)
	if err != nil || len(capability.Diagnostics) != 0 {
		return false, err
	}
	for _, route := range routes {
		if !runtime.ValidKubernetesHostname(route.host) || !capability.AllowsKubernetesHostname(route.host) {
			return false, nil
		}
		host, _, err := e.routeStatus(ctx, route, gw, service)
		if err != nil || host != route.host {
			return false, err
		}
	}
	return len(routes) != 0, nil
}

func (e *Executor) rolloutTimeout() time.Duration {
	if e.config.RolloutTimeout > 0 {
		return e.config.RolloutTimeout
	}
	return 45 * time.Second
}

// Reserve part of the agent lease for rollback and recording the outcome.
func (e *Executor) verificationTimeout(ctx context.Context) time.Duration {
	timeout := e.rolloutTimeout()
	if deadline, ok := ctx.Deadline(); ok {
		left := max(time.Until(deadline), 0)
		timeout = min(timeout, left-min(left/5, 5*time.Second))
	}
	return timeout
}

// A lost connection should not strand a selector, but cleanup must still
// finish within the original work deadline.
func cleanupContext(caller context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if deadline, ok := caller.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	return context.WithTimeout(context.WithoutCancel(caller), timeout)
}

func (e *Executor) waitRollout(ctx context.Context, check wait.ConditionWithContextFunc) error {
	verify, cancel := context.WithTimeout(ctx, e.rolloutTimeout())
	defer cancel()
	return pollRollout(verify, check)
}

// Retry only observation calls within the original verification deadline.
// A transient API outage need not undo an otherwise healthy switch. Writes
// and their conflict handling stay outside this loop.
func pollRollout(ctx context.Context, check wait.ConditionWithContextFunc) error {
	var retryAt time.Time
	return wait.PollUntilContextCancel(ctx, 200*time.Millisecond, true, func(ctx context.Context) (bool, error) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if !retryAt.IsZero() && time.Now().Before(retryAt) {
			return false, nil
		}
		ready, err := check(ctx)
		if err == nil || !retryableRolloutRead(err) {
			return ready, err
		}
		if delay, ok := apierrors.SuggestsClientDelay(err); ok && delay > 0 {
			retryAt = time.Now().Add(time.Duration(delay) * time.Second)
		}
		return false, nil
	})
}

func retryableRolloutRead(err error) bool {
	return apierrors.IsServiceUnavailable(err) || apierrors.IsTooManyRequests(err) ||
		apierrors.IsServerTimeout(err) || apierrors.IsTimeout(err)
}

func (e *Executor) revisionDeployment(ctx context.Context, stamp meta.ObjectMeta, revision runtime.ID) (*apps.Deployment, error) {
	deployments := e.kube.AppsV1().Deployments(e.config.Namespace)
	legacyName := stamp.Name
	ref, err := work.ParseID(stamp.Labels[domain+"resource"])
	if err != nil {
		return nil, err
	}
	stamp.Name = revisionDeploymentName(ref, revision)
	stamp.Labels = maps.Clone(stamp.Labels)
	stamp.Labels[revisionKey] = revision.String()
	deployment, exists, err := readOwned(ctx, deployments, stamp)
	if err == nil && exists && deployment.Annotations[revisionKey] != revision.String() {
		return nil, ErrForeignResource
	}
	if exists || err != nil {
		return deployment, err
	}
	stamp.Name = legacyName
	delete(stamp.Labels, revisionKey)
	deployment, exists, err = readOwned(ctx, deployments, stamp)
	if !exists || err != nil || deployment.Annotations[revisionKey] != revision.String() {
		return nil, err
	}
	return deployment, nil
}

func (e *Executor) retireRevision(ctx context.Context, action runtime.KubernetesRetirementSpec) error {
	stamp := e.metadata(action.Ref)
	active, found, err := readOwned(ctx, e.kube.CoreV1().Services(e.config.Namespace), stamp)
	if err != nil {
		return err
	}
	if !found {
		return e.retireWithoutService(ctx, stamp, action)
	}
	draining := map[string]time.Time{}
	if err := decodeAnnotation(active, drainKey, &draining); err != nil {
		return err
	}
	revision := action.RevisionID.String()
	started := draining[revision]
	if active.Spec.Selector[revisionKey] == revision || active.Annotations[switchKey] != "" {
		return errcode.RUN002
	}
	if started.IsZero() {
		return e.deleteUnservedRevision(ctx, stamp, action.RevisionID)
	}
	if time.Now().Before(started.Add(action.DrainTimeout)) {
		return errcode.RUN002
	}
	return e.deleteRevision(ctx, stamp, action.RevisionID)
}

// deleteUnservedRevision removes a failed candidate no shift ever selected: it
// is absent from the drain journal, so there is no traffic to wait out. A
// revision stored under the legacy Deployment name is left alone, because the
// legacy selector cannot tell it from the one serving.
func (e *Executor) deleteUnservedRevision(ctx context.Context, stamp meta.ObjectMeta, revision runtime.ID) error {
	deployment, err := e.revisionDeployment(ctx, stamp, revision)
	if err != nil || deployment == nil {
		return err
	}
	if deployment.Name == stamp.Name {
		return errcode.RUN002
	}
	return e.deleteDeployment(ctx, deployment)
}

func (e *Executor) deleteRevision(ctx context.Context, stamp meta.ObjectMeta, revision runtime.ID) error {
	deployment, err := e.revisionDeployment(ctx, stamp, revision)
	if err != nil || deployment == nil {
		return err
	}
	return e.deleteDeployment(ctx, deployment)
}

// Delete the exact Deployment that passed the retirement checks. Looking it
// up again could substitute a replacement under the same name or a legacy one.
func (e *Executor) deleteDeployment(ctx context.Context, deployment *apps.Deployment) error {
	err := e.kube.AppsV1().Deployments(e.config.Namespace).Delete(ctx, deployment.Name, meta.DeleteOptions{
		Preconditions:     &meta.Preconditions{UID: &deployment.UID, ResourceVersion: &deployment.ResourceVersion},
		PropagationPolicy: new(meta.DeletePropagationBackground),
	})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
