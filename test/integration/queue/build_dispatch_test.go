//go:build integration

package queue_test

import (
	"context"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/queue"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/ports"
)

func TestBuildPoolWaitDoesNotBlockOtherSteps(t *testing.T) {
	f := setup(t, "river")
	build := f.operationPlan(t, 41, 1, false, "planAppDeploy", `[{"Intent":{"Source":{"Git":{}}}}]`)
	oci := f.operationPlan(t, 42, 1, false, "planAppDeploy", `[{"Intent":{"Source":{"Git":null}}}]`)
	rollback := f.operationPlan(t, 43, 1, false, "planReleaseRollback", "[]")
	build.Step, oci.Step, rollback.Step = 1, 1, 1
	job := ports.SupplyJob{
		Scope:  model.ScopeRef{InstallationID: installation, OrganizationID: orgA},
		Ref:    ports.SupplyWorkRef{Organization: orgA, Operation: build.OperationID, TrustGeneration: 1},
		Source: ports.DeploymentSource{Git: &ports.DeploymentGitSource{Pool: ports.ID{44}, MaxConcurrent: 1}},
	}
	dispatcher, err := queue.NewRiver(f.worker.QueuePool(), f.worker.DispatchBinder, queue.RiverConfig{PollInterval: 100 * time.Millisecond})
	must(t, err)
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)
	finished := make(chan ports.DispatchRef, 3)
	startConsumer(t, f.ctx, dispatcher, func(ctx context.Context, n ports.DispatchNotice) error {
		if n.DispatchRef == build.DispatchRef {
			return f.worker.WithBuildPoolSlot(ctx, job, func(ctx context.Context) error {
				select {
				case entered <- struct{}{}:
				case <-ctx.Done():
					return ctx.Err()
				}
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
		}
		select {
		case finished <- n.DispatchRef:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	f.publish(t, build)
	select {
	case <-entered:
	case <-time.After(15 * time.Second):
		t.Fatal("the Git build did not acquire a pool slot")
	}
	for _, next := range []ports.DispatchNotice{oci, rollback} {
		f.publish(t, next)
		select {
		case got := <-finished:
			if got != next.DispatchRef {
				t.Fatalf("dispatched %+v, want %+v", got, next.DispatchRef)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a running Git build blocked the next operation")
		}
	}
}
