package operations

import (
	"context"
	"errors"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

// ExecuteStep reconciles previous effects before starting work on a reacquired lease.
// It stops side effects on context cancellation and returns a durable outcome.
type ExecuteStep func(context.Context, ports.LeaseFence) (ports.StepReceipt, error)

type StepHandler struct {
	Leases     ports.StepLeases
	HolderID   ports.ID
	RenewEvery time.Duration
	Execute    ExecuteStep
}

func (h StepHandler) Handle(ctx context.Context, notice ports.DispatchNotice) error {
	if h.Leases == nil || h.Execute == nil || h.HolderID == (ports.ID{}) || h.RenewEvery <= 0 {
		return errcode.REQ006
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	fence, err := h.Leases.Acquire(ctx, ports.StepKey{
		OrganizationID: notice.OrganizationID, OperationID: notice.OperationID, Step: notice.Step,
		HolderID: h.HolderID, TrustGeneration: notice.TrustGeneration,
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	heartbeats := make(chan leaseUpdate, 1)
	go h.renewUntilStopped(ctx, run, cancel, fence, heartbeats)
	receipt, err := h.Execute(run, fence)
	cancel()
	latest := <-heartbeats
	// A stopped worker cannot commit a result. A live worker can still
	// reconcile an observed effect when the operation itself was cancelled.
	if err := ctx.Err(); err != nil {
		return err
	}
	if latest.err != nil && (!errors.Is(latest.err, errcode.WORK003) || err != nil || receipt.WorkDigest != latest.fence.WorkDigest) {
		return latest.err
	}
	if err != nil {
		return err
	}
	return h.Leases.Complete(ctx, latest.fence, receipt)
}

type leaseUpdate struct {
	fence ports.LeaseFence
	err   error
}

func (h StepHandler) renewUntilStopped(ctx, run context.Context, cancel context.CancelFunc, fence ports.LeaseFence, result chan<- leaseUpdate) {
	defer cancel()
	ticker := time.NewTicker(h.RenewEvery)
	defer ticker.Stop()
	for {
		select {
		case <-run.Done():
		case <-ticker.C:
		}
		// Both the ticker and Done can be ready after Execute returns.
		if run.Err() != nil {
			break
		}
		budget, stop := context.WithTimeout(ctx, h.RenewEvery)
		next, err := h.Leases.Renew(budget, fence)
		stop()
		if err != nil {
			result <- leaseUpdate{fence: fence, err: err}
			return
		}
		fence = next
	}
	result <- leaseUpdate{fence: fence}
}
