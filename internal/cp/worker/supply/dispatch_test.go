package supply

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type dispatchIntake struct {
	job              ports.SupplyJob
	loads, finalizes int
	firstFailure     error
}

func (i *dispatchIntake) Load(_ context.Context, ref ports.SupplyWorkRef) (*ports.SupplyJob, error) {
	i.loads++
	job := i.job
	job.Ref, job.Scope.OrganizationID = ref, ref.Organization
	return &job, nil
}

func (i *dispatchIntake) Finalize(_ context.Context, result ports.SupplyResult) (work.ID, error) {
	i.finalizes++
	i.job.VerifiedBuild = result.VerifiedBuild
	if i.finalizes == 1 {
		return work.ID{}, i.firstFailure
	}
	return work.ID{8}, nil
}

func TestDispatchCoalescesOnlySettledSupplyWork(t *testing.T) {
	for _, failure := range []error{nil, errors.New("finalization unavailable")} {
		synctest.Test(t, func(t *testing.T) {
			intake := &dispatchIntake{firstFailure: failure}
			intake.job.Source.Git = &ports.DeploymentGitSource{}
			notice := ports.DispatchNotice{Step: 1, OperationID: ports.OperationID{2}, TrustGeneration: 3}
			notice.OrganizationID = ports.ID{1}
			release := make(chan struct{})
			builds := 0
			dispatch := (Effects{Build: func(context.Context, ports.SupplyJob) (work.ID, error) {
				builds++
				<-release
				return work.ID{7}, nil
			}}).Dispatch(intake, func(context.Context, ports.DispatchNotice) error {
				return errors.New("unexpected fallback")
			})
			first, second := make(chan error, 1), make(chan error, 1)
			go func() { first <- dispatch(t.Context(), notice) }()
			synctest.Wait()
			go func() { second <- dispatch(t.Context(), notice) }()
			synctest.Wait()
			ctx, cancel := context.WithCancel(t.Context())
			waiting := make(chan error, 1)
			go func() { waiting <- dispatch(ctx, notice) }()
			synctest.Wait()
			cancel()
			if err := <-waiting; !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled duplicate = %v", err)
			}
			close(release)
			if a, b := <-first, <-second; !errors.Is(a, failure) || b != nil {
				t.Fatalf("first=%v duplicate=%v", a, b)
			}
			want := 1
			if failure != nil {
				want = 2
			}
			if builds != 1 || intake.loads != want || intake.finalizes != want || intake.job.VerifiedBuild != (work.ID{7}) {
				t.Fatalf("builds=%d loads=%d finalizations=%d evidence=%v", builds, intake.loads, intake.finalizes, intake.job.VerifiedBuild)
			}
		})
	}
}

func TestDispatchDoesNotFinalizeLateApproval(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	intake := new(dispatchIntake)
	dispatch := (Effects{OCI: func(context.Context, ports.SupplyJob) (ports.OCIApproval, error) {
		cancel()
		return ports.OCIApproval{}, nil
	}}).Dispatch(intake, func(context.Context, ports.DispatchNotice) error { return nil })
	for range 2 {
		if err := dispatch(ctx, ports.DispatchNotice{Step: 1}); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled dispatch = %v", err)
		}
	}
	if intake.loads != 1 || intake.finalizes != 0 {
		t.Fatalf("loads=%d finalizations=%d", intake.loads, intake.finalizes)
	}
}
