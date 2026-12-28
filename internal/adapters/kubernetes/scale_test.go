package kubernetes

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	kuberuntime "k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

func TestShiftWaitsForRequestedReplicasBeforeChangingService(t *testing.T) {
	c, active, shift, candidate := switchFixture(t, 5*time.Second)
	// The first read still shows a fully ready Deployment at the previous size.
	previous := candidate.DeepCopy()
	previous.Spec.Replicas = new(int32(2))
	previous.Status = apps.DeploymentStatus{ObservedGeneration: 1, Replicas: 2, ReadyReplicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2}
	candidate.Generation++
	candidate.Status.ObservedGeneration = candidate.Generation
	if _, err := c.client.AppsV1().Deployments(candidate.Namespace).Update(t.Context(), candidate, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	reads := 0
	c.client.PrependReactor("get", "deployments", func(a k8stesting.Action) (bool, kuberuntime.Object, error) {
		if a.(k8stesting.GetAction).GetName() == candidate.Name {
			reads++
			if reads == 1 {
				return true, previous, nil
			}
			if reads == 2 && c.updated() != 0 {
				t.Fatal("Service switched before the Deployment reached the requested size")
			}
		}
		return false, nil, nil
	})
	if err := c.executor.applyRevision(t.Context(), shift); err != nil {
		t.Fatal(err)
	}
	if live := c.service(active.Name); live.Spec.Selector[revisionKey] != shift.RevisionID.String() || live.Annotations[switchKey] != "" {
		t.Fatal("Service did not finish switching after the replica count converged")
	}
}

func TestShiftKeepsUnconfirmedActiveScaleUnknown(t *testing.T) {
	c, _, shift, _ := switchFixture(t, 100*time.Millisecond)
	shift.RevisionID = shift.ExpectedActiveRevisionID
	shift.Replicas++
	if err := c.executor.applyRevision(t.Context(), shift); errcode.Of(err) != errcode.WORK002 {
		t.Fatalf("unconfirmed scale of the selected revision = %v", err)
	}
	if c.updated() != 0 {
		t.Fatal("unconfirmed scale advanced the Service stamp")
	}
}

func TestFirstBindingLeavesWrongSizedCandidateUnbound(t *testing.T) {
	c := newShiftCluster(t, 100*time.Millisecond)
	shift := guardedRevision()
	shift.Stage = runtime.KubernetesShift
	candidate := c.addRevision(shift)
	shift.Replicas++
	if err := c.executor.applyRevision(t.Context(), shift); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("first binding at the wrong size = %v", err)
	}
	if !c.exists(candidate) {
		t.Fatal("first binding retired the candidate before its replica count converged")
	}
	for _, action := range c.client.Actions() {
		if action.Matches("create", "services") {
			t.Fatal("first binding exposed a candidate at the wrong size")
		}
	}
}

func TestLiveScaleRequiresRequestedPodsAndEndpoints(t *testing.T) {
	ctx := t.Context()
	c := newShiftCluster(t, time.Second)
	spec := guardedRevision()
	spec.RestartOrdinal = 3
	previous := c.addRevision(spec)
	active := service(c.executor.metadata(spec.Ref), previous, portsForDeployment(previous))
	active.UID = stableServiceUID
	c.add(active)
	deployments := c.client.AppsV1().Deployments(previous.Namespace)
	previous.ResourceVersion = "1"
	if _, err := deployments.Update(ctx, previous, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	c.client.PrependReactor("patch", "deployments", func(a k8stesting.Action) (bool, kuberuntime.Object, error) {
		patch := a.(k8stesting.PatchAction)
		item := new(apps.Deployment)
		if err := json.Unmarshal(patch.GetPatch(), item); err != nil {
			return true, nil, err
		}
		if item.Name != previous.Name || *item.Spec.Replicas != 2 || item.Spec.Template.Labels[instanceKey] != "3" {
			t.Fatal("replica change replaced the active revision or restarted its Pods")
		}
		item.Generation, item.UID, item.Status = 2, previous.UID, previous.Status
		return true, item, c.client.Tracker().Update(a.GetResource(), item, a.GetNamespace())
	})
	spec.Ref.Generation++
	spec.Ref.Fence++
	spec.Stage, spec.Replicas, spec.RestartOrdinal = runtime.KubernetesPrepare, 2, 0
	if err := c.executor.applyRevision(ctx, spec); err != nil {
		t.Fatal(err)
	}
	seen, err := c.executor.ObserveCandidate(ctx, spec.Ref)
	if err != nil || seen.Revision != spec.RevisionID || seen.Ready {
		t.Fatalf("candidate before controller convergence: %+v %v", seen, err)
	}
	current, err := deployments.Get(ctx, previous.Name, meta.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	current.Status = apps.DeploymentStatus{ObservedGeneration: 2, Replicas: 2, ReadyReplicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2}
	if _, err := deployments.UpdateStatus(ctx, current, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if pods, err := c.executor.servingPods(ctx, active, deploymentTarget(current, 2), spec.RevisionID); err != nil || len(pods) != 0 {
		t.Fatalf("accepted a single endpoint: %v", err)
	}
	c.addPod(current)
	c.markReadyTransitions(t, previous.Namespace)
	seen, err = c.executor.ObserveCandidate(ctx, spec.Ref)
	if err != nil || !seen.Ready {
		t.Fatalf("two ready Pods: %+v %v", seen, err)
	}
	if pods, err := c.executor.servingPods(ctx, active, deploymentTarget(current, 1), spec.RevisionID); err != nil || len(pods) != 0 {
		t.Fatalf("accepted a stale replica count: %v", err)
	}
	spec.Stage, spec.ExpectedActiveRevisionID = runtime.KubernetesShift, spec.RevisionID
	for range 2 {
		spec.Ref.Fence++
		if err := c.executor.applyRevision(ctx, spec); err != nil {
			t.Fatal(err)
		}
	}
}

func (c *shiftCluster) markReadyTransitions(t *testing.T, namespace string) {
	t.Helper()
	ctx := t.Context()
	pods := c.client.CoreV1().Pods(namespace)
	list, err := pods.List(ctx, meta.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, pod := range list.Items {
		pod.Status.Conditions[0].LastTransitionTime = meta.Now()
		if _, err := pods.UpdateStatus(ctx, &pod, meta.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}

}

func TestReadinessScopesPodListsAndRequiresExactReplicaCount(t *testing.T) {
	c := newShiftCluster(t, time.Second)
	spec := guardedRevision()
	deployment := c.addRevision(spec)
	active := service(c.executor.metadata(spec.Ref), deployment, portsForDeployment(deployment))
	active.UID = stableServiceUID
	c.add(active)
	c.markReadyTransitions(t, deployment.Namespace)
	c.client.ClearActions()
	if seen, err := c.executor.ObserveCandidate(t.Context(), spec.Ref); err != nil || !seen.Ready {
		t.Fatalf("ready candidate: %+v %v", seen, err)
	}
	target := deploymentTarget(deployment, spec.Replicas)
	if pods, err := c.executor.servingPods(t.Context(), active, target, spec.RevisionID); err != nil || len(pods) != 1 {
		t.Fatalf("ready endpoints: %v %v", pods, err)
	}
	lists := 0
	for _, action := range c.client.Actions() {
		if !action.Matches("list", "pods") {
			continue
		}
		lists++
		selector := action.(k8stesting.ListAction).GetListRestrictions().Labels
		if selected, ok := selector.RequiresExactMatch(revisionKey); !ok || selected != spec.RevisionID.String() {
			t.Fatalf("listed unrelated Pods: %v", selector)
		}
	}
	if lists != 2 {
		t.Fatalf("candidate and serving checks issued %d Pod lists", lists)
	}
	c.addPod(deployment)
	if pods, err := c.executor.servingPods(t.Context(), active, target, spec.RevisionID); err != nil || len(pods) != 0 {
		t.Fatalf("extra ready endpoint during scale-down: %v %v", pods, err)
	}
}
