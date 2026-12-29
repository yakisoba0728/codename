package supply

import (
	"context"
	"errors"
	"sync"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type Intake interface {
	Load(context.Context, ports.SupplyWorkRef) (*ports.SupplyJob, error)
	Finalize(context.Context, ports.SupplyResult) (work.ID, error)
}

type Effects struct {
	Build          func(context.Context, ports.SupplyJob) (work.ID, error)
	OCI            func(context.Context, ports.SupplyJob) (ports.OCIApproval, error)
	RejectConflict func(context.Context, ports.SupplyWorkRef) error
}

type dispatchRun struct {
	done    chan struct{}
	settled bool
}

// Concurrent deliveries for the same approved operation share a successful
// settlement. After failure a waiter must load again: a verified build may
// have been recorded even if the first worker lost the finalization reply.
func beginDispatch(ctx context.Context, active *sync.Map, ref ports.SupplyWorkRef) (*dispatchRun, error) {
	run := &dispatchRun{done: make(chan struct{})}
	for ctx.Err() == nil {
		previous, loaded := active.LoadOrStore(ref, run)
		if !loaded {
			return run, nil
		}
		other := previous.(*dispatchRun)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-other.done:
			if other.settled {
				return nil, ctx.Err()
			}
		}
	}
	return nil, ctx.Err()
}

func (effects Effects) Dispatch(intake Intake, next ports.DispatchHandler) ports.DispatchHandler {
	var active sync.Map // ports.SupplyWorkRef -> *dispatchRun
	return func(ctx context.Context, notice ports.DispatchNotice) error {
		if next == nil || intake == nil {
			return errcode.REQ006
		}
		if notice.Step != 1 {
			return next(ctx, notice)
		}
		ref := ports.SupplyWorkRef{Organization: notice.OrganizationID, Operation: notice.OperationID, TrustGeneration: notice.TrustGeneration}
		handled, err := effects.process(ctx, intake, &active, ref)
		if err != nil || handled {
			return err
		}
		return next(ctx, notice)
	}
}

func (effects Effects) process(ctx context.Context, intake Intake, active *sync.Map, ref ports.SupplyWorkRef) (handled bool, err error) {
	run, err := beginDispatch(ctx, active, ref)
	if run == nil {
		return true, err
	}
	defer func() {
		run.settled = handled && err == nil
		active.Delete(ref)
		close(run.done)
	}()
	job, err := intake.Load(ctx, ref)
	if ctx.Err() != nil {
		return false, errors.Join(err, ctx.Err())
	}
	if err != nil || job == nil {
		return false, err
	}
	if job.Ref != ref || job.Scope.OrganizationID != ref.Organization {
		return true, errcode.WORK001
	}
	if job.Ready {
		return true, nil
	}
	result, err := effects.execute(ctx, *job)
	if ctx.Err() != nil {
		return true, errors.Join(err, ctx.Err())
	}
	if err != nil {
		return true, err
	}
	_, err = intake.Finalize(ctx, result)
	if err != nil && ctx.Err() != nil {
		return true, errors.Join(err, ctx.Err())
	}
	if errors.Is(err, errcode.RES002) && effects.RejectConflict != nil {
		return true, effects.RejectConflict(ctx, ref)
	}
	return true, err
}

func (effects Effects) execute(ctx context.Context, job ports.SupplyJob) (ports.SupplyResult, error) {
	result := ports.SupplyResult{Ref: job.Ref, VerifiedBuild: job.VerifiedBuild}
	if job.Source.Git != nil {
		if result.VerifiedBuild != (work.ID{}) {
			return result, nil
		}
		if effects.Build == nil {
			return result, errcode.RUN001
		}
		evidence, err := effects.Build(ctx, job)
		if err == nil && evidence == (work.ID{}) {
			err = errcode.WORK001
		}
		result.VerifiedBuild = evidence
		return result, err
	}
	if effects.OCI == nil {
		return result, errcode.RUN001
	}
	proof, err := effects.OCI(ctx, job)
	result.OCI = &proof
	return result, err
}
