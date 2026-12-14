package supply

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

type pullRequestIntake struct {
	begin  func(context.Context, ports.PullRequestLookupKey) (ports.GitHubLookupFence, error)
	record func(context.Context, ports.PullRequestObservation) (ports.GitHubLookupResult, error)
}

func (s pullRequestIntake) BeginPullRequest(ctx context.Context, key ports.PullRequestLookupKey) (ports.GitHubLookupFence, error) {
	return s.begin(ctx, key)
}

func (s pullRequestIntake) RecordPullRequest(ctx context.Context, value ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
	return s.record(ctx, value)
}

func pullRequestFixture() (ports.ID, domain.GitHubHook, domain.PullRequestSignal) {
	hook := domain.GitHubHook{Source: ports.SourceConnectionRef{2}, Ref: "refs/heads/main", InstallationID: 3, RepositoryID: 4}
	return ports.ID{1}, hook, domain.PullRequestSignal{Number: 7}
}

func TestPullRequestLookupReadsUnderEachFence(t *testing.T) {
	sha := strings.Repeat("a", 40)
	soon := func() time.Time { return time.Now().Add(30 * time.Second) }
	readFailed := errors.New("provider unavailable")
	admitted := func(fence uint64, head string) ports.PullRequestObservation {
		return ports.PullRequestObservation{
			Fence: work.Generation(fence), Open: true, BaseRepositoryID: 4, HeadRepositoryID: 4, BaseBranch: "main", Head: head,
		}
	}
	for name, tc := range map[string]pullRequestCase{
		"no fence reads nothing": {},
		"one fence records the read": {
			fences:  []ports.GitHubLookupFence{{Number: 5, ExpiresAt: soon()}},
			results: []ports.GitHubLookupResult{{Accepted: true, Admitted: true}},
			want:    []ports.PullRequestObservation{admitted(5, sha)},
		},
		"read error records a failure": {
			fences:  []ports.GitHubLookupFence{{Number: 5, ExpiresAt: soon()}},
			results: []ports.GitHubLookupResult{{Accepted: true}},
			readErr: readFailed,
			want:    []ports.PullRequestObservation{{Fence: 5, Failed: true}},
			wantErr: readFailed,
		},
		"next fence reads again": {
			fences:  []ports.GitHubLookupFence{{Number: 5, ExpiresAt: soon()}, {Number: 6, ExpiresAt: soon()}},
			results: []ports.GitHubLookupResult{{Accepted: true}, {Accepted: true}},
			want:    []ports.PullRequestObservation{admitted(5, sha), admitted(6, sha)},
		},
		"next fence that does not advance": {
			fences:  []ports.GitHubLookupFence{{Number: 5, ExpiresAt: soon()}, {Number: 5, ExpiresAt: soon()}},
			results: []ports.GitHubLookupResult{{Accepted: true}},
			want:    []ports.PullRequestObservation{admitted(5, sha)},
			wantErr: errcode.WORK001,
		},
		"response after the fence expired": {
			fences:  []ports.GitHubLookupFence{{Number: 5, ExpiresAt: time.Now().Add(20 * time.Millisecond)}},
			late:    true,
			results: []ports.GitHubLookupResult{{Accepted: true}},
			want:    []ports.PullRequestObservation{{Fence: 5, Failed: true}},
			wantErr: context.DeadlineExceeded,
		},
		"stale record stops the loop": {
			fences:  []ports.GitHubLookupFence{{Number: 5, ExpiresAt: soon()}},
			results: []ports.GitHubLookupResult{{}},
			want:    []ports.PullRequestObservation{admitted(5, sha)},
		},
	} {
		t.Run(name, func(t *testing.T) { runPullRequestCase(t, tc, sha) })
	}
}

type pullRequestCase struct {
	fences  []ports.GitHubLookupFence
	results []ports.GitHubLookupResult
	readErr error
	late    bool
	want    []ports.PullRequestObservation
	wantErr error
}

func runPullRequestCase(t *testing.T, tc pullRequestCase, sha string) {
	org, hook, signal := pullRequestFixture()
	if len(tc.fences) == 0 {
		tc.fences = []ports.GitHubLookupFence{{}}
	}
	var begun int
	var recorded []ports.PullRequestObservation
	var reads atomic.Int32
	lookup := PullRequestLookup{
		Intake: pullRequestIntake{
			begin: func(_ context.Context, key ports.PullRequestLookupKey) (ports.GitHubLookupFence, error) {
				if key.Organization != org || key.Source != hook.Source || key.Number != signal.Number {
					t.Fatalf("lookup key changed: %+v", key)
				}
				begun++
				return tc.fences[0], nil
			},
			record: func(_ context.Context, value ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
				recorded = append(recorded, value)
				result := tc.results[len(recorded)-1]
				if len(recorded) < len(tc.fences) && result.Accepted {
					result.Next = tc.fences[len(recorded)]
				}
				return result, nil
			},
		},
		Read: tc.read(t, sha, &reads),
	}
	if err := lookup.Observe(t.Context(), org, hook, signal); !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && err != nil) {
		t.Fatalf("Observe error = %v, want %v", err, tc.wantErr)
	}
	if int(reads.Load()) != len(tc.want) || len(recorded) != len(tc.want) || begun != 1 {
		t.Fatalf("reads=%d records=%d begins=%d, want %d", reads.Load(), len(recorded), begun, len(tc.want))
	}
	assertRecords(t, recorded, tc.want)
}

func (tc pullRequestCase) read(t *testing.T, sha string, reads *atomic.Int32) ReadPullRequest {
	org, hook, signal := pullRequestFixture()
	return func(ctx context.Context, got GitHubBranch, number int) (PullRequest, error) {
		reads.Add(1)
		if got.Organization != org || got.Hook != hook || number != signal.Number {
			t.Fatalf("read used wrong branch or number: %+v, %d", got, number)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("read has no deadline")
		}
		if tc.readErr != nil {
			return PullRequest{}, tc.readErr
		}
		if tc.late {
			<-ctx.Done()
			return PullRequest{Open: true, Head: sha}, nil
		}
		return PullRequest{Open: true, BaseRepositoryID: 4, HeadRepositoryID: 4, BaseBranch: "main", Head: sha}, nil
	}
}

func assertRecords(t *testing.T, recorded, want []ports.PullRequestObservation) {
	t.Helper()
	org, hook, signal := pullRequestFixture()
	for i, got := range recorded {
		wanted := want[i]
		if got.At.IsZero() && !got.Failed {
			t.Fatalf("record %d has no read time", i)
		}
		got.At, wanted.Organization, wanted.Source, wanted.Number = time.Time{}, org, hook.Source, signal.Number
		if got != wanted {
			t.Fatalf("record %d = %+v, want %+v", i, got, wanted)
		}
	}
}

func TestPullRequestLookupRecordsNothingAfterCancellation(t *testing.T) {
	org, hook, signal := pullRequestFixture()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	lookup := PullRequestLookup{
		Intake: pullRequestIntake{
			begin: func(context.Context, ports.PullRequestLookupKey) (ports.GitHubLookupFence, error) {
				return ports.GitHubLookupFence{Number: 5, ExpiresAt: time.Now().Add(time.Minute)}, nil
			},
			record: func(context.Context, ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
				t.Fatal("recorded after the context was canceled")
				return ports.GitHubLookupResult{}, nil
			},
		},
		Read: func(context.Context, GitHubBranch, int) (PullRequest, error) {
			cancel()
			return PullRequest{Open: true}, nil
		},
	}
	if err := lookup.Observe(ctx, org, hook, signal); !errors.Is(err, context.Canceled) {
		t.Fatalf("Observe error = %v, want cancellation", err)
	}
}

func TestPullRequestLookupRequiresIntakeAndRead(t *testing.T) {
	org, hook, signal := pullRequestFixture()
	if err := (PullRequestLookup{}).Observe(t.Context(), org, hook, signal); !errors.Is(err, errcode.REQ006) {
		t.Fatalf("unconfigured lookup = %v", err)
	}
}
