package supply

import (
	"context"
	"errors"
	"time"

	domain "github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

// PullRequest is a pull request as the provider reports it now. A webhook
// payload is never a source for these fields (SEC-REQ-015).
type PullRequest struct {
	Open                               bool
	BaseRepositoryID, HeadRepositoryID int64
	BaseBranch, Head                   string
}

type ReadPullRequest func(ctx context.Context, branch GitHubBranch, number int) (PullRequest, error)

type PullRequestIntake interface {
	BeginPullRequest(context.Context, ports.PullRequestLookupKey) (ports.GitHubLookupFence, error)
	RecordPullRequest(context.Context, ports.PullRequestObservation) (ports.GitHubLookupResult, error)
}

// PullRequestLookup re-reads a pull request under the lookup fence taken
// before the read, so a slower earlier read can never overwrite a newer one.
type PullRequestLookup struct {
	Intake PullRequestIntake
	Read   ReadPullRequest
}

func (lookup PullRequestLookup) Observe(ctx context.Context, org ports.ID, hook domain.GitHubHook, signal domain.PullRequestSignal) error {
	if lookup.Intake == nil || lookup.Read == nil {
		return errcode.REQ006
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	branch := GitHubBranch{Organization: org, Hook: hook}
	key := ports.PullRequestLookupKey{Organization: org, Source: hook.Source, Number: signal.Number}
	fence, err := lookup.Intake.BeginPullRequest(ctx, key)
	if err != nil || ctx.Err() != nil {
		return pollErrors(ctx, err)
	}
	var failures []error
	for fence.Number != 0 {
		pull, err := readUnderFence(ctx, fence, func(call context.Context) (PullRequest, error) {
			return lookup.Read(call, branch, signal.Number)
		})
		if err != nil {
			failures = append(failures, err)
		}
		if ctx.Err() != nil {
			return pollErrors(ctx, failures...)
		}
		result, recordErr := lookup.Intake.RecordPullRequest(ctx, ports.PullRequestObservation{
			Organization: org, Source: hook.Source, Fence: fence.Number, Failed: err != nil,
			Number: signal.Number, Open: pull.Open, BaseRepositoryID: pull.BaseRepositoryID,
			HeadRepositoryID: pull.HeadRepositoryID, BaseBranch: pull.BaseBranch, Head: pull.Head, At: time.Now(),
		})
		if recordErr != nil || ctx.Err() != nil || !result.Accepted {
			return pollErrors(ctx, append(failures, recordErr)...)
		}
		if result.Next.Number != 0 && result.Next.Number <= fence.Number {
			return errors.Join(append(failures, errcode.WORK001)...)
		}
		fence = result.Next
	}
	return pollErrors(ctx, failures...)
}
