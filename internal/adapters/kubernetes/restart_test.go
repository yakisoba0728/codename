package kubernetes

import (
	"context"
	"errors"
	"testing"
	"time"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

func TestRestartRejectsWorkOlderThanReturnToPriorRevision(t *testing.T) {
	ctx := t.Context()
	c, _, _, back, _ := returnFixture(t, time.Second)
	if err := c.executor.applyRevision(ctx, back); err != nil {
		t.Fatal(err)
	}
	// Both Deployments predate this restart, but the Service selected the
	// prior revision again at a later fence.
	restart := back
	restart.Ref.Fence--
	restart.Stage, restart.ExpectedActiveRevisionID, restart.RestartOrdinal = runtime.KubernetesRestart, back.RevisionID, 1
	if err := c.executor.restartRevision(ctx, restart); !errors.Is(err, ErrStaleResource) {
		t.Fatalf("restart after a newer cutover = %v", err)
	}
	for _, action := range c.client.Actions() {
		if action.Matches("patch", "deployments") {
			t.Fatal("stale restart attempted to patch the selected Deployment")
		}
	}
}

func TestRestartRequiresLiveReadyPodsFromDeployment(t *testing.T) {
	controllers := map[types.UID]string{"set-uid": "set"}
	ready := core.Pod{ObjectMeta: meta.ObjectMeta{UID: "pod", Labels: map[string]string{instanceKey: "2"},
		OwnerReferences: []meta.OwnerReference{fixtureOwner("apps/v1", "ReplicaSet", "set", "set-uid")}},
		Status: core.PodStatus{Phase: core.PodRunning, Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}}}
	for _, phase := range []core.PodPhase{core.PodFailed, core.PodSucceeded} {
		old := core.Pod{Status: core.PodStatus{Phase: phase}}
		if !restartPodsReady([]core.Pod{old, ready}, 1, "2", controllers) || restartPodsReady([]core.Pod{old}, 1, "2", controllers) {
			t.Fatalf("terminal pod %s affected restart readiness", phase)
		}
		now := meta.Now()
		old.DeletionTimestamp = &now
		if restartPodsReady([]core.Pod{old, ready}, 1, "2", controllers) {
			t.Fatalf("restart completed before deletion of %s pod", phase)
		}
	}
	for name, change := range map[string]func(*core.Pod){
		"wrong ordinal": func(p *core.Pod) { p.Labels[instanceKey] = "1" },
		"terminating":   func(p *core.Pod) { p.DeletionTimestamp = new(meta.Now()) },
		"unready":       func(p *core.Pod) { p.Status.Conditions = nil },
		"foreign":       func(p *core.Pod) { p.OwnerReferences[0].UID = "foreign" },
	} {
		other := ready.DeepCopy()
		change(other)
		if restartPodsReady([]core.Pod{*other}, 1, "2", controllers) || restartPodsReady([]core.Pod{ready, *other}, 1, "2", controllers) {
			t.Errorf("accepted %s pod", name)
		}
	}
}

func TestRestartRejectsASupersededDeploymentWithUnchangedGeneration(t *testing.T) {
	for name, change := range map[string]func(*apps.Deployment){
		"deleting":   func(d *apps.Deployment) { d.DeletionTimestamp = new(meta.Now()) },
		"fence":      func(d *apps.Deployment) { d.Annotations[fenceKey] = "2" },
		"generation": func(d *apps.Deployment) { d.Annotations[generationKey] = "2" },
		"revision":   func(d *apps.Deployment) { delete(d.Annotations, revisionKey) },
	} {
		t.Run(name, func(t *testing.T) {
			c := newShiftCluster(t, time.Second)
			expected := c.addRevision(guardedRevision())
			current := expected.DeepCopy()
			change(current)
			if _, err := c.client.AppsV1().Deployments(current.Namespace).Update(t.Context(), current, meta.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			if err := c.executor.waitRestart(t.Context(), expected, "", "0"); !errors.Is(err, ErrStaleResource) {
				t.Fatalf("credited the superseded restart: %v", err)
			}
		})
	}
}

func TestRestartReservesLeaseAndPreservesCancellation(t *testing.T) {
	dep := &apps.Deployment{ObjectMeta: meta.ObjectMeta{Name: "d", Namespace: "ns", UID: "u", Generation: 1}, Spec: apps.DeploymentSpec{Replicas: new(int32(1))}}
	executor := &Executor{config: Config{Namespace: "ns"}, kube: fake.NewClientset(dep)}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if err := executor.waitRestart(ctx, dep, "a=b", "1"); !errors.Is(err, errcode.RUN002) || ctx.Err() != nil {
		t.Fatalf("restart timeout=%v, caller=%v", err, ctx.Err())
	}
	cancel()
	if err := executor.waitRestart(ctx, dep, "a=b", "1"); !errors.Is(err, context.Canceled) || errors.Is(err, errcode.RUN002) {
		t.Fatalf("caller cancellation=%v", err)
	}
}
