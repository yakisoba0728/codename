package kubernetes

import (
	"context"
	"time"

	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

func (e *Executor) activeWorker(ctx context.Context, stamp meta.ObjectMeta) (*apps.Deployment, error) {
	items, err := e.kube.AppsV1().Deployments(e.config.Namespace).List(ctx, meta.ListOptions{
		LabelSelector: labels.SelectorFromSet(stamp.Labels).String(),
	})
	if err != nil {
		return nil, err
	}
	var active *apps.Deployment
	var current runtime.ResourceRef
	for i := range items.Items {
		candidate := &items.Items[i]
		ref, err := ownedStamp(candidate, &stamp)
		if err != nil {
			return nil, err
		}
		if candidate.DeletionTimestamp != nil || len(portsForDeployment(candidate)) != 0 {
			continue
		}
		if active == nil || preferredWorker(candidate, ref, active, current) {
			active, current = candidate, ref
		}
	}
	return active, nil
}

func preferredWorker(candidate *apps.Deployment, candidateRef runtime.ResourceRef, active *apps.Deployment, activeRef runtime.ResourceRef) bool {
	if observed, serving := deploymentReady(candidate), deploymentReady(active); observed != serving {
		return observed
	}
	if candidateRef.Fence != activeRef.Fence {
		return candidateRef.Fence > activeRef.Fence
	}
	return candidateRef.Generation > activeRef.Generation
}

func (e *Executor) retireWithoutService(ctx context.Context, stamp meta.ObjectMeta, action runtime.KubernetesRetirementSpec) error {
	retiring, err := e.revisionDeployment(ctx, stamp, action.RevisionID)
	if err != nil || retiring == nil {
		return err
	}
	// PREPARE creates a Deployment before the first SHIFT creates a Service.
	// A failed first candidate with ports has no selector or traffic to drain.
	// Never infer that about a legacy Deployment or a portless worker.
	if len(portsForDeployment(retiring)) != 0 {
		if retiring.Name == stamp.Name || !e.allowedCandidate(retiring, stamp, action.Ref.ID, action.RevisionID) {
			return errcode.RUN002
		}
		return e.deleteDeployment(ctx, retiring)
	}
	active, err := e.activeWorker(ctx, stamp)
	if err != nil {
		return err
	}
	if active == nil || !deploymentReady(active) || len(portsForDeployment(active)) != 0 ||
		active.Annotations[revisionKey] == action.RevisionID.String() {
		return errcode.RUN002
	}
	for _, condition := range active.Status.Conditions {
		if condition.Type == apps.DeploymentAvailable && condition.Status == "True" &&
			!time.Now().Before(condition.LastTransitionTime.Add(action.DrainTimeout)) {
			return e.deleteDeployment(ctx, retiring)
		}
	}
	return errcode.RUN002
}
