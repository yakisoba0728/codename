package supply

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	domain "github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
)

const githubLookupTimeout = 20 * time.Second

type GitHubBranch struct {
	Organization ports.ID
	Hook         domain.GitHubHook
}

func (branch GitHubBranch) lookupKey() ports.GitHubLookupKey {
	return ports.GitHubLookupKey{
		Organization: branch.Organization, Source: branch.Hook.Source, Ref: branch.Hook.Ref,
	}
}

type PolledHead struct {
	Commit, ETag string
	NotModified  bool
}

type BranchList func(context.Context) ([]GitHubBranch, error)
type PollHead func(context.Context, GitHubBranch, string) (PolledHead, error)

type GitHubLookupIntake interface {
	Begin(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error)
	Complete(context.Context, ports.GitHubHeadObservation) (ports.GitHubLookupResult, error)
}

type GitHubLookup struct {
	Intake GitHubLookupIntake
	Poll   PollHead
}

func NewGitHubPolls(list BranchList, lookup GitHubLookup) (func(context.Context) error, error) {
	if list == nil || lookup.Poll == nil || lookup.Intake == nil {
		return nil, errcode.REQ006
	}
	// A slow prefix must not consume every run's deadline. Remember only
	// where to resume, and always use the freshly approved branch list.
	var resume atomic.Pointer[ports.GitHubLookupKey]
	return func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		branches, err := list(ctx)
		if err != nil || ctx.Err() != nil {
			return pollErrors(ctx, err)
		}
		unique, start := pollOrder(branches, resume.Load())
		var failures []error
		for i := range unique {
			branch := unique[(start+i)%len(unique)]
			if ctx.Err() != nil {
				next := branch.lookupKey()
				resume.Store(&next)
				return pollErrors(ctx, failures...)
			}
			if err := lookup.Observe(ctx, branch, ports.ID{}); err != nil {
				failures = append(failures, err)
			}
		}
		resume.Store(nil)
		return pollErrors(ctx, failures...)
	}, nil
}

func pollErrors(ctx context.Context, failures ...error) error {
	err := errors.Join(failures...)
	if canceled := ctx.Err(); canceled != nil && !errors.Is(err, canceled) {
		return errors.Join(err, canceled)
	}
	return err
}

func pollOrder(branches []GitHubBranch, resume *ports.GitHubLookupKey) ([]GitHubBranch, int) {
	seen := make(map[ports.GitHubLookupKey]struct{}, len(branches))
	unique := make([]GitHubBranch, 0, len(branches))
	start := 0
	for _, branch := range branches {
		key := branch.lookupKey()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if resume != nil && *resume == key {
			start = len(unique)
		}
		unique = append(unique, branch)
	}
	return unique, start
}

func (lookup GitHubLookup) Observe(ctx context.Context, branch GitHubBranch, delivery ports.ID) error {
	if lookup.Intake == nil || lookup.Poll == nil {
		return errcode.REQ006
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	fence, err := lookup.Intake.Begin(ctx, branch.lookupKey())
	if err != nil || ctx.Err() != nil {
		return pollErrors(ctx, err)
	}
	var failures []error
	for fence.Number != 0 {
		head, err := lookup.read(ctx, branch, fence)
		if err != nil {
			failures = append(failures, err)
		}
		if ctx.Err() != nil {
			return pollErrors(ctx, failures...)
		}
		result, completeErr := lookup.Intake.Complete(ctx, ports.GitHubHeadObservation{
			Organization: branch.Organization, Delivery: delivery, Fence: fence.Number, Failed: err != nil,
			Revision: ports.SourceRevision{Source: branch.Hook.Source, Ref: branch.Hook.Ref, Commit: head.Commit},
			ETag:     head.ETag, NotModified: head.NotModified,
		})
		if completeErr != nil || ctx.Err() != nil || !result.Accepted {
			return pollErrors(ctx, append(failures, completeErr)...)
		}
		if result.Next.Number != 0 && result.Next.Number <= fence.Number {
			return errors.Join(append(failures, errcode.WORK001)...)
		}
		fence, delivery = result.Next, ports.ID{}
	}
	return pollErrors(ctx, failures...)
}

func (lookup GitHubLookup) read(ctx context.Context, branch GitHubBranch, fence ports.GitHubLookupFence) (PolledHead, error) {
	head, err := readUnderFence(ctx, fence, func(call context.Context) (PolledHead, error) {
		return lookup.Poll(call, branch, fence.ETag)
	})
	if err != nil {
		return PolledHead{}, err
	}
	// Report invalid provider data as a failed read under this fence. A
	// malformed success would be rejected by intake before it closes the
	// fence, delaying subsequent deliveries until expiry.
	if len(head.ETag) > 1024 || strings.ContainsAny(head.ETag, "\x00\r\n") {
		return PolledHead{}, errcode.RUN002
	}
	if head.NotModified {
		if fence.ETag == "" || head.ETag != fence.ETag || head.Commit != "" {
			return PolledHead{}, errcode.RUN002
		}
	} else if !domain.ValidCommit(head.Commit) {
		return PolledHead{}, errcode.RUN002
	}
	return head, nil
}

// readUnderFence runs one provider read bounded by the lookup timeout and the
// fence's expiry, and rejects a response that arrived after that deadline.
func readUnderFence[T any](ctx context.Context, fence ports.GitHubLookupFence, read func(context.Context) (T, error)) (T, error) {
	var zero T
	deadline := time.Now().Add(githubLookupTimeout)
	if fence.ExpiresAt.Before(deadline) {
		deadline = fence.ExpiresAt
	}
	call, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if err := call.Err(); err != nil {
		return zero, err
	}
	value, err := read(call)
	if err != nil {
		return zero, err
	}
	// A provider can return a response after the timer fired, or before
	// the timer goroutine has observed that its deadline already passed.
	if err := call.Err(); err != nil {
		return zero, err
	}
	if effective, _ := call.Deadline(); !time.Now().Before(effective) {
		return zero, context.DeadlineExceeded
	}
	return value, nil
}
