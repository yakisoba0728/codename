package supply

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	domain "github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

func TestLookupRejectsUnsolicitedAndMismatched304(t *testing.T) {
	for _, etag := range []string{"", `"accepted"`} {
		lookup := GitHubLookup{Poll: func(context.Context, GitHubBranch, string) (PolledHead, error) {
			return PolledHead{NotModified: true, ETag: `"other"`}, nil
		}}
		head, err := lookup.read(t.Context(), GitHubBranch{}, ports.GitHubLookupFence{ETag: etag, ExpiresAt: time.Now().Add(time.Minute)})
		if !errors.Is(err, errcode.RUN002) || head != (PolledHead{}) {
			t.Fatalf("lookup with ETag %q accepted unrelated 304: %+v, %v", etag, head, err)
		}
	}
}

func TestMalformedHeadCompletesLookupAsFailed(t *testing.T) {
	for _, head := range []PolledHead{
		{Commit: strings.Repeat("0", 40)}, {Commit: "short"},
		{Commit: strings.Repeat("a", 40), ETag: "bad\nvalidator"},
	} {
		var recorded ports.GitHubHeadObservation
		lookup := GitHubLookup{
			Intake: lookupIntake{
				begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
					return ports.GitHubLookupFence{Number: 7, ExpiresAt: time.Now().Add(time.Minute)}, nil
				},
				complete: func(_ context.Context, obs ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
					recorded = obs
					return ports.GitHubLookupResult{Accepted: true}, nil
				},
			},
			Poll: func(context.Context, GitHubBranch, string) (PolledHead, error) { return head, nil },
		}
		err := lookup.Observe(t.Context(), GitHubBranch{}, ports.ID{})
		if !errors.Is(err, errcode.RUN002) || recorded != (ports.GitHubHeadObservation{Fence: 7, Failed: true}) {
			t.Fatalf("malformed head %+v produced %+v, %v", head, recorded, err)
		}
	}
}

type lookupIntake struct {
	begin    func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error)
	complete func(context.Context, ports.GitHubHeadObservation) (ports.GitHubLookupResult, error)
}

func (s lookupIntake) Begin(ctx context.Context, key ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
	return s.begin(ctx, key)
}

func (s lookupIntake) Complete(ctx context.Context, value ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
	return s.complete(ctx, value)
}

func TestGitHubPollReadsETagFromAdmittedFence(t *testing.T) {
	branch := GitHubBranch{Organization: ports.ID{1}, Hook: domain.GitHubHook{
		Source: ports.SourceConnectionRef{2}, Ref: "refs/heads/main", InstallationID: 3, RepositoryID: 4,
	}}
	sha := strings.Repeat("a", 40)
	const etag = `"head-a"`
	var issued work.Generation
	var accepted []ports.GitHubHeadObservation
	intake := lookupIntake{
		begin: func(_ context.Context, key ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
			if key.Organization != branch.Organization || key.Source != branch.Hook.Source || key.Ref != branch.Hook.Ref {
				t.Fatalf("lookup key changed: %+v", key)
			}
			issued++
			return ports.GitHubLookupFence{Number: issued, ExpiresAt: time.Now().Add(30 * time.Second), ETag: []string{"", etag}[issued-1]}, nil
		},
		complete: func(_ context.Context, value ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
			accepted = append(accepted, value)
			return ports.GitHubLookupResult{Accepted: true}, nil
		},
	}
	lookup := GitHubLookup{Intake: intake, Poll: func(ctx context.Context, got GitHubBranch, condition string) (PolledHead, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > githubLookupTimeout || got != branch {
			t.Fatalf("lookup did not use the approved branch or provider timeout: %+v, %v", got, deadline)
		}
		if issued == 1 && condition == "" {
			return PolledHead{Commit: sha, ETag: etag}, nil
		}
		if issued != 2 || condition != etag {
			t.Fatalf("conditional lookup used wrong fence or ETag: %d, %q", issued, condition)
		}
		return PolledHead{NotModified: true, ETag: etag}, nil
	}}
	for range 2 {
		// Recreate the poll work to ensure its ETag has no process-local dependency.
		poll, err := NewGitHubPolls(func(context.Context) ([]GitHubBranch, error) { return []GitHubBranch{branch}, nil }, lookup)
		if err != nil {
			t.Fatal(err)
		}
		if err := poll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(accepted) != 2 || accepted[0].Fence != 1 || accepted[0].Revision.Commit != sha ||
		accepted[1].Fence != 2 || !accepted[1].NotModified || accepted[1].Revision.Commit != "" || accepted[1].ETag != etag {
		t.Fatalf("200/304 intake = %+v", accepted)
	}
}

func TestGitHubLookupRunsOneCoalescedRecheck(t *testing.T) {
	branch := GitHubBranch{Organization: ports.ID{1}, Hook: domain.GitHubHook{Source: ports.SourceConnectionRef{2}, Ref: "refs/heads/main"}}
	delivery := ports.ID{3}
	var reads, finishes int
	lookup := GitHubLookup{
		Intake: lookupIntake{
			begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
				return ports.GitHubLookupFence{Number: 4, ExpiresAt: time.Now().Add(30 * time.Second)}, nil
			},
			complete: func(_ context.Context, head ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
				finishes++
				if finishes == 1 && head.Fence == 4 && head.Delivery == delivery {
					return ports.GitHubLookupResult{Accepted: true, Next: ports.GitHubLookupFence{
						Number: 5, ETag: head.ETag, ExpiresAt: time.Now().Add(30 * time.Second),
					}}, nil
				}
				if finishes != 2 || head.Fence != 5 || head.Delivery != (ports.ID{}) || !head.NotModified {
					t.Fatalf("wrong follow-up observation: %+v", head)
				}
				return ports.GitHubLookupResult{Accepted: true}, nil
			},
		},
		Poll: func(_ context.Context, _ GitHubBranch, condition string) (PolledHead, error) {
			reads++
			if reads == 1 && condition == "" {
				return PolledHead{Commit: strings.Repeat("a", 40), ETag: `"A"`}, nil
			}
			if reads != 2 || condition != `"A"` {
				t.Fatalf("recheck used unexpected ETag %q", condition)
			}
			return PolledHead{ETag: condition, NotModified: true}, nil
		},
	}
	if err := lookup.Observe(t.Context(), branch, delivery); err != nil || reads != 2 || finishes != 2 {
		t.Fatalf("coalesced recheck did not run once: reads=%d, completions=%d, err=%v", reads, finishes, err)
	}
}

func TestGitHubPollStopsAdmittingBranchesAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls int
	lookup := GitHubLookup{
		Intake: lookupIntake{begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
			calls++
			cancel()
			return ports.GitHubLookupFence{}, errcode.WORK001
		}},
		Poll: func(context.Context, GitHubBranch, string) (PolledHead, error) {
			t.Fatal("no branch was admitted")
			return PolledHead{}, nil
		},
	}
	poll, err := NewGitHubPolls(func(context.Context) ([]GitHubBranch, error) {
		return make([]GitHubBranch, 100), nil
	}, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if err := poll(ctx); calls != 1 || !errors.Is(err, context.Canceled) || !errors.Is(err, errcode.WORK001) {
		t.Fatalf("after cancellation: admissions = %d, error = %v", calls, err)
	}
}

func TestPollResumesAtNextApprovedKeyAndDeduplicatesEachPass(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := GitHubBranch{Organization: ports.ID{1}, Hook: domain.GitHubHook{
		Source: ports.SourceConnectionRef{2}, Ref: "refs/heads/main", InstallationID: 3, RepositoryID: 4,
	}}
	second, third := first, first
	second.Organization = ports.ID{5}
	third.Hook.Source = ports.SourceConnectionRef{6}
	branches := []GitHubBranch{first, first, second, third}
	var reads []GitHubBranch
	var lists, finishes int
	poll, err := NewGitHubPolls(func(context.Context) ([]GitHubBranch, error) {
		lists++
		return branches, nil
	}, GitHubLookup{
		Intake: lookupIntake{
			begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
				return ports.GitHubLookupFence{Number: 1, ExpiresAt: time.Now().Add(time.Minute)}, nil
			},
			complete: func(ctx context.Context, _ ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
				if ctx.Err() != nil {
					t.Fatal("completed a canceled lookup")
				}
				finishes++
				return ports.GitHubLookupResult{Accepted: true}, nil
			},
		},
		Poll: func(_ context.Context, branch GitHubBranch, _ string) (PolledHead, error) {
			reads = append(reads, branch)
			if len(reads) == 1 {
				cancel()
			}
			return PolledHead{Commit: strings.Repeat("a", 40)}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := poll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled poll returned %v", err)
		}
	}
	second.Hook.RepositoryID = 7
	branches = []GitHubBranch{third, first, second, second}
	if err := poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lists != 2 || finishes != 3 || !slices.Equal(reads, []GitHubBranch{first, second, third, first}) {
		t.Fatalf("lists=%d completions=%d branches=%+v", lists, finishes, reads)
	}
}

func TestLookupDiscardsLateSuccessAndRechecksWithAcceptedETag(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const tag = `W/"accepted"`
		var observations []ports.GitHubHeadObservation
		lookup := GitHubLookup{
			Intake: lookupIntake{
				begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
					return ports.GitHubLookupFence{Number: 1, ETag: tag, ExpiresAt: time.Now().Add(30 * time.Second)}, nil
				},
				complete: func(_ context.Context, head ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
					observations = append(observations, head)
					result := ports.GitHubLookupResult{Accepted: true}
					if head.Fence == 1 {
						result.Next = ports.GitHubLookupFence{Number: 2, ETag: tag, ExpiresAt: time.Now().Add(30 * time.Second)}
					}
					return result, nil
				},
			},
			Poll: func(ctx context.Context, _ GitHubBranch, etag string) (PolledHead, error) {
				if etag != tag {
					t.Fatalf("wrong validator %q", etag)
				}
				if len(observations) == 0 {
					<-ctx.Done()
					return PolledHead{Commit: strings.Repeat("b", 40), ETag: `"late"`}, nil
				}
				return PolledHead{NotModified: true, ETag: tag}, nil
			},
		}
		delivery := ports.ID{4}
		err := lookup.Observe(t.Context(), GitHubBranch{}, delivery)
		want := []ports.GitHubHeadObservation{
			{Fence: 1, Delivery: delivery, Failed: true},
			{Fence: 2, ETag: tag, NotModified: true},
		}
		if !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(observations, want) {
			t.Fatalf("observations=%+v error=%v", observations, err)
		}
	})
}

func TestLookupStopsOnStaleOrCanceledContinuation(t *testing.T) {
	for _, tc := range []struct {
		name             string
		accepted, cancel bool
		next             work.Generation
		want             error
	}{
		{"rejected", false, false, 8, nil},
		{"repeated", true, false, 7, errcode.WORK001},
		{"older", true, false, 6, errcode.WORK001},
		{"canceled", true, true, 8, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var reads, finishes int
			lookup := GitHubLookup{
				Intake: lookupIntake{
					begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
						return ports.GitHubLookupFence{Number: 7, ExpiresAt: time.Now().Add(time.Minute)}, nil
					},
					complete: func(context.Context, ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
						finishes++
						if finishes > 1 {
							t.Fatal("completed a stale or canceled follow-up")
						}
						if tc.cancel {
							cancel()
						}
						return ports.GitHubLookupResult{Accepted: tc.accepted, Next: ports.GitHubLookupFence{
							Number: tc.next, ExpiresAt: time.Now().Add(time.Minute),
						}}, nil
					},
				},
				Poll: func(context.Context, GitHubBranch, string) (PolledHead, error) {
					reads++
					return PolledHead{Commit: strings.Repeat("a", 40)}, nil
				},
			}
			if err := lookup.Observe(ctx, GitHubBranch{}, ports.ID{}); !errors.Is(err, tc.want) || reads != 1 || finishes != 1 {
				t.Fatalf("reads=%d completions=%d error=%v", reads, finishes, err)
			}
		})
	}
}
