package kubernetes

import (
	"encoding/json"
	"testing"
	"time"

	apps "k8s.io/api/apps/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	kuberuntime "k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/codename-dev/codename/internal/ports/runtime"
)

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
